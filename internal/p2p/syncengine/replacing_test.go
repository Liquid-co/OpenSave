package syncengine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// A sync puts the files it fetched in place one after the other. Closed in
// between, OpenSave left a save that was part this device's and part the
// other's, and took that for a change made here: both devices asked which save
// to keep, one of them nobody's.

func hashOf(t *testing.T, dir string) string {
	t.Helper()
	delta.InvalidateRoot(dir)
	m, err := delta.BuildManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m.ManifestHash()
}

// agreedThenChanged has the two devices agree on a save, and the peer change
// all of it, add to it and delete from it.
func agreedThenChanged(t *testing.T, env *engineEnv) {
	t.Helper()
	for i := range 6 {
		write(t, env.localDir, fmt.Sprintf("world/%d.sav", i), fmt.Sprintf("first %d", i))
		write(t, env.remoteDir, fmt.Sprintf("world/%d.sav", i), fmt.Sprintf("first %d", i))
	}
	write(t, env.localDir, "gone.sav", "gone soon")
	write(t, env.remoteDir, "gone.sav", "gone soon")
	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		write(t, env.remoteDir, fmt.Sprintf("world/%d.sav", i), fmt.Sprintf("second %d", i))
	}
	write(t, env.remoteDir, "added/new.sav", "new")
	if err := os.Remove(filepath.Join(env.remoteDir, "gone.sav")); err != nil {
		t.Fatal(err)
	}
	delta.InvalidateRoot(env.remoteDir)
}

func TestReplacing_ClosedHalfWayIsUndoneAndSyncedAgain(t *testing.T) {
	for cut := 1; cut <= 6; cut++ {
		env := setupEngine(t)
		agreedThenChanged(t, env)
		was := hashOf(t, env.localDir)

		// The save and the record as they were once so many files were in place.
		half := t.TempDir()
		var records []store.UnfinishedChange
		log, n := env.engine.Log, 0
		env.engine.Log = func(level, msg string) {
			if strings.HasPrefix(msg, "file updated: ") {
				if n++; n == cut {
					if err := os.CopyFS(filepath.Join(half, "save"), os.DirFS(env.localDir)); err != nil {
						t.Error(err)
					}
					records, _ = env.store.UnfinishedChanges()
				}
			}
			log(level, msg)
		}
		if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
			t.Fatal(err)
		}
		if left, _ := env.store.UnfinishedChanges(); len(left) > 0 {
			t.Fatalf("finished, and still recorded: %+v", left)
		}
		if len(records) != 1 {
			t.Fatalf("records half-way: %+v, want one", records)
		}

		// Started again.
		again := setupEngine(t)
		agreedThenChanged(t, again)
		_ = os.RemoveAll(again.localDir)
		if err := os.CopyFS(again.localDir, os.DirFS(filepath.Join(half, "save"))); err != nil {
			t.Fatal(err)
		}
		for i := range 6 { // no temporary files of the first run
			_ = os.Remove(filepath.Join(again.localDir, "world", fmt.Sprintf("%d.sav%s", i, delta.TmpSuffix)))
		}
		snap, err := env.store.GetSnapshot(records[0].SafetyID)
		if err != nil {
			t.Fatal(err)
		}
		if err := again.store.CreateSnapshot(snap); err != nil {
			t.Fatal(err)
		}
		if err := again.store.BeginChange(records[0]); err != nil {
			t.Fatal(err)
		}
		if undone := again.engine.Snapshots.UndoUnfinished(); len(undone) != 1 {
			t.Fatalf("closed with %d in place: undone = %+v", cut, undone)
		}
		if got := hashOf(t, again.localDir); got != was {
			t.Fatalf("closed with %d in place: the save is not the one from before", cut)
		}
		res, err := again.engine.SyncWithPeer(context.Background(), "game1", again.peer)
		if err != nil || res.Status == "conflict" {
			t.Fatalf("the sync after it: %+v, %v", res, err)
		}
		if hashOf(t, again.localDir) != hashOf(t, again.remoteDir) {
			t.Fatal("the two differ after the sync")
		}
	}
}

// The same when a file cannot be replaced half-way, with OpenSave running on.
func TestReplacing_AFailureHalfWayIsUndone(t *testing.T) {
	env := setupEngine(t)
	agreedThenChanged(t, env)
	was := hashOf(t, env.localDir)

	// Where the third file goes there is a folder with something in it.
	log, n := env.engine.Log, 0
	var blocked string
	env.engine.Log = func(level, msg string) {
		log(level, msg)
		if rel, ok := strings.CutPrefix(msg, "file updated: "); ok {
			if n++; n == 2 {
				for i := range 6 {
					other := fmt.Sprintf("world/%d.sav", i)
					if b, _ := os.ReadFile(filepath.Join(env.localDir, other)); strings.HasPrefix(string(b), "first") && other != rel {
						blocked = filepath.Join(env.localDir, other+delta.TmpSuffix)
						_ = os.Remove(blocked)
						break
					}
				}
			}
		}
	}
	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err == nil || blocked == "" {
		t.Fatalf("setup: the sync was meant to fail half-way (%v, %q)", err, blocked)
	}
	if got := hashOf(t, env.localDir); got != was {
		t.Fatal("the save is part one version and part the other")
	}
	if left, _ := env.store.UnfinishedChanges(); len(left) > 0 {
		t.Errorf("still recorded: %+v", left)
	}
	env.engine.Log = log
	res, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer)
	if err != nil || res.Status == "conflict" {
		t.Fatalf("the next sync: %+v, %v", res, err)
	}
	if hashOf(t, env.localDir) != hashOf(t, env.remoteDir) {
		t.Fatal("the two differ after the next sync")
	}
}
