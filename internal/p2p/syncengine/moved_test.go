package syncengine

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/delta"
)

// aPull is a device in sync with a peer whose save has changed since: two
// files changed, one deleted, one new in a new folder.
func aPull(t *testing.T) (*engineEnv, map[string]string) {
	t.Helper()
	env := setupEngine(t)
	for _, dir := range []string{env.localDir, env.remoteDir} {
		for _, f := range []string{"a.sav", "b.sav", "gone.sav"} {
			write(t, dir, f, "old "+f)
		}
	}
	if res, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil || res.Status != "in_sync" {
		t.Fatalf("setup: %+v, %v", res, err)
	}
	before := filesIn(t, env.localDir)
	write(t, env.remoteDir, "a.sav", "new a")
	write(t, env.remoteDir, "b.sav", "new b")
	write(t, env.remoteDir, "deep/er/new.sav", "new")
	if err := os.Remove(filepath.Join(env.remoteDir, "gone.sav")); err != nil {
		t.Fatal(err)
	}
	return env, before
}

// filesIn is everything in a folder, folders too, but not what a pull left for
// its next attempt.
func filesIn(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			out[filepath.ToSlash(rel)+"/"] = ""
			return nil
		}
		if strings.HasSuffix(rel, delta.TmpSuffix) {
			return nil
		}
		body, err := os.ReadFile(p)
		out[filepath.ToSlash(rel)] = string(body)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// waitingIn is what a pull has fetched into a folder and not put in place.
func waitingIn(dir string) []string {
	found, _ := filepath.Glob(filepath.Join(dir, "*"+delta.TmpSuffix))
	return found
}

// A pull that breaks off leaves the save as it was, whichever of the files had
// arrived: not part one save, part the other.
func TestPull_BrokenOffLeavesTheSaveAsItWas(t *testing.T) {
	for calls := 1; calls <= 3; calls++ {
		env, before := aPull(t)
		env.engine.Transport = &instrumentedTransport{fakeTransport: env.transport, failFrom: calls}
		if res, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err == nil {
			t.Fatalf("the sync ended well: %+v", res)
		}
		if now := filesIn(t, env.localDir); !maps.Equal(now, before) {
			t.Errorf("broken off at file %d: the save is %v, it was %v", calls, now, before)
		}
		env.engine.Transport = env.transport
		if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
			t.Fatal(err)
		}
		if now, want := filesIn(t, env.localDir), filesIn(t, env.remoteDir); !maps.Equal(now, want) {
			t.Errorf("after the next sync the save is %v, want %v", now, want)
		}
		if left := waitingIn(env.localDir); len(left) > 0 {
			t.Errorf("left behind after the next sync: %v", left)
		}
	}
}

// The peer's save changes while it is fetched. That is no failure to try again
// in a while: it is compared again at once.
func TestPull_ThePeersSaveChangedMeanwhile(t *testing.T) {
	env, before := aPull(t)
	calls := 0
	env.transport.onFetchBlocks = func() {
		if calls++; calls == 1 {
			for _, f := range []string{"a.sav", "b.sav", "deep/er/new.sav"} {
				_ = os.Remove(filepath.Join(env.remoteDir, filepath.FromSlash(f)))
			}
			write(t, env.remoteDir, "c.sav", "newer still")
		}
	}
	res, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer)
	if err != nil || res.Status != "peer_busy" {
		t.Fatalf("got %+v, %v, want it to be compared again", res, err)
	}
	if now := filesIn(t, env.localDir); !maps.Equal(now, before) {
		t.Errorf("the save is %v, it was %v", now, before)
	}
}

// The game saves while the peer's save is fetched. What it wrote is in no
// snapshot, and is not replaced or deleted.
func TestPull_TheGameSavedMeanwhile(t *testing.T) {
	for _, file := range []string{"a.sav", "gone.sav"} {
		env, before := aPull(t)
		env.transport.onFetchBlocks = func() { write(t, env.localDir, file, "just played") }
		res, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer)
		if err != nil || res.Status != "peer_busy" {
			t.Fatalf("%s: got %+v, %v, want it to be compared again", file, res, err)
		}
		before[file] = "just played"
		if now := filesIn(t, env.localDir); !maps.Equal(now, before) {
			t.Errorf("%s: the save is %v, want %v", file, now, before)
		}
		env.transport.onFetchBlocks = nil
		if res, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil || res.Status != "conflict" {
			t.Errorf("%s: the next sync = %+v, %v, want it to ask", file, res, err)
		}
	}
}

