package store

import (
	"fmt"
	"strconv"
	"strings"
)

// A save that was emptied here and put back from a snapshot, as it was before
// the last one this device held.
//
// A save goes to the other devices as soon as it changes, and into a snapshot
// here a moment later. Emptied in between, or while the snapshot could not be
// made, what can be put back is the one before. To the other devices it read
// as this device's next change, and they gave up the newer save they had for
// it. Putting a save back after it was emptied is not going back to an old one
// (that is a restore, and does go to the others): it is to be as it last was.
//
// So each paired device is noted as one that can have it, until this device
// has synced with it: it is not given this one meanwhile (WithheldPutBack), and
// what it has from after this one is taken (syncengine/putback.go).

// notePutBack is the kind of peer note for that; the location's name follows
// it. The value is where the states held ended when the save was emptied
// (held_states.seq), a space, and the hash of what was put back, which is empty
// while the files are still being put in place.
const notePutBack = "put_back:"

// PuttingBack notes that a game's save is about to be put back, and returns
// where the states it has held ended.
func (s *Store) PuttingBack(gameID string) (upTo int64, err error) {
	if err := s.db.Get(&upTo, `SELECT COALESCE(MAX(seq), 0) FROM held_states WHERE game_id = ?`, gameID); err != nil {
		return 0, fmt.Errorf("the states %s has held: %w", gameID, err)
	}
	return upTo, s.notePutBack(gameID, "", upTo, "")
}

func (s *Store) notePutBack(gameID, root string, upTo int64, hash string) error {
	if _, err := s.db.Exec(`INSERT INTO peer_notes (game_id, peer_id, kind, value) SELECT ?, id, ?, ? FROM peers WHERE `+gameIsTracked+`
		ON CONFLICT (game_id, peer_id, kind) DO UPDATE SET value = excluded.value`,
		gameID, notePutBack+root, fmt.Sprintf("%d %s", upTo, hash), gameID); err != nil {
		return fmt.Errorf("note that %s was put back: %w", gameID, err)
	}
	return nil
}

// PutBackAt records what a location was put back at. The notes stay where this
// device has held another state after it, up to upTo, and go otherwise. One it
// is not known to have held is from before those that are: from before the game
// followed a switch to another branch, say, which starts the list again. A save
// made here is on it from its snapshot on (syncengine.NoteSave).
func (s *Store) PutBackAt(gameID, root, hash string, upTo int64) error {
	var later bool
	if err := s.db.Get(&later, `SELECT EXISTS (SELECT 1 FROM held_states WHERE game_id = ? AND root = ? AND hash != ? AND seq <= ?
		AND seq > (SELECT COALESCE(MAX(seq), 0) FROM held_states WHERE game_id = ? AND root = ? AND hash = ? AND seq <= ?))`,
		gameID, root, hash, upTo, gameID, root, hash, upTo); err != nil {
		return fmt.Errorf("the states %s has held: %w", gameID, err)
	}
	if !later {
		s.ClearGameNotes(gameID, notePutBack+root)
		return nil
	}
	return s.notePutBack(gameID, root, upTo, hash)
}

// WithheldPutBack reports whether a peer can have a later save than the one put
// back here, and has not been synced with since.
func (s *Store) WithheldPutBack(gameID, peerID string) bool {
	var is bool
	_ = s.db.Get(&is, `SELECT EXISTS (SELECT 1 FROM peer_notes WHERE game_id = ? AND peer_id = ? AND substr(kind, 1, ?) = ?)`,
		gameID, peerID, len(notePutBack), notePutBack)
	return is
}

// HeldAfterPutBack returns what a location was put back at, and whether one of
// the given states is one this device held after that, before it was emptied.
func (s *Store) HeldAfterPutBack(gameID, peerID, root string, states ...string) (at string, after bool) {
	seq, at, _ := strings.Cut(s.PeerNote(gameID, peerID, notePutBack+root), " ")
	upTo, err := strconv.ParseInt(seq, 10, 64)
	if err != nil || at == "" {
		return "", false
	}
	for _, hash := range states {
		var is bool
		_ = s.db.Get(&is, `SELECT ? NOT IN ('', ?) AND
			(SELECT MAX(seq) FROM held_states WHERE game_id = ? AND root = ? AND hash = ? AND seq <= ?) >
			(SELECT COALESCE(MAX(seq), 0) FROM held_states WHERE game_id = ? AND root = ? AND hash = ? AND seq <= ?) IS TRUE`,
			hash, at, gameID, root, hash, upTo, gameID, root, at, upTo)
		if is {
			return at, true
		}
	}
	return at, false
}

// AgreeOnPutBack makes the save that was put back what this device and a peer
// start from. The note stays: nothing has been taken from the peer yet.
func (s *Store) AgreeOnPutBack(gameID, peerID, root, hash string) error {
	if err := s.setAgreed(gameID, peerID, root, hash); err != nil {
		return err
	}
	s.noteAgreed(gameID, peerID, root, hash)
	return nil
}

// PutBackIsOver drops the notes about a location once this device has gone on
// from what was put back, to a save it took from one of the others.
func (s *Store) PutBackIsOver(gameID, root, now string) {
	var values []string
	if err := s.db.Select(&values, `SELECT DISTINCT value FROM peer_notes WHERE game_id = ? AND kind = ?`, gameID, notePutBack+root); err != nil {
		return
	}
	for _, v := range values {
		if _, at, _ := strings.Cut(v, " "); at != "" && at != now {
			s.ClearGameNotes(gameID, notePutBack+root)
			return
		}
	}
}
