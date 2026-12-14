package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// SharedLook is how the app looks, when it is shared between devices
// (migrations/0049_shared_look.sql). Look is the app's own JSON, opaque here.
type SharedLook struct {
	Look      string `db:"look" json:"look"`
	ChangedMs int64  `db:"changed_ms" json:"changedMs"`
	Shared    bool   `db:"shared" json:"shared"`
}

// MaxLookBytes caps a look: a handful of themes of your own, each capped at
// 16 KB by the app, fits with room to spare.
const MaxLookBytes = 256 << 10

// GetSharedLook is the look kept here, or the zero value when none was.
func (s *Store) GetSharedLook() (SharedLook, error) {
	var l SharedLook
	err := s.db.Get(&l, `SELECT look, changed_ms, shared FROM shared_look WHERE id = 1`)
	if errors.Is(err, sql.ErrNoRows) {
		return SharedLook{}, nil
	}
	if err != nil {
		return SharedLook{}, fmt.Errorf("shared look: %w", err)
	}
	return l, nil
}

// SetSharedLook keeps a look.
func (s *Store) SetSharedLook(l SharedLook) error {
	if len(l.Look) > MaxLookBytes {
		return fmt.Errorf("a look of %d bytes is more than %d", len(l.Look), MaxLookBytes)
	}
	if _, err := s.db.Exec(`INSERT INTO shared_look (id, look, changed_ms, shared) VALUES (1, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET look = excluded.look, changed_ms = excluded.changed_ms, shared = excluded.shared`,
		l.Look, l.ChangedMs, l.Shared); err != nil {
		return fmt.Errorf("keep shared look: %w", err)
	}
	return nil
}
