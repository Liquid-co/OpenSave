package store

import "fmt"

// UnfinishedChange is a change to a game's save that has begun and has not been
// reported finished: a restore, a switch of branch, or a sync putting what it
// fetched in place (snapshot/unfinished.go).
type UnfinishedChange struct {
	GameID    string `db:"game_id"`
	StartedAt int64  `db:"started_at"` // Unix nanoseconds; tells one change from the next
	SafetyID  string `db:"safety_id"`  // the snapshot of the save before; "" when there was none
	TargetID  string `db:"target_id"`  // the snapshot being put in place; "" for a sync
	Branch    string `db:"branch"`     // the branch the game was on before
	Incoming  string `db:"incoming"`   // JSON of snapshot.Incoming
}

// BeginChange records a change about to be made to a game's save.
func (s *Store) BeginChange(c UnfinishedChange) error {
	_, err := s.db.NamedExec(`
		INSERT OR REPLACE INTO unfinished_changes (game_id, started_at, safety_id, target_id, branch, incoming)
		VALUES (:game_id, :started_at, :safety_id, :target_id, :branch, :incoming)`, c)
	if err != nil {
		return fmt.Errorf("record the change begun to %s: %w", c.GameID, err)
	}
	return nil
}

// EndChange forgets a change that is over, and no other one of the game.
func (s *Store) EndChange(c UnfinishedChange) error {
	if _, err := s.db.Exec(`DELETE FROM unfinished_changes WHERE game_id = ? AND started_at = ?`, c.GameID, c.StartedAt); err != nil {
		return fmt.Errorf("record the change to %s as finished: %w", c.GameID, err)
	}
	return nil
}

// UnfinishedChanges lists the changes begun and not finished.
func (s *Store) UnfinishedChanges() ([]UnfinishedChange, error) {
	out := []UnfinishedChange{}
	if err := s.db.Select(&out, `SELECT game_id, started_at, safety_id, target_id, branch, incoming FROM unfinished_changes ORDER BY started_at`); err != nil {
		return nil, fmt.Errorf("list the changes not finished: %w", err)
	}
	return out, nil
}
