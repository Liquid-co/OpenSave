package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// A save location given another folder.
//
// What this device and its peers agreed on was the save in the old folder.
// Kept, it was read against the new one: files that differed were newer
// versions of the save, and files it lacked had been deleted. So the save in
// the new folder replaced the other device's, which lost whatever the new
// folder did not hold, and nobody was asked.
//
// So all of it goes, in the transaction that changes the folder: the paths
// both held, the agreed state, the state handed over, the deletions recorded,
// a hold over the old folder's files, and which save the game was at. And each
// paired device is noted as one this location is yet to be settled with
// (NewFolder), which is undone by the next agreement with it. Until then a
// difference is asked about whatever the clocks say, and the peer is not
// served the location: it still has its own side of the old agreement, and
// would read the new folder against that (syncengine, p2p).
//
// Not for a folder holding the same save as before — a game moved to another
// drive, its saves with it: UpdateGameMoved.

// noteNewFolder is the kind of peer note that says a location is in a folder
// not yet settled with that peer; the location's name follows it.
const noteNewFolder = "new_folder:"

// NewFolder reports whether a location has been given another folder since
// this device last agreed with the peer on what it holds. root is "" for the
// main save folder.
func (s *Store) NewFolder(gameID, peerID, root string) bool {
	return peerID != "" && s.PeerNote(gameID, peerID, noteNewFolder+root) != ""
}

// NewFolders lists the locations of the game not yet settled with the peer, ""
// being the main save folder.
func (s *Store) NewFolders(gameID, peerID string) []string {
	var roots []string
	if err := s.db.Select(&roots, `SELECT substr(kind, ?) FROM peer_notes
		WHERE game_id = ? AND peer_id = ? AND substr(kind, 1, ?) = ? ORDER BY kind`,
		len(noteNewFolder)+1, gameID, peerID, len(noteNewFolder), noteNewFolder); err != nil {
		return nil
	}
	return roots
}

// SettleNewFolder says a location's new folder has been settled with a peer:
// what it holds has been compared with the peer's save, and either the two are
// the same or the peer is about to be given what it lacks. So has a save that
// was put back in it (put_back.go).
func (s *Store) SettleNewFolder(gameID, peerID, root string) {
	for _, kind := range []string{noteNewFolder, notePutBack} {
		if s.PeerNote(gameID, peerID, kind+root) != "" {
			s.ClearPeerNote(gameID, peerID, kind+root)
		}
	}
}

// settleAgreed is SettleNewFolder for whatever records an agreement.
func (s *Store) settleAgreed(gameID, peerID, root, agreed string) {
	if agreed != "" {
		s.SettleNewFolder(gameID, peerID, root)
		s.noteAgreed(gameID, peerID, root, agreed)
	}
}

// HasSynced reports whether a location of the game has ever been synced with
// the peer, in the folder it is in now. When the two devices last synced is
// kept per device, and so says nothing about a game added since.
func (s *Store) HasSynced(gameID, peerID, root string) bool {
	var one int
	if root != "" {
		return s.db.Get(&one, `SELECT 1 FROM game_root_sync_state WHERE game_id = ? AND peer_id = ? AND root = ?`,
			gameID, peerID, root) == nil
	}
	return s.db.Get(&one, `SELECT 1 FROM game_peer_sync_state s WHERE game_id = ? AND peer_id = ? AND `+hasSynced, gameID, peerID) == nil
}

// hasSynced is true of a game_peer_sync_state row, s, that records a sync.
const hasSynced = `(s.last_synced != '' OR s.agreed_hash != '' OR s.pushed_hash != ''
	OR s.last_synced_files NOT IN ('', '[]') OR s.last_synced_dirs NOT IN ('', '[]'))`

// noteSyncedUntil is the kind of peer note that says when a game, untracked
// since, last synced with that peer, and in which folder: the time, in Unix
// milliseconds, a space, and the folder.
//
// Untracking forgets what the two agreed, because files can go missing from
// the folder while nothing tracks it (ForgetGameSyncState). When they last
// synced says nothing about any file, and it is what tells a game tracked
// again after playing on from one played on both devices meanwhile: without
// it, both were asked about.
const noteSyncedUntil = "synced_until"

