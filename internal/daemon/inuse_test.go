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
	if err := c.d.Store.UpdateGame(game); err != nil {
		t.Fatal(err)
	}
	first := c.play("act 1")
	c.play("act 2")
	c.restore(first)
	again := func() { // as if the last look were long ago
		c.d.inUse.mu.Lock()
		defer c.d.inUse.mu.Unlock()
		for id, was := range c.d.inUse.checked {
			was.at = time.Now().Add(-2 * inUseFresh)
			c.d.inUse.checked[id] = was
		}
	}
	if got := c.inUse(); got != first.ID {
		t.Fatalf("in use = %q after restoring %s", got, first.ID)
	}

	later := time.Now().Add(time.Minute)
	touch := func(name, content string) {
		t.Helper()
		p := filepath.Join(c.save, name)
		if err := os.WriteFile(p, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, later, later); err != nil {
			t.Fatal(err)
		}
	}
	touch("game.log", "started")
	again()
	if got := c.inUse(); got != first.ID {
		t.Errorf("in use = %q after a file that does not sync was written, want %s", got, first.ID)
	}
	touch("user1.dat", "another act 2")
	again()
	if got := c.inUse(); got != "" {
		t.Errorf("in use = %q after playing on, want none", got)
	}
	c.restore(first)
	if got := c.inUse(); got != first.ID {
		t.Errorf("in use = %q after restoring it again, want %s", got, first.ID)
	}
}
