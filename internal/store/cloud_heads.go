package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
)

// CloudHead is where one game's save stands on this device, as the cloud
// mirror sees it. See migrations/0026_cloud_heads.sql.
type CloudHead struct {
	GameID    string   `db:"game_id"`
	Snapshot  string   `db:"snapshot"`
	Since     string   `db:"since"`
	File      string   `db:"file"`
	Chain     []string `db:"-"`
	ChainJSON string   `db:"chain"`
	Published string   `db:"published"`
	Dismissed string   `db:"dismissed"`
	// PutBack is true while the save is one somebody put back from the
	// history, rather than one played to or taken from another device. See
	// migrations/0050_cloud_head_put_back.sql.
	PutBack bool `db:"put_back"`
}

// CarriesOnFrom reports whether the save this record describes carries on
// from the given snapshot, or is it.
func (h CloudHead) CarriesOnFrom(snapID string) bool {
	if snapID == "" {
		return false
	}
	for _, id := range h.Chain {
		if id == snapID {
			return true
		}
	}
	return h.Snapshot == snapID
}

// GetCloudHead returns the game's record, and false when it has none yet.
func (s *Store) GetCloudHead(gameID string) (CloudHead, bool, error) {
	var h CloudHead
	err := s.db.Get(&h, `SELECT * FROM cloud_heads WHERE game_id = ?`, gameID)
	if errors.Is(err, sql.ErrNoRows) {
		return CloudHead{GameID: gameID}, false, nil
	}
	if err != nil {
		return CloudHead{}, false, fmt.Errorf("get cloud head %s: %w", gameID, err)
	}
	if h.ChainJSON != "" {
		if err := json.Unmarshal([]byte(h.ChainJSON), &h.Chain); err != nil {
			return CloudHead{}, false, fmt.Errorf("cloud head %s: chain: %w", gameID, err)
		}
	}
	return h, true, nil
}

// SetCloudHead writes the game's record.
//
// Refused, silently, for a game that is not tracked. These writes come from
// snapshots and uploads finishing in the background, and one landing just
// after an untrack would otherwise bring back a record from the game's
// previous life — the shape of the bug that once cost a paired device a file.
func (s *Store) SetCloudHead(h CloudHead) error {
	chain := h.Chain
	if chain == nil {
		chain = []string{}
	}
	b, err := json.Marshal(chain)
	if err != nil {
		return err
	}
	h.ChainJSON = string(b)
	_, err = s.db.NamedExec(`
		INSERT INTO cloud_heads (game_id, snapshot, since, file, chain, published, dismissed, put_back)
		SELECT :game_id, :snapshot, :since, :file, :chain, :published, :dismissed, :put_back
		WHERE EXISTS (SELECT 1 FROM games WHERE id = :game_id)
		ON CONFLICT(game_id) DO UPDATE SET
			snapshot  = excluded.snapshot,
			since     = excluded.since,
			file      = excluded.file,
			chain     = excluded.chain,
			published = excluded.published,
			dismissed = excluded.dismissed,
			put_back  = excluded.put_back`, h)
	if err != nil {
		return fmt.Errorf("set cloud head %s: %w", h.GameID, err)
	}
	return nil
}

// restartCloudHeadTx forgets which save a game is at, because one of the
// folders the save is in is not the one it was.
//
// The record says the save here carries on from others, and a paired device
// found at one of those is taken to be behind. A folder only now given to the
// game holds nothing of them: the files it lacks are missing because they were
// never there, and read against the record they were deleted here — which a
// sync passed on, deleting them on the other device. With no record the two
// are judged as they were before there were any, and asked where both differ.
// The next snapshot starts it again.
//
// In the transaction that changes the folder, so a sync never sees the new one
// with the old record.
func restartCloudHeadTx(tx *sqlx.Tx, gameID string) error {
	_, err := tx.Exec(`
		UPDATE cloud_heads SET snapshot = '', file = '', chain = '[]', put_back = 0, since = ?
		WHERE game_id = ? AND snapshot != ''`,
		time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), gameID)
	if err != nil {
		return fmt.Errorf("forget which save %s is at: %w", gameID, err)
	}
	return nil
}

