package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"
)

// Merge-base lineage, per save location.
//
// Every function here dispatches on the root name: the primary location ("")
// reads and writes game_peer_sync_state exactly as it always has, so the
// lineage rules that took several rounds of bug-fixing to get right run over
// untouched storage. Extra locations use game_root_sync_state, which starts
// empty and has no history to preserve.
//
// Callers in the sync engine should use these rather than the two-argument
// forms, so one code path serves every location.

// GetAgreedHashForRoot returns the last-convergence hash for one location.
func (s *Store) GetAgreedHashForRoot(gameID, peerID, root string) string {
	return readAgreedHash(s.db, gameID, peerID, root)
}

func readAgreedHash(q sqlx.Queryer, gameID, peerID, root string) (hash string) {
	query, args := `SELECT agreed_hash FROM game_peer_sync_state WHERE game_id = ? AND peer_id = ?`, []any{gameID, peerID}
	if root != "" {
		query, args = `SELECT agreed_hash FROM game_root_sync_state WHERE game_id = ? AND peer_id = ? AND root = ?`, append(args, root)
	}
	if err := sqlx.Get(q, &hash, query, args...); err != nil {
		return ""
	}
	return hash
}

// SetAgreedHashForRoot records a convergence for one location, clearing that
// location's outstanding pushed hash for the reason SetAgreedHash explains.
func (s *Store) SetAgreedHashForRoot(gameID, peerID, root, hash string) error {
	if err := s.setAgreed(gameID, peerID, root, hash); err != nil {
		return err
	}
	if hash != "" {
		s.SettleNewFolder(gameID, peerID, root)
	}
	return nil
}

func (s *Store) setAgreed(gameID, peerID, root, hash string) error {
	_, err := s.agree(gameID, peerID, root, hash, func(tx *sqlx.Tx) (bool, error) {
		if root == "" {
			return true, setMainAgreed(tx, gameID, peerID, hash)
		}
		return true, setRootAgreed(tx, gameID, peerID, root, hash)
	})
	return err
}

func setRootAgreed(tx *sqlx.Tx, gameID, peerID, root, hash string) error {
	_, err := tx.Exec(`
		INSERT INTO game_root_sync_state (game_id, peer_id, root, agreed_hash)
		SELECT ?, ?, ?, ? WHERE `+gameIsTracked+`
		ON CONFLICT(game_id, peer_id, root) DO UPDATE SET
			agreed_hash = excluded.agreed_hash,
			pushed_hash = ''`,
		gameID, peerID, root, hash, gameID)
	if err != nil {
		return fmt.Errorf("set agreed hash %s/%s/%s: %w", gameID, peerID, root, err)
	}
	return nil
}

// GetPushedHashForRoot returns the state last handed to a peer for one
// location.
func (s *Store) GetPushedHashForRoot(gameID, peerID, root string) string {
	if root == "" {
		return s.GetPushedHash(gameID, peerID)
	}
	var hash string
	if err := s.db.Get(&hash,
		`SELECT pushed_hash FROM game_root_sync_state WHERE game_id = ? AND peer_id = ? AND root = ?`,
		gameID, peerID, root); err != nil {
		return ""
	}
	return hash
}

// SetPushedHashForRoot records what was just handed to a peer for one
// location.
func (s *Store) SetPushedHashForRoot(gameID, peerID, root, hash string) error {
	if root == "" {
		return s.SetPushedHash(gameID, peerID, hash)
	}
	_, err := s.db.Exec(`
		INSERT INTO game_root_sync_state (game_id, peer_id, root, pushed_hash)
		SELECT ?, ?, ?, ? WHERE `+gameIsTracked+`
		ON CONFLICT(game_id, peer_id, root) DO UPDATE SET pushed_hash = excluded.pushed_hash`,
		gameID, peerID, root, hash, gameID)
	if err != nil {
		return fmt.Errorf("set pushed hash %s/%s/%s: %w", gameID, peerID, root, err)
	}
	return nil
}

// ForgetRootSyncState drops a location's lineage with every peer. Called
// when a root is removed from a game: leaving the rows behind would mean a
// location re-added under the same name later inherits a merge base
// describing files that may be long gone.
func (s *Store) ForgetRootSyncState(gameID, root string) error {
	_, err := s.db.Exec(`DELETE FROM game_root_sync_state WHERE game_id = ? AND root = ?`,
		gameID, root)
	if err != nil {
		return fmt.Errorf("forget root sync state %s/%s: %w", gameID, root, err)
	}
	return nil
}

