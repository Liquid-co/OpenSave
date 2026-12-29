package snapshot

import (
	"errors"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opensave/opensave/internal/store"
)

var errDiskFull = errors.New("no space left on device")

// smallDisk is an archive file on a disk with room for so many more bytes.
type smallDisk struct {
	io.WriteCloser
	room int
}

func (d *smallDisk) Write(p []byte) (int, error) {
	if len(p) > d.room {
		n, _ := d.WriteCloser.Write(p[:d.room])
		d.room = 0
		return n, errDiskFull
	}
	d.room -= len(p)
	return d.WriteCloser.Write(p)
}

// fillDisk leaves room for so many bytes of each archive written from here on.
func fillDisk(t *testing.T, room int) {
	t.Helper()
	was := createArchive
	t.Cleanup(func() { createArchive = was })
	createArchive = func(path string) (io.WriteCloser, error) {
		f, err := was(path)
		return &smallDisk{f, room}, err
	}
}

// An archive that did not fit on the disk was recorded as a snapshot, and
// nothing could open it. Neither the files after the first that did not fit
// (they read as files that could not be read) nor finishing the archive (its
// error was dropped) said a word.
func TestASnapshotThatDoesNotFitIsNotMade(t *testing.T) {
	for _, extra := range []bool{false, true} {
		for _, c := range []struct{ size, room int }{
			{10_000, 0}, {10_000, 5000}, {10_000, 30_000}, // nothing, part of the first file, some files
			{100, 0}, // a save so small that all of it is written at the end
		} {
			room := c.room
			env := setup(t)
			for _, name := range []string{"a.sav", "b.sav", "c.sav", "d.sav"} {
				noise := make([]byte, c.size)
				rand.New(rand.NewSource(1)).Read(noise)
				writeSave(t, env.saveDir, name, string(noise))
			}
			if extra {
				config := t.TempDir()
				writeSave(t, config, "game.ini", "easy")
				if err := env.store.AddGameRoot("game1", "config", config); err != nil {
					t.Fatal(err)
				}
			}
			fillDisk(t, room)

			if _, err := env.mgr.Create("game1", "by hand", false); !errors.Is(err, errDiskFull) {
				t.Errorf("%d-byte files, room for %d bytes, extra folder %v: Create says %v, want the disk's own error", c.size, room, extra, err)
			}
			if n := snapshotCount(t, env); n != 0 {
				t.Errorf("%d-byte files, room for %d bytes, extra folder %v: %d snapshot(s) recorded", c.size, room, extra, n)
			}
			left, _ := filepath.Glob(filepath.Join(env.backups, "game1", "main", "*"))
			if len(left) > 0 {
				t.Errorf("left behind: %v", left)
			}
		}
	}
}

// Restoring says the save is kept first. When it cannot be, it is not replaced.
func TestRestoreLeavesASaveItCouldNotKeep(t *testing.T) {
	env := setup(t)
	writeSave(t, env.saveDir, "a.sav", "chapter one")
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	writeSave(t, env.saveDir, "a.sav", "chapter nine")
	fillDisk(t, 0)

	if _, err := env.mgr.Restore("game1", snap.ID); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("Restore says %v, want that nothing was changed", err)
	}
	if raw, _ := os.ReadFile(filepath.Join(env.saveDir, "a.sav")); string(raw) != "chapter nine" {
		t.Errorf("the save holds %q", raw)
	}
}

// A save none of whose files can be read is what a restore is for: there is
// nothing of it to keep.
func TestRestoreReplacesASaveThatCannotBeRead(t *testing.T) {
	env := setup(t)
	writeSave(t, env.saveDir, "a.sav", "chapter one")
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	writeSave(t, env.saveDir, "a.sav", "bad sectors")
	was := openForArchive
	defer func() { openForArchive = was }()
	openForArchive = func(string) (*os.File, error) { return nil, errors.New("data error (cyclic redundancy check)") }

	if _, err := env.mgr.Restore("game1", snap.ID); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(env.saveDir, "a.sav")); string(raw) != "chapter one" {
		t.Errorf("the save holds %q", raw)
	}
}

// The save folder can be empty while another of the game's folders is not, and
// a restore replaces that one too.
func TestRestoreKeepsTheOtherFoldersFirst(t *testing.T) {
	env := setup(t)
	config := t.TempDir()
	if err := env.store.AddGameRoot("game1", "config", config); err != nil {
		t.Fatal(err)
	}
	writeSave(t, env.saveDir, "a.sav", "chapter one")
	writeSave(t, config, "game.ini", "easy")
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(env.saveDir, "a.sav")); err != nil {
		t.Fatal(err)
	}
	writeSave(t, config, "game.ini", "hard")

	if _, err := env.mgr.Restore("game1", snap.ID); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(config, "game.ini")); string(raw) != "easy" {
		t.Errorf("game.ini holds %q", raw)
	}
	snaps, _ := env.store.ListSnapshots("game1", "main")
	kept := store.Snapshot{}
	for _, s := range snaps {
		if s.Safety {
			kept = s
		}
	}
	if kept.ID == "" {
		t.Fatal("the save as it was is not in the history")
	}
	files, err := env.store.SnapshotFiles(kept.ID)
	if err != nil || len(files) != 1 || files[0].Path != "game.ini" {
		t.Errorf("the copy holds %v (%v), want game.ini", files, err)
	}
}
