package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Snapshot is one versioned backup of a game's save folder/file at a point
// in time, on a specific branch.
type Snapshot struct {
	ID           string `db:"id" json:"id"`
	GameID       string `db:"game_id" json:"gameId"`
	BranchName   string `db:"branch_name" json:"branch"`
	Timestamp    string `db:"timestamp" json:"timestamp"`
	Comment      string `db:"comment" json:"comment"`
	IsSystemAuto bool   `db:"is_system_auto" json:"isSystemAuto"`
	ZipPath      string `db:"zip_path" json:"zipPath"`
	SizeBytes    int64  `db:"size_bytes" json:"sizeBytes"`
	// Pinned snapshots are never removed by anything automatic (see
	// migration 0029). Note is what someone wrote about the snapshot
	// afterwards; Comment stays the reason it was taken.
	Pinned bool   `db:"pinned" json:"pinned"`
	Note   string `db:"note" json:"note"`
	// When its archive was last read back whole, and what was wrong with it
	// if it was not (migration 0032; internal/snapshot/verify.go).
	CheckedMs int64  `db:"checked_ms" json:"checkedMs"`
	Problem   string `db:"problem" json:"problem"`
	// Safety marks a copy kept before the save was replaced — by a restore,
	// a sync, a conflict, a branch switch (migration 0045). It is automatic
	// too, but budgeted apart from the automatic history; see
	// SnapshotsBeyondRetentionByKind.
	Safety bool `db:"safety" json:"safety"`
	// MadeBy is the paired device that took it, when it is one a sync kept
	// here; empty for a snapshot of this device's own (migration 0053).
	MadeBy string `db:"made_by" json:"-"`
}

// CreateSnapshot inserts a new snapshot record.
func (s *Store) CreateSnapshot(snap Snapshot) error {
	_, err := s.db.NamedExec(`
		INSERT INTO snapshots (id, game_id, branch_name, timestamp, comment, is_system_auto, zip_path, size_bytes, safety, made_by)
		VALUES (:id, :game_id, :branch_name, :timestamp, :comment, :is_system_auto, :zip_path, :size_bytes, :safety, :made_by)`,
		snap)
	if err != nil {
		return fmt.Errorf("create snapshot %s: %w", snap.ID, err)
	}
	return nil
}

// GetSnapshot returns a single snapshot by ID.
func (s *Store) GetSnapshot(id string) (Snapshot, error) {
	var snap Snapshot
	err := s.db.Get(&snap, `SELECT * FROM snapshots WHERE id = ?`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, ErrNotFound
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("get snapshot %s: %w", id, err)
	}
	return snap, nil
}

// ListSnapshots returns every snapshot for a game+branch, newest first.
func (s *Store) ListSnapshots(gameID, branchName string) ([]Snapshot, error) {
	var snaps []Snapshot
	err := s.db.Select(&snaps,
		`SELECT * FROM snapshots WHERE game_id = ? AND branch_name = ? ORDER BY timestamp DESC`,
		gameID, branchName)
	if err != nil {
		return nil, fmt.Errorf("list snapshots for %s/%s: %w", gameID, branchName, err)
	}
	return snaps, nil
}

// SnapshotsAsRecorded returns the same, the one recorded here last first: by no
// device's clock.
func (s *Store) SnapshotsAsRecorded(gameID, branchName string) ([]Snapshot, error) {
	var snaps []Snapshot
	err := s.db.Select(&snaps,
		`SELECT * FROM snapshots WHERE game_id = ? AND branch_name = ? ORDER BY rowid DESC`,
		gameID, branchName)
	if err != nil {
		return nil, fmt.Errorf("list snapshots for %s/%s: %w", gameID, branchName, err)
	}
	return snaps, nil
}