// Without the room to hold all of the new save beside the old one, the files
// come one after the other, as they always did.
func TestPull_WithoutRoomForAllOfItAtOnce(t *testing.T) {
	env := setupEngine(t)
	files := []string{"a.sav", "b.sav", "c.sav"}
	big := strings.Repeat("x", 5<<20)
	for _, dir := range []string{env.localDir, env.remoteDir} {
		for _, f := range files {
			write(t, dir, f, big+"old")
		}
	}
	if res, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil || res.Status != "in_sync" {
		t.Fatalf("setup: %+v, %v", res, err)
	}
	for _, f := range files {
		write(t, env.remoteDir, f, "new"+big)
	}
	old := availableDiskBytes
	defer func() { availableDiskBytes = old }()
	availableDiskBytes = func(string) (uint64, bool) { return 5<<20 + 16<<20 + 1<<10, true } // one of them, and the margin
	most := 0
	env.transport.onFetchBlocks = func() {
		most = max(most, len(waitingIn(env.localDir)))
	}
	if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if now, want := filesIn(t, env.localDir), filesIn(t, env.remoteDir); !maps.Equal(now, want) {
		t.Error("the save is not the peer's")
	}
	if most != 1 {
		t.Errorf("%d new files were on the disk beside the old ones at once, want 1", most)
	}
}

// A file whose folder is not there yet waits in the one that is, and nothing
// clears it away for being old while it does.
func TestPull_WaitingFilesAreNotClearedAway(t *testing.T) {
	env := setupEngine(t)
	write(t, env.remoteDir, "deep/er/new.sav", "new")
	entry, err := delta.HashFile(filepath.Join(env.remoteDir, "deep", "er", "new.sav"))
	if err != nil {
		t.Fatal(err)
	}
	w, err := delta.NewPatchWriter(filepath.Join(env.localDir, "deep", "er", "new.sav"), entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.WriteBlock(0, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := w.Finish(); err != nil {
		t.Fatal(err)
	}
	waiting := waitingIn(env.localDir)
	if folders := filesIn(t, env.localDir); len(waiting) != 1 || len(folders) != 0 {
		t.Fatalf("waiting: %v, beside %v, want one file and no folder", waiting, folders)
	}
	longAgo := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(waiting[0], longAgo, longAgo); err != nil {
		t.Fatal(err)
	}
	m, err := delta.BuildManifest(env.localDir)
	if err != nil || len(m.Files) != 0 || len(m.Dirs) != 0 {
		t.Errorf("the save reads as %v, %v while it waits", slices.Concat(pathsOf(m), m.Dirs), err)
	}
	if err := w.Place(); err != nil {
		t.Fatal(err)
	}
	if now, want := filesIn(t, env.localDir), filesIn(t, env.remoteDir); !maps.Equal(now, want) {
		t.Errorf("the save is %v, want %v", now, want)
	}
}

// A folder the peer deleted goes here too, though a pull that broke off left a
// file in it.
func TestPull_WhatItLeftDoesNotKeepAFolder(t *testing.T) {
	env, _ := aPull(t)
	if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	write(t, env.localDir, "deep/er/new.sav"+delta.TmpSuffix, "left")
	if err := os.RemoveAll(filepath.Join(env.remoteDir, "deep")); err != nil {
		t.Fatal(err)
	}
	if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if now, want := filesIn(t, env.localDir), filesIn(t, env.remoteDir); !maps.Equal(now, want) {
		t.Errorf("the save is %v, want %v", now, want)
	}
}

// What a pull left for the next one goes when the next one has another save to
// fetch.
func TestPull_WhatItLeftGoesWithTheNext(t *testing.T) {
	env, _ := aPull(t)
	fetched := 0
	ctx, cancel := context.WithCancel(t.Context())
	env.transport.onFetchBlocks = func() {
		if fetched++; fetched == 3 {
			cancel()
		}
	}
	if _, err := env.engine.SyncWithPeer(ctx, "game1", env.peer); err == nil {
		t.Fatal("setup: the sync was meant to be broken off")
	}
	env.transport.onFetchBlocks = nil
	if left := waitingIn(env.localDir); len(left) == 0 {
		t.Fatal("setup: nothing was left")
	}
	for _, name := range []string{"a.sav", "b.sav", "deep"} {
		if err := os.RemoveAll(filepath.Join(env.remoteDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	write(t, env.remoteDir, "c.sav", "another")
	write(t, env.remoteDir, "d.sav", "another")
	if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if left := waitingIn(env.localDir); len(left) > 0 {
		t.Errorf("still there after the next sync: %v", left)
	}
}
