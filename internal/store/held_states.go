package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/jmoiron/sqlx"
)

// Which states of a save this device has held, and in what order. See
// migrations/0054_held_states.sql for why.

// heldStatesKept is how many are remembered per save location.
const heldStatesKept = 200

// NoteHeld records that a save location here holds the files hash is of. The
// state it was at already is not another one.
func (s *Store) NoteHeld(gameID, root, hash string) error {
	if hash == "" {
		return nil
	}
	var last string
	err := s.db.Get(&last, `SELECT hash FROM held_states WHERE game_id = ? AND root = ? ORDER BY seq DESC LIMIT 1`, gameID, root)
	if err == nil && last == hash {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read the last state of %s: %w", gameID, err)
	}
	if _, err := s.db.Exec(`INSERT INTO held_states (game_id, root, hash) SELECT ?, ?, ? WHERE `+gameIsTracked,
		gameID, root, hash, gameID); err != nil {
		return fmt.Errorf("record a state of %s: %w", gameID, err)
	}
	_, err = s.db.Exec(`DELETE FROM held_states WHERE game_id = ? AND root = ? AND seq <=
		(SELECT seq FROM held_states WHERE game_id = ? AND root = ? ORDER BY seq DESC LIMIT 1 OFFSET ?)`,
		gameID, root, gameID, root, heldStatesKept)
	return err
}

// agree records what a save location was agreed on with a peer to be, by record,
// and where this device was then, in one step. With only the first of the two
// written, it read as an agreement from before states were recorded. A peer that
// asked in between was told no states, did not see that this save carries on
// from its own, and its user was asked to choose between the two.
//
// ok is what record returns: whether there was anything to record it for.
func (s *Store) agree(gameID, peerID, root, hash string, record func(tx *sqlx.Tx) (ok bool, err error)) (ok bool, err error) {
	tx, err := s.db.Beginx()
	if err != nil {
		return false, fmt.Errorf("record what %s was agreed on to be: %w", gameID, err)
	}
	defer tx.Rollback()
	if ok, err := record(tx); err != nil || !ok {
		return false, err
	}
	if hash != "" {
		if err := noteAgreed(tx, gameID, peerID, root, hash); err != nil {
			return false, fmt.Errorf("record what %s was agreed on to be: %w", gameID, err)
		}
	}
	return true, tx.Commit()
}

// noteAgreed records where this device was when it agreed on hash with a peer:
// at that state, if it is known to have held it, and otherwise after all it
// has held so far. Of the same state it is the same agreement, seen again.
func noteAgreed(tx *sqlx.Tx, gameID, peerID, root, hash string) error {
	_, err := tx.Exec(`
		INSERT INTO agreed_states (game_id, peer_id, root, hash, count, seq)
		SELECT ?, ?, ?, ?, 1, COALESCE(
			(SELECT MAX(seq) FROM held_states WHERE game_id = ? AND root = ? AND hash = ?),
			(SELECT MAX(seq) + 1 FROM held_states), 1)
		WHERE `+gameIsTracked+`
		ON CONFLICT (game_id, peer_id, root) DO UPDATE SET
			count = CASE WHEN hash = excluded.hash THEN count ELSE count + 1 END,
			hash  = excluded.hash,
			seq   = excluded.seq`,
		gameID, peerID, root, hash, gameID, root, hash, gameID)
	return err
}

// Agreement is what a device last agreed on with a peer about a save location.
type Agreement struct {
	Hash string `json:"hash" db:"hash"`
	// Count is how many agreements the two have had, this one included.
	Count int64 `json:"count" db:"count"`
	// Since is the states the device has held since, oldest first; the last is
	// the one it is at.
	Since []string `json:"since,omitempty"`

	seq int64
}

// sinceSent is how many states Agreement.Since goes back: it goes to a peer
// with every answer.
const sinceSent = 40

