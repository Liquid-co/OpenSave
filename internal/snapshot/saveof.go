package snapshot

import (
	"strings"

	"github.com/opensave/opensave/internal/store"
)

// leavingPrefix starts the comment of the copy kept of a branch that is
// switched away from (SwitchBranch).
const leavingPrefix = "Auto backup before switching to branch "

// SaveOf is the snapshot that holds what a branch's save last was, and false
// where there is none. usable passes over those that will not do; nil takes
// any.
//
// The newest by date can be another. A safety copy is the save before a sync
// or a restore replaced it, taken as it did, while the save that came is dated
// when the other device made it, so right after a sync the copy is the newer
// of the two: putting an emptied save back brought the replaced one back, and
// sent it to every device. And another device's clock can be ahead, which
// dates its saves later than those made here after them.
//
// So the copy kept as the branch was left is what it holds, for as long as it
// is the last one recorded there, whatever the dates say. Then the newest that
// is a save in its own right, and only then a safety copy.
func (m *Manager) SaveOf(gameID, branch string, usable func(store.Snapshot) bool) (store.Snapshot, bool, error) {
	if usable == nil {
		usable = func(store.Snapshot) bool { return true }
	}
	recorded, err := m.Store.SnapshotsAsRecorded(gameID, branch)
	if err != nil {
		return store.Snapshot{}, false, err
	}
	for _, s := range recorded {
		if !usable(s) {
			continue
		}
		if strings.HasPrefix(s.Comment, leavingPrefix) {
			return s, true, nil
		}
		break // recorded since
	}
	snaps, err := m.Store.ListSnapshots(gameID, branch) // newest first
	if err != nil {
		return store.Snapshot{}, false, err
	}
	for _, safety := range []bool{false, true} {
		for _, s := range snaps {
			if s.Safety == safety && usable(s) {
				return s, true, nil
			}
		}
	}
	return store.Snapshot{}, false, nil
}
