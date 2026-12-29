package store

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// DeletedFile is a deletion this device made, kept so that propagating it does
// not depend on inferring it later from a set that can change underneath.
//
// See migrations/0022_deleted_files.sql for why this exists and why Hash is
// the part that makes acting on it safe.
type DeletedFile struct {
	GameID string `db:"game_id"`
	Root   string `db:"root"`
	Path   string `db:"path"`
	// Hash is the content at the moment of deletion. A peer whose copy hashes
	// differently has edited it since; their bytes win and this record must
	// not be used to remove them.
	Hash        string `db:"hash"`
	DeletedAtMs int64  `db:"deleted_at_ms"`
}

// DeletedFileRetention is how long a record is kept.
//
// Long enough that a device switched off for a holiday still learns about the
// deletion when it comes back; short enough that the table does not grow for
// the life of the install. Syncthing's own bug tracker has a case of stale
// deletion records resurrecting files years later, which is the failure this
// bound exists to avoid.
const DeletedFileRetention = 90 * 24 * time.Hour

// RecordDeletedFiles writes deletions observed for one game. Existing records
// for the same path are replaced: the newest deletion is the one that
// describes what is on disk now. Of the same content it is the same deletion,
// observed again, and keeps its time: which devices know of it goes by that
// (DeletionsOwed).
func (s *Store) RecordDeletedFiles(gameID string, files []DeletedFile) error {
	if strings.TrimSpace(gameID) == "" || len(files) == 0 {
		return nil
	}
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Preparex(`
		INSERT INTO deleted_files (game_id, root, path, hash, deleted_at_ms)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(game_id, root, path) DO UPDATE SET
			deleted_at_ms = CASE WHEN hash = excluded.hash THEN deleted_at_ms ELSE excluded.deleted_at_ms END,
			hash          = excluded.hash`)
	if err != nil {
		return fmt.Errorf("prepare deleted-file insert: %w", err)
	}
	defer stmt.Close()

	now := time.Now().UnixMilli()
	for _, f := range files {
		if strings.TrimSpace(f.Path) == "" || strings.TrimSpace(f.Hash) == "" {
			// A record with no path cannot be matched, and one with no hash
			// cannot be checked against the peer's copy — which is the only
			// thing that makes propagating it safe. Skipped rather than
			// stored: a record that cannot be used safely is worse than none.
			continue
		}
		at := f.DeletedAtMs
		if at == 0 {
			at = now
		}
		if _, err := stmt.Exec(gameID, f.Root, f.Path, f.Hash, at); err != nil {
			return fmt.Errorf("record deletion of %s: %w", f.Path, err)
		}
	}
	return tx.Commit()
}

// DeletedFiles returns the recorded deletions for one game root, keyed by
// relative path.
func (s *Store) DeletedFiles(gameID, root string) (map[string]DeletedFile, error) {
	var rows []DeletedFile
	if err := s.db.Select(&rows, `
		SELECT game_id, root, path, hash, deleted_at_ms
		FROM deleted_files WHERE game_id = ? AND root = ?`, gameID, root); err != nil {
		return nil, fmt.Errorf("read deletions for %s: %w", gameID, err)
	}
	out := make(map[string]DeletedFile, len(rows))
	for _, r := range rows {
		out[r.Path] = r
	}
	return out, nil
}

// A recorded deletion is passed on to each device once. It used to be kept for
// every device for its whole 90 days, whatever they had already been told: a
// file deleted here, there too, and then brought back there from a snapshot,
// was byte for byte what had been deleted, and was deleted again — also where
// it was brought back on the device that first deleted it, since the other one
// records what it deletes as well. So for each device a note is kept of the
// time up to which it knows of the deletions here, or has been seen without
// the files. What it holds of them after that came back.

// notePassedOn is the kind of peer note with that time, in Unix milliseconds;
// the save location's name follows it.
const notePassedOn = "deletions_known:"

// DeletionsOwed is DeletedFiles without those the peer already knows of.
func (s *Store) DeletionsOwed(gameID, root, peerID string) (map[string]DeletedFile, error) {
	all, err := s.DeletedFiles(gameID, root)
	if err != nil || len(all) == 0 {
		return all, err
	}
	known := s.deletionsKnown(gameID, root, peerID)
	for p, f := range all {
		if f.DeletedAtMs <= known {
			delete(all, p)
		}
	}
	return all, nil
}