// DeleteSnapshot removes a snapshot's metadata row. Callers must remove the
// underlying zip_path file themselves (see the same convention as
// DeleteGame).
func (s *Store) DeleteSnapshot(id string) error {
	res, err := s.db.Exec(`DELETE FROM snapshots WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete snapshot %s: %w", id, err)
	}
	return checkRowAffected(res)
}

// SetSnapshotPinned pins or unpins a snapshot.
func (s *Store) SetSnapshotPinned(id string, pinned bool) error {
	res, err := s.db.Exec(`UPDATE snapshots SET pinned = ? WHERE id = ?`, pinned, id)
	if err != nil {
		return fmt.Errorf("pin snapshot %s: %w", id, err)
	}
	return checkRowAffected(res)
}

// SetSnapshotNote replaces a snapshot's note; an empty note removes it.
func (s *Store) SetSnapshotNote(id, note string) error {
	res, err := s.db.Exec(`UPDATE snapshots SET note = ? WHERE id = ?`, note, id)
	if err != nil {
		return fmt.Errorf("note on snapshot %s: %w", id, err)
	}
	return checkRowAffected(res)
}

// SetSnapshotComment changes the reason a snapshot records. Used to name the
// automatic snapshot a play session ended on after the session, when it is
// already the save as it was left (see daemon/sessions.go).
func (s *Store) SetSnapshotComment(id, comment string) error {
	res, err := s.db.Exec(`UPDATE snapshots SET comment = ? WHERE id = ?`, comment, id)
	if err != nil {
		return fmt.Errorf("comment on snapshot %s: %w", id, err)
	}
	return checkRowAffected(res)
}

// BranchHasPinned reports whether any snapshot on a branch is pinned.
func (s *Store) BranchHasPinned(gameID, branchName string) (bool, error) {
	var n int
	err := s.db.Get(&n, `SELECT COUNT(*) FROM snapshots WHERE game_id = ? AND branch_name = ? AND pinned = 1`, gameID, branchName)
	if err != nil {
		return false, fmt.Errorf("pinned snapshots on %s/%s: %w", gameID, branchName, err)
	}
	return n > 0, nil
}

// SnapshotsBeyondRetentionByKind returns the snapshots to prune when
// automatic and manual snapshots are budgeted separately.
//
// A single shared budget lets a game that auto-saves every few minutes push
// out snapshots the user took on purpose — the automatic ones are newer, so
// "keep the newest N" always favours them, and the manual snapshot is gone
// precisely when it is wanted. Counting the two kinds independently means a
// burst of auto-saves can only ever evict other auto-saves.
//
// Safety copies — kept before a restore, a sync or a conflict replaced the
// save — are a third kind with a budget of their own (SafetySnapshotLimit).
// Counted as automatic, they let a device that syncs often, or a run of
// restores, push the real history out with copies of saves on their way out.
//
// Either limit at 0 or below keeps that kind entirely, matching the
// convention used by the per-game limit elsewhere; the safety budget follows
// the automatic one there.
//
// Pinned snapshots are outside both budgets: never returned, and not counted
// either, so pinning one keeps it without costing the unpinned ones a place.
func (s *Store) SnapshotsBeyondRetentionByKind(gameID, branchName string, maxAuto, maxManual int) ([]Snapshot, error) {
	all, err := s.ListSnapshots(gameID, branchName) // newest first
	if err != nil {
		return nil, err
	}
	var auto, manual, safety []Snapshot
	for _, snap := range all {
		if snap.Pinned {
			continue
		}
		if snap.Safety {
			safety = append(safety, snap)
		} else if snap.IsSystemAuto {
			auto = append(auto, snap)
		} else {
			manual = append(manual, snap)
		}
	}

	var beyond []Snapshot
	if maxAuto > 0 && len(auto) > maxAuto {
		beyond = append(beyond, auto[maxAuto:]...)
	}
	if maxManual > 0 && len(manual) > maxManual {
		beyond = append(beyond, manual[maxManual:]...)
	}
	if maxSafety := SafetySnapshotLimit(maxAuto); maxSafety > 0 && len(safety) > maxSafety {
		beyond = append(beyond, safety[maxSafety:]...)
	}
	return beyond, nil
}

// maxSafetySnapshots is how many safety copies a branch keeps at most. A few
// is what they are for: the newest is the way back from a restore or a sync
// that went wrong, and one from a dozen replacements ago is history the
// automatic snapshots already hold.
const maxSafetySnapshots = 5

// SafetySnapshotLimit is the per-branch budget for safety copies, given the
// game's automatic limit: a few, never more than the automatic limit itself
// (someone who keeps only two automatic snapshots to save disk did not ask
// for five of these), and unlimited when the automatic limit is.
func SafetySnapshotLimit(maxAuto int) int {
	if maxAuto <= 0 {
		return 0
	}
	return min(maxAuto, maxSafetySnapshots)
}
