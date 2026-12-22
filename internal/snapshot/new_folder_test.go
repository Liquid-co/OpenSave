package snapshot

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/store"
)

// What the folder before this one held, and this one does not, was not deleted
// here. Recorded as deleted, it was deleted on the other devices.
func TestASnapshotOfAnotherFolderRecordsNoDeletions(t *testing.T) {
	env := setup(t)
	env.mgr.now = time.Now // the fixture's runs ahead, and folders are dated by the real one
	take := func() {
		t.Helper()
		if _, err := env.mgr.Create("game1", "", true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond) // snapshots are told apart by when they were taken
	}
	gone := func() (paths []string) {
		t.Helper()
		files, err := env.store.DeletedFiles("game1", "")
		if err != nil {
			t.Fatal(err)
		}
		for p := range files {
			paths = append(paths, p)
		}
		return paths
	}
	writeSave(t, env.saveDir, "slot1.sav", "v1")
	writeSave(t, env.saveDir, "slot2.sav", "second")
	take()

	game, err := env.store.GetGame("game1")
	if err != nil {
		t.Fatal(err)
	}
	game.SavePath = t.TempDir()
	writeSave(t, game.SavePath, "slot1.sav", "another save")
	writeSave(t, game.SavePath, "slot3.sav", "third")
	if err := env.store.UpdateGame(game); err != nil {
		t.Fatal(err)
	}
	take()
	if got := gone(); len(got) != 0 {
		t.Errorf("recorded as deleted: %v, though they were never in this folder", got)
	}

	// A file the new folder did hold is one like any other.
	if err := os.Remove(filepath.Join(game.SavePath, "slot3.sav")); err != nil {
		t.Fatal(err)
	}
	take()
	if got := gone(); len(got) != 1 || got[0] != "slot3.sav" {
		t.Errorf("recorded as deleted: %v, want slot3.sav", got)
	}
}

// The same while a snapshot is being written: it is of the folder before,
// though it is finished after the change.
func TestASnapshotCaughtByAFolderChangeIsOfTheOldFolder(t *testing.T) {
	env := setup(t)
	env.mgr.now = time.Now
	writeSave(t, env.saveDir, "slot1.sav", "v1")
	writeSave(t, env.saveDir, "slot2.sav", "second")
	fresh := t.TempDir()
	writeSave(t, fresh, "slot1.sav", "v1")

	open := openForArchive
	changed := false
	openForArchive = func(p string) (*os.File, error) {
		if !changed {
			changed = true
			game, err := env.store.GetGame("game1")
			if err != nil {
				t.Error(err)
			}
			game.SavePath = fresh
			if err := env.store.UpdateGame(game); err != nil {
				t.Error(err)
			}
			time.Sleep(20 * time.Millisecond)
		}
		return open(p)
	}
	t.Cleanup(func() { openForArchive = open })
	var isTheSave []bool
	env.mgr.OnCreated = func(_ store.Snapshot, current bool) { isTheSave = append(isTheSave, current) }
	for range 2 {
		if _, err := env.mgr.Create("game1", "", true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !changed {
		t.Fatal("setup: the folder was never changed")
	}
	// Nor is it the save the game has now.
	if !slices.Equal(isTheSave, []bool{false, true}) {
		t.Errorf("said to be the game's save: %v, want only the second", isTheSave)
	}
	if files, err := env.store.DeletedFiles("game1", ""); err != nil || len(files) != 0 {
		t.Errorf("recorded as deleted: %v (%v), though they were never in this folder", files, err)
	}
}

// Nor do snapshots dated ahead, by a clock that was wrong when they were
// taken, count as being of the new folder.
func TestSnapshotsDatedAheadAreOfTheOldFolder(t *testing.T) {
	env := setup(t)
	env.mgr.now = func() time.Time { return time.Now().Add(5 * time.Hour) }
	writeSave(t, env.saveDir, "slot1.sav", "v1")
	writeSave(t, env.saveDir, "slot2.sav", "second")
	if _, err := env.mgr.Create("game1", "", true); err != nil {
		t.Fatal(err)
	}
	game, err := env.store.GetGame("game1")
	if err != nil {
		t.Fatal(err)
	}
	game.SavePath = t.TempDir()
	writeSave(t, game.SavePath, "slot1.sav", "v1")
	if err := env.store.UpdateGame(game); err != nil {
		t.Fatal(err)
	}
	if _, err := env.mgr.Create("game1", "", true); err != nil {
		t.Fatal(err)
	}
	if files, err := env.store.DeletedFiles("game1", ""); err != nil || len(files) != 0 {
		t.Errorf("recorded as deleted: %v (%v), though they were never in this folder", files, err)
	}
}