// GetSyncStateForRoot returns the path sets both sides last held for one
// location. Empty sets mean this location has never synced with that peer,
// which is what makes a first sync a first sync rather than a divergence.
func (s *Store) GetSyncStateForRoot(gameID, peerID, root string) (files, dirs []string, err error) {
	if root == "" {
		return s.GetSyncState(gameID, peerID)
	}
	var row struct {
		LastSyncedFiles string `db:"last_synced_files"`
		LastSyncedDirs  string `db:"last_synced_dirs"`
	}
	dbErr := s.db.Get(&row,
		`SELECT last_synced_files, last_synced_dirs FROM game_root_sync_state
		 WHERE game_id = ? AND peer_id = ? AND root = ?`, gameID, peerID, root)
	if errors.Is(dbErr, sql.ErrNoRows) {
		return []string{}, []string{}, nil
	}
	if dbErr != nil {
		return nil, nil, fmt.Errorf("get root sync state %s/%s/%s: %w", gameID, peerID, root, dbErr)
	}
	if err := json.Unmarshal([]byte(row.LastSyncedFiles), &files); err != nil {
		return nil, nil, fmt.Errorf("unmarshal root last_synced_files: %w", err)
	}
	if err := json.Unmarshal([]byte(row.LastSyncedDirs), &dirs); err != nil {
		return nil, nil, fmt.Errorf("unmarshal root last_synced_dirs: %w", err)
	}
	return files, dirs, nil
}

