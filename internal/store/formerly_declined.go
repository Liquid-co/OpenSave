package store

import (
	"slices"
	"strings"
)

// Saves "Keep mine" declined of a peer that holds another by now. A third
// device can have taken the same copy in between, and offers it still
// (syncengine/undecided.go).

// formerlyDeclined is the kind of note that lists them for one save location,
// "" being the main one: a DeclinedNote to a line, the latest first.
func formerlyDeclined(root string) string { return "formerly_declined:" + root }

// formerlyMax is how many are kept of each peer.
const formerlyMax = 20

// PeerMovedOn puts what is declined of a peer among what was before.
func (s *Store) PeerMovedOn(gameID, peerID, root string) {
	note := s.PeerNote(gameID, peerID, DeclinedNote(root))
	if note == "" {
		return
	}
	list := []string{note}
	for _, v := range strings.Split(s.PeerNote(gameID, peerID, formerlyDeclined(root)), "\n") {
		if v != "" && v != note && len(list) < formerlyMax {
			list = append(list, v)
		}
	}
	if s.SetPeerNote(gameID, peerID, formerlyDeclined(root), strings.Join(list, "\n")) == nil {
		s.ClearPeerNote(gameID, peerID, DeclinedNote(root))
	}
}

type formerNote struct {
	PeerID string `db:"peer_id"`
	Value  string `db:"value"`
}

func (s *Store) formerlyDeclinedOf(gameID, root string) []formerNote {
	var rows []formerNote
	_ = s.db.Select(&rows, `SELECT peer_id, value FROM peer_notes WHERE game_id = ? AND kind = ?`, gameID, formerlyDeclined(root))
	return rows
}

// NoLongerDeclined takes a save, by either note, off what was declined before:
// this device holds it itself now.
func (s *Store) NoLongerDeclined(gameID, root, value, orValue string) {
	for _, r := range s.formerlyDeclinedOf(gameID, root) {
		had := strings.Split(r.Value, "\n")
		left := slices.DeleteFunc(slices.Clone(had), func(v string) bool { return v == value || v == orValue })
		switch {
		case len(left) == 0:
			s.ClearPeerNote(gameID, r.PeerID, formerlyDeclined(root))
		case len(left) < len(had):
			_ = s.SetPeerNote(gameID, r.PeerID, formerlyDeclined(root), strings.Join(left, "\n"))
		}
	}
}