// SyncedUntil is when a game tracked again, in the folder it had, last synced
// with the peer before it was untracked: Unix milliseconds, or 0.
func (s *Store) SyncedUntil(gameID, peerID string) int64 {
	ms, _ := parseSyncedUntil(s.PeerNote(gameID, peerID, noteSyncedUntil))
	return ms
}

func parseSyncedUntil(value string) (ms int64, folder string) {
	at, folder, _ := strings.Cut(value, " ")
	ms, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		return 0, ""
	}
	return ms, folder
}

// syncedUntilTx collects the notes to keep of a game being untracked, by peer,
// before what it agreed is forgotten.
func syncedUntilTx(tx *sqlx.Tx, gameID string) (map[string]string, error) {
	var folder string // where it was, which its tombstone remembers
	if err := tx.Get(&folder, `SELECT save_path FROM untracked_games WHERE game_id = ?`, gameID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var rows []struct {
		PeerID string `db:"peer_id"`
		Value  string `db:"value"`
	}
	notes := map[string]string{}
	// Never synced since it was tracked again: what the last time left stands.
	if err := tx.Select(&rows, `SELECT peer_id, value FROM peer_notes WHERE game_id = ? AND kind = ?`, gameID, noteSyncedUntil); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if _, was := parseSyncedUntil(r.Value); sameFolder(was, folder) {
			notes[r.PeerID] = r.Value
		}
	}
	rows = nil
	// The time kept per device, for a game synced before there was one per game.
	if err := tx.Select(&rows, `SELECT s.peer_id, COALESCE(NULLIF(s.last_synced, ''), p.last_synced, '') AS value
		FROM game_peer_sync_state s JOIN peers p ON p.id = s.peer_id WHERE s.game_id = ? AND `+hasSynced, gameID); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if at, err := time.Parse(time.RFC3339, r.Value); err == nil {
			notes[r.PeerID] = fmt.Sprintf("%d %s", at.UnixMilli(), folder)
		}
	}
	return notes, nil
}

