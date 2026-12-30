package store

import (
	"fmt"
	"strings"
)

// Peer notes: a choice made on this device that a peer has not acted on yet
// (migrations/0041_peer_notes.sql, syncengine/choices.go).

const (
	// NoteDeclined is the peer's save "Keep mine" declined, by manifest hash.
	// Of an extra save location it is DeclinedNote.
	NoteDeclined = "declined"
	// NoteLeftBranch is the branch this device was switched away from by hand.
	NoteLeftBranch = "left_branch"
)

// DeclinedNote is NoteDeclined for one save location, "" being the main one.
func DeclinedNote(root string) string {
	if root == "" {
		return NoteDeclined
	}
	return NoteDeclined + ":" + root
}

// DeclinedAs returns the note of a save location's copy that was declined of
// any device, where it is value or orValue, or "". Of one that has moved on
// since too (formerly_declined.go).
func (s *Store) DeclinedAs(gameID, root, value, orValue string) string {
	var v string
	if err := s.db.Get(&v, `SELECT value FROM peer_notes WHERE game_id = ? AND kind = ? AND value IN (?, ?) LIMIT 1`,
		gameID, DeclinedNote(root), value, orValue); err == nil {
		return v
	}
	for _, r := range s.formerlyDeclinedOf(gameID, root) {
		for _, v := range strings.Split(r.Value, "\n") {
			if v == value || v == orValue {
				return v
			}
		}
	}
	return ""
}

// ClearDeclined removes what was declined of a game: in every save location,
// and from every peer.
func (s *Store) ClearDeclined(gameID string) {
	prefix := DeclinedNote("") + ":"
	_, _ = s.db.Exec(`DELETE FROM peer_notes WHERE game_id = ? AND (kind = ? OR substr(kind, 1, ?) = ? OR substr(kind, 1, ?) = ?)`,
		gameID, NoteDeclined, len(prefix), prefix, len(formerlyDeclined("")), formerlyDeclined(""))
}

// DeclinedSave is a peer's copy of one save location that was declined here.
type DeclinedSave struct {
	GameID   string `db:"game_id"`
	PeerID   string `db:"peer_id"`
	PeerName string `db:"peer_name"`
	Kind     string `db:"kind"`
	// Root is the location's name, "" for the main save folder.
	Root string `db:"-"`
}

// ListDeclined lists every copy declined here that its device still holds, as
// far as this one knows, of games that are tracked.
func (s *Store) ListDeclined() ([]DeclinedSave, error) {
	prefix := NoteDeclined + ":"
	out := []DeclinedSave{}
	if err := s.db.Select(&out, `SELECT n.game_id, n.peer_id, p.name AS peer_name, n.kind FROM peer_notes n
		JOIN peers p ON p.id = n.peer_id JOIN games g ON g.id = n.game_id
		WHERE n.kind = ? OR substr(n.kind, 1, ?) = ? ORDER BY g.name, n.kind, p.name`,
		NoteDeclined, len(prefix), prefix); err != nil {
		return nil, fmt.Errorf("list declined saves: %w", err)
	}
	for i := range out {
		out[i].Root = strings.TrimPrefix(strings.TrimPrefix(out[i].Kind, NoteDeclined), ":")
	}
	return out, nil
}

// PeerNote returns a note, or "" when there is none.
func (s *Store) PeerNote(gameID, peerID, kind string) string {
	var v string
	if err := s.db.Get(&v, `SELECT value FROM peer_notes WHERE game_id = ? AND peer_id = ? AND kind = ?`,
		gameID, peerID, kind); err != nil {
		return ""
	}
	return v
}

// SetPeerNote records a note, replacing one of the same kind.
func (s *Store) SetPeerNote(gameID, peerID, kind, value string) error {
	if _, err := s.db.Exec(`INSERT INTO peer_notes (game_id, peer_id, kind, value) VALUES (?, ?, ?, ?)
		ON CONFLICT (game_id, peer_id, kind) DO UPDATE SET value = excluded.value`,
		gameID, peerID, kind, value); err != nil {
		return fmt.Errorf("record %s note for %s/%s: %w", kind, gameID, peerID, err)
	}
	return nil
}

// ClearPeerNote removes one note.
func (s *Store) ClearPeerNote(gameID, peerID, kind string) {
	_, _ = s.db.Exec(`DELETE FROM peer_notes WHERE game_id = ? AND peer_id = ? AND kind = ?`, gameID, peerID, kind)
}

// ClearGameNotes removes every note of a kind for a game, whichever peer it
// is about.
func (s *Store) ClearGameNotes(gameID, kind string) {
	_, _ = s.db.Exec(`DELETE FROM peer_notes WHERE game_id = ? AND kind = ?`, gameID, kind)
}