// AgreementWith returns what this device last agreed on with a peer about a
// save location, and the states it has held since. Of an agreement from before
// states were recorded, the hash alone.
func (s *Store) AgreementWith(gameID, peerID, root string) (a Agreement) {
	tx, err := s.db.Beginx() // all of one moment (agree)
	if err != nil {
		return a
	}
	defer tx.Rollback()
	if a.Hash = readAgreedHash(tx, gameID, peerID, root); a.Hash == "" {
		return a
	}
	if err := tx.QueryRow(`SELECT count, seq FROM agreed_states WHERE game_id = ? AND peer_id = ? AND root = ? AND hash = ?`,
		gameID, peerID, root, a.Hash).Scan(&a.Count, &a.seq); err != nil {
		return a
	}
	a.Since = heldSince(tx, gameID, root, a.Hash, a.seq)
	return a
}

// heldSince returns the states of a save location held after hash was at seq.
func heldSince(q sqlx.Queryer, gameID, root, hash string, seq int64) (held []string) {
	_ = sqlx.Select(q, &held, `SELECT hash FROM (SELECT seq, hash FROM held_states
		WHERE game_id = ? AND root = ? AND (seq > ? OR seq = ? AND hash != ?) ORDER BY seq DESC LIMIT ?) ORDER BY seq`,
		gameID, root, seq, seq, hash, sinceSent)
	return held
}

// AgreementAsOf is AgreementWith, given what the peer says the two last agreed
// on, in theirs. A report that was lost or is late leaves the two records
// different, and the later one holds, if this device knows the state: later is
// whether that is the peer's.
//
// The later one is the one with the higher count. The counts are the same where
// one of the two devices had missed another agreement before. Then the peer's is
// the later one if the peer has not held the state agreed on here since: it held
// that one before its own.
func (s *Store) AgreementAsOf(gameID, peerID, root string, theirs Agreement) (a Agreement, later bool) {
	a = s.AgreementWith(gameID, peerID, root)
	switch {
	case a.Count == 0 || theirs.Count < a.Count:
	case theirs.Hash != a.Hash && theirs.Count == a.Count && (slices.Contains(theirs.Since, a.Hash) || len(theirs.Since) >= sinceSent):
	case theirs.Hash == a.Hash:
		// The same, reached here in fewer steps.
		_, _ = s.db.Exec(`UPDATE agreed_states SET count = ? WHERE game_id = ? AND peer_id = ? AND root = ? AND hash = ? AND count < ?`,
			theirs.Count, gameID, peerID, root, a.Hash, theirs.Count)
		a.Count = theirs.Count
	default:
		if at := s.lastHeld(gameID, root, theirs.Hash); at >= a.seq {
			return Agreement{Hash: theirs.Hash, Count: theirs.Count, seq: at, Since: heldSince(s.db, gameID, root, theirs.Hash, at)}, true
		}
	}
	return a, false
}

// HasHeld reports whether a save location here is known to have held a state.
func (s *Store) HasHeld(gameID, root, hash string) bool { return s.lastHeld(gameID, root, hash) > 0 }

// lastHeld is where in the order a state was last held, 0 for never.
func (s *Store) lastHeld(gameID, root, hash string) (seq int64) {
	_ = s.db.Get(&seq, `SELECT COALESCE(MAX(seq), 0) FROM held_states WHERE game_id = ? AND root = ? AND hash = ?`, gameID, root, hash)
	return seq
}

// forgetHeldTx forgets what a game's save location has held, or every one of
// them for root "*", with the agreements it was read against: another folder,
// another branch, or a game no longer tracked.
func forgetHeldTx(tx *sqlx.Tx, gameID, root string) error {
	for _, table := range []string{"held_states", "agreed_states"} {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE game_id = ? AND (root = ? OR ? = '*')`, gameID, root, root); err != nil {
			return fmt.Errorf("forget the states of %s: %w", gameID, err)
		}
	}
	return nil
}
