package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// Which device made the snapshots a save carries on from (CloudHead.Makers).
// See migrations/0056_snapshot_makers.sql.

// MakerTag is how a device goes by in CloudHead.Makers: told apart from the
// others, without telling a device it is not paired with what its id is.
func MakerTag(nodeID string) string {
	sum := sha256.Sum256([]byte("opensave snapshot maker " + nodeID))
	return hex.EncodeToString(sum[:6])
}

// OthersSnapshot reports whether two records mean different snapshots by an
// id: both say which device made it, and it is not the same one.
func OthersSnapshot(snapID string, ours, theirs map[string]string) bool {
	a, b := ours[snapID], theirs[snapID]
	return a != "" && b != "" && a != b
}

// readMakers fills in h.Makers.
func (s *Store) readMakers(h *CloudHead) error {
	var text []string
	if err := s.db.Select(&text, `SELECT makers FROM cloud_head_makers WHERE game_id = ?`, h.GameID); err != nil {
		return fmt.Errorf("who made the saves of %s: %w", h.GameID, err)
	}
	if len(text) == 0 {
		return nil
	}
	if err := json.Unmarshal([]byte(text[0]), &h.Makers); err != nil {
		return fmt.Errorf("who made the saves of %s: %w", h.GameID, err)
	}
	return nil
}

// writeMakers records h.Makers, of the snapshots in the chain only.
func (s *Store) writeMakers(h CloudHead) error {
	makers := map[string]string{}
	for _, id := range append([]string{h.Snapshot}, h.Chain...) {
		if m := h.Makers[id]; m != "" {
			makers[id] = m
		}
	}
	b, err := json.Marshal(makers)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`INSERT INTO cloud_head_makers (game_id, makers) VALUES (?, ?)
		ON CONFLICT(game_id) DO UPDATE SET makers = excluded.makers`, h.GameID, string(b)); err != nil {
		return fmt.Errorf("who made the saves of %s: %w", h.GameID, err)
	}
	return nil
}
