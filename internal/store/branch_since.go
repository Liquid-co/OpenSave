package store

import "fmt"

// BranchSince is when a game came to a branch it is on, or was on until now:
// see migrations/0055_branch_since.sql. Switches from before that was recorded
// come before every one after it, and among themselves in this order: never
// switched, switched to another branch than the first, and switched here by
// hand with devices still to follow.
func (s *Store) BranchSince(gameID, branch string) int64 {
	var row struct {
		Branch string `db:"branch"`
		AtMs   int64  `db:"at_ms"`
	}
	if err := s.db.Get(&row, `SELECT branch, at_ms FROM branch_since WHERE game_id = ?`, gameID); err == nil {
		if row.Branch != branch {
			return row.AtMs + 1
		}
		return row.AtMs
	}
	var left int
	_ = s.db.Get(&left, `SELECT COUNT(*) FROM peer_notes WHERE game_id = ? AND kind = ?`, gameID, NoteLeftBranch)
	switch {
	case left > 0:
		return 2
	case branch != "main":
		return 1
	}
	return 0
}

// SetBranchSince records when a game came to the branch it is on now.
func (s *Store) SetBranchSince(gameID, branch string, atMs int64) error {
	if _, err := s.db.Exec(`INSERT INTO branch_since (game_id, branch, at_ms) SELECT ?, ?, ? WHERE `+gameIsTracked+`
		ON CONFLICT (game_id) DO UPDATE SET branch = excluded.branch, at_ms = excluded.at_ms`,
		gameID, branch, atMs, gameID); err != nil {
		return fmt.Errorf("record when %s came to branch %q: %w", gameID, branch, err)
	}
	return nil
}

// ForgetSharedState forgets what this device and its peers were last known to
// share of a game, as switching its branch does.
func (s *Store) ForgetSharedState(gameID string) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := forgetSharedTx(tx, gameID); err != nil {
		return err
	}
	return tx.Commit()
}
