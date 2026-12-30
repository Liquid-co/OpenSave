package store

import "fmt"

// CloudCopy is a snapshot this device has put in the cloud. See
// migrations/0053_cloud_sent.sql.
type CloudCopy struct {
	RemoteName string `db:"remote_name"`
	GameID     string `db:"game_id"`
	Kind       string `db:"kind"`
	// MadeBy is the paired device whose snapshot it is, as its heads in the
	// cloud name it (cloud.DeviceKey); empty for one taken here.
	MadeBy string `db:"made_by"`
}

// What a snapshot was when its copy went up (CloudCopy.Kind).
const (
	CopyAuto   = "auto"
	CopySafety = "safety"
	CopyManual = "manual"
)

// CopyKind is the kind of copy a snapshot makes.
func CopyKind(snap Snapshot) string {
	switch {
	case snap.Safety:
		return CopySafety
	case snap.IsSystemAuto:
		return CopyAuto
	}
	return CopyManual
}

// NoteCloudCopy records a copy as this device's.
func (s *Store) NoteCloudCopy(c CloudCopy) error {
	_, err := s.db.NamedExec(`
		INSERT INTO cloud_sent (remote_name, game_id, kind, made_by)
		VALUES (:remote_name, :game_id, :kind, :made_by)
		ON CONFLICT(remote_name) DO UPDATE SET kind = excluded.kind, made_by = excluded.made_by`, c)
	if err != nil {
		return fmt.Errorf("note the cloud copy %s: %w", c.RemoteName, err)
	}
	return nil
}

// CloudCopies returns this device's copies of one game, by name.
func (s *Store) CloudCopies(gameID string) (map[string]CloudCopy, error) {
	var rows []CloudCopy
	if err := s.db.Select(&rows, `
		SELECT remote_name, game_id, kind, made_by FROM cloud_sent WHERE game_id = ?`, gameID); err != nil {
		return nil, fmt.Errorf("list the cloud copies of %s: %w", gameID, err)
	}
	out := make(map[string]CloudCopy, len(rows))
	for _, c := range rows {
		out[c.RemoteName] = c
	}
	return out, nil
}

// ForgetCloudCopy drops the record of a copy that has been deleted.
func (s *Store) ForgetCloudCopy(remoteName string) error {
	if _, err := s.db.Exec(`DELETE FROM cloud_sent WHERE remote_name = ?`, remoteName); err != nil {
		return fmt.Errorf("forget the cloud copy %s: %w", remoteName, err)
	}
	return nil
}
