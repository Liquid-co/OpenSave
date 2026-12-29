package store

import (
	"errors"
	"fmt"
	"time"
)

// "Sync automatically" is one switch per game, shared by every device that
// syncs it. It used to be each device's own: turned off on one, the game went
// on syncing, because the others still had it on and asked for the save, or
// had this device fetch theirs.
//
// The later choice counts. Devices tell each other theirs at once when it is
// made, and again with every request for a game's files (p2p/autosync.go),
// which is how one that was away learns of it.

// AutoSync is a game's "Sync automatically" switch as one device has it.
type AutoSync struct {
	On bool `json:"on"`
	// At is when it was chosen, on whichever device that was, in Unix
	// milliseconds; 0 if it never was.
	At int64 `json:"at"`
}

// latestAutoSyncAt bounds the times taken from other devices. Anything past it
// is not a time, and counting one up from there would leave the range the
// database keeps whole numbers in.
const latestAutoSyncAt = 1 << 53

// SetAutoSync turns a game's switch on or off, as chosen on this device. That
// counts as later than any choice this device knows of, whatever the clocks
// of the others say.
func (s *Store) SetAutoSync(gameID string, on bool) error {
	res, err := s.db.Exec(`UPDATE games SET auto_sync = ?, auto_sync_at = MAX(?, auto_sync_at + 1) WHERE id = ?`,
		on, time.Now().UnixMilli(), gameID)
	if err != nil {
		return fmt.Errorf("set auto-sync of %s: %w", gameID, err)
	}
	return checkRowAffected(res)
}

// TakeAutoSync follows another device's switch where that was chosen later
// than the one here, and reports whether it turned this one on or off.
//
// Two chosen at the same time are off: that is every game from before the
// switch was shared, where off is what somebody chose and on only what a game
// starts with.
func (s *Store) TakeAutoSync(gameID string, theirs AutoSync) (changed bool, err error) {
	if theirs.At < 0 || theirs.At > latestAutoSyncAt {
		return false, nil
	}
	// One statement each, so a choice made here at the same moment is either
	// seen by it or made after it.
	res, err := s.db.Exec(`UPDATE games SET auto_sync = ?, auto_sync_at = ?
		WHERE id = ? AND auto_sync <> ? AND (auto_sync_at < ? OR (auto_sync_at = ? AND auto_sync = 1))`,
		theirs.On, theirs.At, gameID, theirs.On, theirs.At, theirs.At)
	if err != nil {
		return false, fmt.Errorf("take auto-sync of %s: %w", gameID, err)
	}
	switch err := checkRowAffected(res); {
	case err == nil:
		return true, nil
	case !errors.Is(err, ErrNotFound):
		return false, err
	}
	// The same on both, chosen again there: known from here on, so that the
	// next choice made here counts as later than it.
	if _, err := s.db.Exec(`UPDATE games SET auto_sync_at = ? WHERE id = ? AND auto_sync = ? AND auto_sync_at < ?`,
		theirs.At, gameID, theirs.On, theirs.At); err != nil {
		return false, fmt.Errorf("take auto-sync of %s: %w", gameID, err)
	}
	return false, nil
}
