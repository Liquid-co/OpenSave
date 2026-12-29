package store

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// The list of files that shouldn't sync is one per game, shared by every
// device that syncs it. It used to be each device's own: a file excluded on
// one was still synced by the others, which took it from there and asked about
// it once a minute, and one taken off the list on one stayed off on the rest.
//
// The later change counts, as for "Sync automatically" (autosync.go). What a
// restore leaves alone besides (Game.RestoreIgnore) stays each device's own.

// SyncList is a game's list of files that shouldn't sync as one device has it.
type SyncList struct {
	List string `json:"list"` // Game.SyncIgnore
	// At is when it was changed, on whichever device that was, in Unix
	// milliseconds; 0 if it never was since the list is shared.
	At int64 `json:"at"`
}

// MaxSyncList is how long a list may be, in bytes. It goes along with every
// answer about the game's files.
const MaxSyncList = 1 << 20

// ErrSyncListTooLong is a list longer than MaxSyncList.
var ErrSyncListTooLong = errors.New("the list of files that shouldn't sync is too long; a pattern such as *.log can stand for many files")

// Changed is the list with another text, as changed on this device now. That
// counts as later than any change this device knows of, whatever the clocks of
// the others say.
func (l SyncList) Changed(text string) SyncList {
	return SyncList{List: text, At: max(time.Now().UnixMilli(), l.At+1)}
}

// GivesWayTo reports whether another device's list is the one to go by.
//
// Two from before the list was shared say nothing of which is the later. A
// device without one takes the other's; two that differ both stay, until
// somebody changes either: put together, a "!" line of one could bring back
// what the other leaves out.
func (l SyncList) GivesWayTo(theirs SyncList) bool {
	switch {
	case theirs.At < 0 || theirs.At > latestAutoSyncAt || len(theirs.List) > MaxSyncList:
		return false
	case theirs.At != l.At:
		return theirs.At > l.At
	case l.At == 0:
		return strings.TrimSpace(l.List) == "" && strings.TrimSpace(theirs.List) != ""
	}
	return theirs.List > l.List // the same moment: either, as long as both devices pick the same
}

// SyncListOf is a game's list as it is on this device.
func (s *Store) SyncListOf(gameID string) (SyncList, error) {
	var found []struct {
		List string `db:"sync_ignore"`
		At   int64  `db:"changed_at"`
	}
	err := s.db.Select(&found, `SELECT g.sync_ignore, COALESCE(l.changed_at, 0) AS changed_at
		FROM games g LEFT JOIN sync_lists l ON l.game_id = g.id WHERE g.id = ?`, gameID)
	if err != nil {
		return SyncList{}, fmt.Errorf("read the exclusions of %s: %w", gameID, err)
	}
	if len(found) == 0 {
		return SyncList{}, ErrNotFound
	}
	return SyncList{List: found[0].List, At: found[0].At}, nil
}

// ReplaceSyncList puts now in the place of was, and reports whether it did:
// not if the list is another one by this time. rules is what the game was
// synced under until now (NoteFormerRules), and hash the last snapshot's under
// the new list, for a game whose last one is still hashWas.
func (s *Store) ReplaceSyncList(gameID string, was, now SyncList, rules, hashWas, hash string) (bool, error) {
	if len(now.List) > MaxSyncList {
		return false, ErrSyncListTooLong
	}
	tx, err := s.db.Beginx()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	failed := func(err error) error { return fmt.Errorf("change the exclusions of %s: %w", gameID, err) }

	// One statement, so a list that arrives as another is written is either
	// seen by it or comes after it.
	res, err := tx.Exec(`UPDATE games SET
			last_manifest_hash = CASE
				WHEN sync_ignore = ?1 THEN last_manifest_hash
				WHEN COALESCE(last_manifest_hash, '') = ?2 THEN ?3
				ELSE '' END,
			sync_ignore = ?1
		WHERE id = ?4 AND sync_ignore = ?5
			AND COALESCE((SELECT changed_at FROM sync_lists WHERE game_id = games.id), 0) = ?6`,
		now.List, hashWas, hash, gameID, was.List, was.At)
	if err != nil {
		return false, failed(err)
	}
	if err := checkRowAffected(res); errors.Is(err, ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, failed(err)
	}
	if _, err := tx.Exec(`INSERT INTO sync_lists (game_id, changed_at) VALUES (?, ?)
		ON CONFLICT (game_id) DO UPDATE SET changed_at = excluded.changed_at`, gameID, now.At); err != nil {
		return false, failed(err)
	}
	if now.List != was.List {
		if err := noteFormerRulesTx(tx, gameID, rules); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}