func (s *Store) deletionsKnown(gameID, root, peerID string) int64 {
	at, _ := strconv.ParseInt(s.PeerNote(gameID, peerID, notePassedOn+root), 10, 64)
	return at
}

// SetDeletionsKnown notes that the peer knows of the deletions recorded in a
// location up to a time.
func (s *Store) SetDeletionsKnown(gameID, root, peerID string, upTo int64) error {
	if upTo <= s.deletionsKnown(gameID, root, peerID) {
		return nil
	}
	return s.SetPeerNote(gameID, peerID, notePassedOn+root, strconv.FormatInt(upTo, 10))
}

// ShareDeletions records files deleted both here and on the peer: one of the
// two asked the other to. Unless the peer is still to be told of others, it
// knows of every deletion here now.
func (s *Store) ShareDeletions(gameID, root, peerID string, files map[string]string) error {
	if len(files) == 0 {
		return nil
	}
	// By time first: in a save of many files deleted one request at a time,
	// all but the last few are known already.
	var newer []string
	if err := s.db.Select(&newer, `SELECT path FROM deleted_files INDEXED BY idx_deleted_files_age
		WHERE deleted_at_ms > ? AND game_id = ? AND root = ?`,
		s.deletionsKnown(gameID, root, peerID), gameID, root); err != nil {
		return fmt.Errorf("read deletions for %s: %w", gameID, err)
	}
	now := time.Now().UnixMilli()
	gone := make([]DeletedFile, 0, len(files))
	for p, hash := range files {
		gone = append(gone, DeletedFile{Root: root, Path: p, Hash: hash, DeletedAtMs: now})
	}
	if err := s.RecordDeletedFiles(gameID, gone); err != nil {
		return err
	}
	for _, p := range newer {
		if _, both := files[p]; !both {
			return nil
		}
	}
	return s.SetDeletionsKnown(gameID, root, peerID, now)
}

// ClearDeletedFile forgets one recorded deletion.
//
// Called when the path exists locally again — the file was restored, or the
// game wrote it back — because at that point the record describes something
// that is no longer true, and leaving it would let a later sync delete the
// peer's copy of a file this device now has.
func (s *Store) ClearDeletedFile(gameID, root, path string) error {
	_, err := s.db.Exec(
		`DELETE FROM deleted_files WHERE game_id = ? AND root = ? AND path = ?`,
		gameID, root, path)
	if err != nil {
		return fmt.Errorf("clear deletion record for %s: %w", path, err)
	}
	return nil
}

// ClearDeletedFiles forgets the deletions recorded for paths of one save
// location, in one transaction: one at a time, each its own write to disk,
// the quarter of a million of a large save took a quarter of an hour. Paths go
// clearDeletedChunk at a time, so that is a few hundred statements, not one
// per file.
func (s *Store) ClearDeletedFiles(gameID, root string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for len(paths) > 0 {
		n := min(len(paths), clearDeletedChunk)
		args := make([]any, 0, n+2)
		args = append(args, gameID, root)
		for _, p := range paths[:n] {
			args = append(args, p)
		}
		q := `DELETE FROM deleted_files WHERE game_id = ? AND root = ? AND path IN (?` +
			strings.Repeat(",?", n-1) + `)`
		if _, err := tx.Exec(q, args...); err != nil {
			return fmt.Errorf("clear deletion records: %w", err)
		}
		paths = paths[n:]
	}
	return tx.Commit()
}

// clearDeletedChunk is how many paths one statement of ClearDeletedFiles
// names: well under SQLite's limit on bound parameters.
const clearDeletedChunk = 500

// ClearDeletedFilesForGame forgets every deletion recorded for a game, for use
// when it is untracked — the records describe a folder this device no longer
// has an opinion about.
func (s *Store) ClearDeletedFilesForGame(gameID string) error {
	_, err := s.db.Exec(`DELETE FROM deleted_files WHERE game_id = ?`, gameID)
	if err != nil {
		return fmt.Errorf("clear deletion records for %s: %w", gameID, err)
	}
	return nil
}

// PruneDeletedFiles drops records older than DeletedFileRetention.
func (s *Store) PruneDeletedFiles() error {
	cutoff := time.Now().Add(-DeletedFileRetention).UnixMilli()
	_, err := s.db.Exec(`DELETE FROM deleted_files WHERE deleted_at_ms < ?`, cutoff)
	if err != nil {
		return fmt.Errorf("prune deletion records: %w", err)
	}
	return nil
}