// sameFolder compares two folders as this system tells names apart.
func sameFolder(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// SaveFolderSince is when the game's main save folder became the one it is
// now, in Unix milliseconds, or 0 when it has been the same one for as long as
// that has been recorded. As GameRootsMappedSince is for the other locations:
// a snapshot from before says nothing about what this folder held.
func (s *Store) SaveFolderSince(gameID string) int64 {
	var ms int64
	if err := s.db.Get(&ms, `SELECT mapped_ms FROM game_root_mapped WHERE game_id = ? AND name = ''`, gameID); err != nil {
		return 0
	}
	return ms
}

// FoldersSince is SaveFolderSince and GameRootsMappedSince together, the main
// folder under "". Nil when it cannot be read, which means nothing is known to
// be new.
func (s *Store) FoldersSince(gameID string) map[string]int64 {
	out, err := s.GameRootsMappedSince(gameID)
	if err != nil {
		return nil
	}
	if ms := s.SaveFolderSince(gameID); ms > 0 {
		out[""] = ms
	}
	return out
}

// DateFoldersAfter is told of a snapshot taken at takenMs that began when the
// locations had been in their folders since began (FoldersSince). One given
// another folder while it was being written is in it since after the snapshot:
// what that holds was read from the folder before.
func (s *Store) DateFoldersAfter(gameID string, began map[string]int64, takenMs int64) error {
	for root, ms := range s.FoldersSince(gameID) {
		if ms == began[root] || ms > takenMs {
			continue
		}
		if _, err := s.db.Exec(`UPDATE game_root_mapped SET mapped_ms = ? WHERE game_id = ? AND name = ? AND mapped_ms = ?`,
			takenMs+1, gameID, root, ms); err != nil {
			return fmt.Errorf("date the new folder of %s: %w", gameID, err)
		}
	}
	return nil
}

// newFolderTx forgets what was agreed on a location that has just been given
// another folder. See the top of this file.
func newFolderTx(tx *sqlx.Tx, gameID, root string) error {
	now := time.Now().UnixMilli()
	var err error
	if root == "" {
		// The other locations' times are written where they are mapped
		// (AddGameRoot), which also has to keep them apart.
		var prior int64
		if e := tx.Get(&prior, `SELECT mapped_ms FROM game_root_mapped WHERE game_id = ? AND name = ''`, gameID); e != nil && !errors.Is(e, sql.ErrNoRows) {
			return fmt.Errorf("new save folder of %s: %w", gameID, e)
		}
		// And after every snapshot of the folder before it, one dated by a
		// clock that has been put right since included.
		var taken int64
		if e := tx.Get(&taken, `SELECT COALESCE(MAX(CAST(substr(id, 6) AS INTEGER)), 0) FROM snapshots
			WHERE game_id = ? AND substr(id, 1, 5) = 'snap_'`, gameID); e != nil {
			return fmt.Errorf("new save folder of %s: %w", gameID, e)
		}
		now = max(now, prior+1, taken+1)
		_, err = tx.Exec(`INSERT INTO game_root_mapped (game_id, name, mapped_ms) VALUES (?, '', ?)
			ON CONFLICT(game_id, name) DO UPDATE SET mapped_ms = excluded.mapped_ms`, gameID, now)
		if err == nil {
			_, err = tx.Exec(`UPDATE game_peer_sync_state SET last_synced_files = '[]', last_synced_dirs = '[]',
				agreed_hash = '', pushed_hash = '', last_synced = '' WHERE game_id = ?`, gameID)
		}
		if err == nil {
			// What "Keep mine" declined was declined for the old folder's save,
			// and that was the one synced when last synced.
			_, err = tx.Exec(`DELETE FROM peer_notes WHERE game_id = ? AND kind IN (?, ?)`, gameID, NoteDeclined, noteSyncedUntil)
		}
	} else {
		_, err = tx.Exec(`DELETE FROM game_root_sync_state WHERE game_id = ? AND root = ?`, gameID, root)
		if err == nil {
			_, err = tx.Exec(`DELETE FROM peer_notes WHERE game_id = ? AND kind = ?`, gameID, DeclinedNote(root))
		}
	}
	if err == nil {
		_, err = tx.Exec(`DELETE FROM deleted_files WHERE game_id = ? AND root = ?`, gameID, root)
	}
	if err == nil {
		err = forgetHeldTx(tx, gameID, root)
	}
	if err == nil {
		// Noticed again if another location is still empty.
		_, err = tx.Exec(`DELETE FROM deletion_holds WHERE game_id = ?`, gameID)
	}
	if err == nil {
		err = noteNewFolderTx(tx, gameID, root, now)
	}
	if err != nil {
		return fmt.Errorf("forget what %s agreed on its old folder: %w", gameID, err)
	}
	return restartCloudHeadTx(tx, gameID)
}

func noteNewFolderTx(tx *sqlx.Tx, gameID, root string, now int64) error {
	_, err := tx.Exec(`INSERT INTO peer_notes (game_id, peer_id, kind, value) SELECT ?, id, ?, ? FROM peers WHERE true
		ON CONFLICT (game_id, peer_id, kind) DO UPDATE SET value = excluded.value`, gameID, noteNewFolder+root, fmt.Sprint(now))
	return err
}

// trackedAgainTx is for a game that has just been tracked: one that was
// tracked here before, and forgot what it agreed with its peers when it was
// untracked, is in a folder not settled with them. A peer that was off at the
// time still has its side of it. And tracked in another folder than it had, it
// was given another folder.
func trackedAgainTx(tx *sqlx.Tx, gameID, folder string) error {
	if before, err := trackedBeforeTx(tx, gameID); err != nil || !before {
		return err
	}
	var notes []string
	if err := tx.Select(&notes, `SELECT value FROM peer_notes WHERE game_id = ? AND kind = ?`, gameID, noteSyncedUntil); err != nil {
		return fmt.Errorf("look up where %s was: %w", gameID, err)
	}
	for _, n := range notes {
		if _, was := parseSyncedUntil(n); !sameFolder(was, folder) {
			return newFolderTx(tx, gameID, "")
		}
	}
	if err := noteNewFolderTx(tx, gameID, "", time.Now().UnixMilli()); err != nil {
		return fmt.Errorf("note that %s is tracked again: %w", gameID, err)
	}
	return nil
}

// trackedBeforeTx reports whether the game was untracked here at some time,
// and forgot what it had agreed.
func trackedBeforeTx(tx *sqlx.Tx, gameID string) (bool, error) {
	var one int
	err := tx.Get(&one, `SELECT 1 FROM game_sync_forgotten WHERE game_id = ?`, gameID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look up whether %s was tracked before: %w", gameID, err)
	}
	return true, nil
}