// SetSyncStateForRoot replaces one location's lineage bookkeeping wholesale.
func (s *Store) SetSyncStateForRoot(gameID, peerID, root string, files, dirs []string) error {
	if root == "" {
		return s.SetSyncState(gameID, peerID, files, dirs)
	}
	if files == nil {
		files = []string{}
	}
	if dirs == nil {
		dirs = []string{}
	}
	filesJSON, err := json.Marshal(files)
	if err != nil {
		return err
	}
	dirsJSON, err := json.Marshal(dirs)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
		INSERT INTO game_root_sync_state (game_id, peer_id, root, last_synced_files, last_synced_dirs)
		SELECT ?, ?, ?, ?, ? WHERE `+gameIsTracked+`
		ON CONFLICT(game_id, peer_id, root) DO UPDATE SET
			last_synced_files = excluded.last_synced_files,
			last_synced_dirs  = excluded.last_synced_dirs`,
		gameID, peerID, root, string(filesJSON), string(dirsJSON), gameID)
	if err != nil {
		return fmt.Errorf("set root sync state %s/%s/%s: %w", gameID, peerID, root, err)
	}
	return nil
}

// SetSyncStateOnBranch is SetSyncState if the game is still on the branch the
// files were shared on.
func (s *Store) SetSyncStateOnBranch(gameID, peerID, branch string, files, dirs []string) error {
	return s.setSyncState(gameID, peerID, files, dirs, gameIsOnBranch, gameID, branch)
}

// SetSyncStateForRootIfMapped records immediate lineage only if this root
// still has the mapping generation that the serving peer advertised, and the
// game is still on the branch the files were shared on. One SQLite statement
// binds the checks and the write atomically.
func (s *Store) SetSyncStateForRootIfMapped(gameID, peerID, root, branch string, mappedMs int64, files, dirs []string) (bool, error) {
	if root == "" || mappedMs <= 0 {
		return false, nil
	}
	if files == nil {
		files = []string{}
	}
	if dirs == nil {
		dirs = []string{}
	}
	filesJSON, err := json.Marshal(files)
	if err != nil {
		return false, err
	}
	dirsJSON, err := json.Marshal(dirs)
	if err != nil {
		return false, err
	}
	result, err := s.db.Exec(`
		INSERT INTO game_root_sync_state (game_id, peer_id, root, last_synced_files, last_synced_dirs)
		SELECT ?, ?, ?, ?, ?
		WHERE `+gameIsOnBranch+` AND EXISTS (SELECT 1 FROM game_root_mapped m
			JOIN game_roots r ON r.game_id = m.game_id AND r.name = m.name
			WHERE m.game_id = ? AND m.name = ? AND m.mapped_ms = ? AND r.path != '')
		ON CONFLICT(game_id, peer_id, root) DO UPDATE SET
			last_synced_files = excluded.last_synced_files,
			last_synced_dirs = excluded.last_synced_dirs`,
		gameID, peerID, root, string(filesJSON), string(dirsJSON), gameID, branch, gameID, root, mappedMs)
	if err != nil {
		return false, fmt.Errorf("write confirmed root lineage: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// CommitRefreshedRootLineage persists an asynchronous comparison only while
// the named root still belongs to the SAME local mapping generation observed
// before the remote manifest request. A zero generation means an older mapped
// root predating mapping timestamps, not a newly re-added root.
func (s *Store) CommitRefreshedRootLineage(gameID, peerID, root string, mappedMs int64, files, dirs []string, agreedHash string) (bool, error) {
	if root == "" {
		return false, nil
	}
	if files == nil {
		files = []string{}
	}
	if dirs == nil {
		dirs = []string{}
	}
	filesJSON, err := json.Marshal(files)
	if err != nil {
		return false, err
	}
	dirsJSON, err := json.Marshal(dirs)
	if err != nil {
		return false, err
	}
	ok, err := s.agree(gameID, peerID, root, agreedHash, func(tx *sqlx.Tx) (bool, error) {
		return changed(tx.Exec(`
		INSERT INTO game_root_sync_state
		(game_id, peer_id, root, last_synced_files, last_synced_dirs, agreed_hash)
		SELECT ?, ?, ?, ?, ?, ?
		WHERE `+gameIsTracked+` AND EXISTS (
			SELECT 1 FROM game_roots r
			LEFT JOIN game_root_mapped m ON m.game_id = r.game_id AND m.name = r.name
			WHERE r.game_id = ? AND r.name = ? AND r.path != ''
				AND COALESCE(m.mapped_ms, 0) = ?)
		ON CONFLICT(game_id, peer_id, root) DO UPDATE SET
			last_synced_files = excluded.last_synced_files,
			last_synced_dirs = excluded.last_synced_dirs,
			agreed_hash = CASE WHEN excluded.agreed_hash != ''
				THEN excluded.agreed_hash ELSE game_root_sync_state.agreed_hash END,
			pushed_hash = CASE WHEN excluded.agreed_hash != ''
				THEN '' ELSE game_root_sync_state.pushed_hash END`,
			gameID, peerID, root, string(filesJSON), string(dirsJSON), agreedHash,
			gameID, gameID, root, mappedMs))
	})
	if err != nil {
		return false, fmt.Errorf("refresh named-root lineage: %w", err)
	}
	if ok && agreedHash != "" {
		s.SettleNewFolder(gameID, peerID, root)
	}
	return ok, nil
}

// changed reports whether a statement changed anything.
func changed(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

// SetResolvedRootSyncState atomically records verified remote-root adoption.
// Agreement and lineage cannot be half committed after a process interruption.
func (s *Store) SetResolvedRootSyncState(gameID, peerID, root, agreed string, files, dirs []string) error {
	if root == "" {
		return fmt.Errorf("remote-root resolution requires a named location")
	}
	if files == nil {
		files = []string{}
	}
	if dirs == nil {
		dirs = []string{}
	}
	f, err := json.Marshal(files)
	if err != nil {
		return err
	}
	d, err := json.Marshal(dirs)
	if err != nil {
		return err
	}
	ok, err := s.agree(gameID, peerID, root, agreed, func(tx *sqlx.Tx) (bool, error) {
		return changed(tx.Exec(`
		INSERT INTO game_root_sync_state
		  (game_id, peer_id, root, agreed_hash, pushed_hash, last_synced_files, last_synced_dirs)
		SELECT ?, ?, ?, ?, '', ?, ? WHERE `+gameIsTracked+`
		ON CONFLICT(game_id, peer_id, root) DO UPDATE SET
		  agreed_hash = excluded.agreed_hash,
		  pushed_hash = '',
		  last_synced_files = excluded.last_synced_files,
		  last_synced_dirs = excluded.last_synced_dirs`,
			gameID, peerID, root, agreed, string(f), string(d), gameID))
	})
	if err != nil {
		return fmt.Errorf("persist resolved root %s/%s/%s: %w", gameID, peerID, root, err)
	}
	if !ok {
		return fmt.Errorf("game %q is no longer tracked", gameID)
	}
	if agreed != "" {
		s.SettleNewFolder(gameID, peerID, root)
	}
	return nil
}
