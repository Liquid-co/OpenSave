package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/store"
)

func (c *cloudDevice) inUse() string {
	c.t.Helper()
	game, err := c.d.Store.GetGame(cloudGame)
	if err != nil {
		c.t.Fatal(err)
	}
	return c.d.SnapshotInUse(game)
}

// lookAgain is as if the files had last been looked at long ago.
func (c *cloudDevice) lookAgain() {
	c.d.inUse.mu.Lock()
	defer c.d.inUse.mu.Unlock()
	for id, was := range c.d.inUse.checked {
		was.at = time.Now().Add(-2 * inUseFresh)
		c.d.inUse.checked[id] = was
	}
}

func (c *cloudDevice) restore(snap store.Snapshot) {
	c.t.Helper()
	time.Sleep(5 * time.Millisecond)
	if _, err := c.d.Snapshots.Restore(cloudGame, snap.ID); err != nil {
		c.t.Fatal(err)
	}
}

// The history says which snapshot was put back, until the save moves on.
func TestSnapshotInUse(t *testing.T) {
	c := newCloudDevice(t, "Desktop", t.TempDir())
	first := c.play("act 1")
	second := c.play("act 2")
	if got := c.inUse(); got != "" {
		t.Errorf("in use = %q before anything was put back, want none", got)
	}
	c.restore(first)
	if got := c.inUse(); got != first.ID {
		t.Errorf("in use = %q after restoring %s", got, first.ID)
	}
	c.restore(second)
	if got := c.inUse(); got != second.ID {
		t.Errorf("in use = %q after restoring %s", got, second.ID)
	}
	// What was just put back is still being written, or was written by a sync:
	// a game that is watched has its record to say when the save moves on.
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(c.save, "user1.dat"), later, later); err != nil {
		t.Fatal(err)
	}
	c.lookAgain()
	if got := c.inUse(); got != second.ID {
		t.Errorf("in use = %q with only a file's date changed, want %s", got, second.ID)
	}
	c.play("act 3")
	if got := c.inUse(); got != "" {
		t.Errorf("in use = %q after playing on, want none", got)
	}

	c.restore(first)
	if _, err := c.d.Snapshots.CreateBranch(cloudGame, "other", true); err != nil {
		t.Fatal(err)
	}
	if err := c.d.SwitchBranch(cloudGame, "other"); err != nil {
		t.Fatal(err)
	}
	if got := c.inUse(); got != "" {
		t.Errorf("in use = %q on another branch, want none", got)
	}
}

// A game that does not sync by itself is not watched, so nothing snapshots
// what is played after a restore: its files say so.
func TestSnapshotInUseOfAGameThatIsNotWatched(t *testing.T) {
	c := newCloudDevice(t, "Desktop", t.TempDir())
	if err := c.d.Store.SetAutoSync(cloudGame, false); err != nil {
		t.Fatal(err)
	}
	game, _ := c.d.Store.GetGame(cloudGame)
	game.SyncIgnore = "*.log"
	if err := c.d.Store.SetSyncIgnoreForTest(cloudGame, game.SyncIgnore, 0); err != nil {
		t.Fatal(err)
	}
	more := t.TempDir()
	if err := c.d.Store.AddGameRoot(cloudGame, "more", more); err != nil {
		t.Fatal(err)
	}
	first := c.play("act 1")
	c.play("act 2")
	c.restore(first)
	if got := c.inUse(); got != first.ID {
		t.Fatalf("in use = %q after restoring %s", got, first.ID)
	}

	later := time.Now().Add(time.Minute)
	touch := func(folder, name, content string) {
		t.Helper()
		p := filepath.Join(folder, name)
		if err := os.WriteFile(p, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, later, later); err != nil {
			t.Fatal(err)
		}
	}
	touch(c.save, "game.log", "started")
	c.lookAgain()
	if got := c.inUse(); got != first.ID {
		t.Errorf("in use = %q after a file that does not sync was written, want %s", got, first.ID)
	}
	touch(c.save, "user1.dat", "another act 2")
	c.lookAgain()
	if got := c.inUse(); got != "" {
		t.Errorf("in use = %q after playing on, want none", got)
	}
	// It has moved on for good, whatever becomes of the file that said so.
	before := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(c.save, "user1.dat"), before, before); err != nil {
		t.Fatal(err)
	}
	c.lookAgain()
	if got := c.inUse(); got != "" {
		t.Errorf("in use = %q once the file's date was old again, want none", got)
	}
	c.restore(first)
	if got := c.inUse(); got != first.ID {
		t.Errorf("in use = %q after restoring it again, want %s", got, first.ID)
	}
	touch(more, "extra.dat", "written while playing")
	c.lookAgain()
	if got := c.inUse(); got != "" {
		t.Errorf("in use = %q after a write in the game's other folder, want none", got)
	}
}
