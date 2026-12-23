package daemon

import (
	"errors"
	"io/fs"
	"path/filepath"
	"sync"
	"time"

	"github.com/opensave/opensave/internal/ignore"
	"github.com/opensave/opensave/internal/store"
)

// Which snapshot a game's save is at, after somebody put one back. The newest
// snapshot is the save everywhere else; after a restore it is not, and the
// history has to say which one is.

// inUseChecked is what was last found of a game that is not watched: whether
// its save has changed since the restore.
type inUseChecked struct {
	since   string
	at      time.Time
	changed bool
}

type inUseState struct {
	mu      sync.Mutex
	checked map[string]inUseChecked
}

// inUseFresh is how long a save found unchanged is taken to be so still. One
// found changed stays changed until the next restore.
const inUseFresh = 10 * time.Second

// SnapshotInUse is the snapshot that was put back as a game's save, for as
// long as the save is that one; "" when none was, or the save has moved on.
//
// It is the record kept for the other devices (store.CloudHead.PutBack), which
// a new snapshot, a sync and a branch switch each move or clear. A game that
// does not sync by itself has no watch to snapshot what is played, and would
// say so forever; its files are looked at instead.
func (d *Daemon) SnapshotInUse(game store.Game) string {
	rec, ok, err := d.Store.GetCloudHead(game.ID)
	if err != nil || !ok || !rec.PutBack {
		return ""
	}
	if !game.AutoSync && d.changedSinceRestore(game, rec.Since) {
		return ""
	}
	return rec.Snapshot
}

func (d *Daemon) changedSinceRestore(game store.Game, since string) bool {
	d.inUse.mu.Lock()
	defer d.inUse.mu.Unlock()
	was, known := d.inUse.checked[game.ID]
	if known && was.since == since && (was.changed || time.Since(was.at) < inUseFresh) {
		return was.changed
	}
	now := inUseChecked{since: since, at: time.Now(), changed: d.writtenAfter(game, since)}
	if d.inUse.checked == nil {
		d.inUse.checked = map[string]inUseChecked{}
	}
	d.inUse.checked[game.ID] = now
	return now.changed
}

// writtenAfter reports whether any file of a game's save was written after the
// given moment. The restore's own files are not: they were in place before it
// was recorded. Files left out of syncing do not count, as they are not what
// was put back.
func (d *Daemon) writtenAfter(game store.Game, stamp string) bool {
	ms := stampMillis(stamp)
	if ms == 0 {
		return false
	}
	after := time.UnixMilli(ms).Add(time.Second)
	rules := ignore.Parse(d.IgnoreText(game))
	folders := []string{game.SavePath}
	if roots, err := d.Store.GameRootPaths(game.ID); err == nil {
		for _, p := range roots {
			folders = append(folders, p)
		}
	}
	found := errors.New("found")
	for _, folder := range folders {
		err := filepath.WalkDir(folder, func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return nil
			}
			info, err := e.Info()
			if err != nil || !info.ModTime().After(after) {
				return nil
			}
			if rel, err := filepath.Rel(folder, path); err == nil && rel != "." && rules.Match(filepath.ToSlash(rel)) {
				return nil
			}
			return found
		})
		if errors.Is(err, found) {
			return true
		}
	}
	return false
}
