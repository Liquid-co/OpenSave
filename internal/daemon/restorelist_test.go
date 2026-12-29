package daemon

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/opensave/opensave/internal/ignore"
	"github.com/opensave/opensave/internal/store"
)

// The restore rules are the sync rules with the restore list read after
// them: empty, exactly the sync rules; a line adds a file a restore leaves
// alone; a "!" line makes restores write back one that does not sync, a
// settings file the game database names included.
func TestRestoreIgnoreText(t *testing.T) {
	d := newTestDaemon(t)
	d.P2P.Sync.DeviceSettingsFor = func(store.Game) []string { return []string{"/settings.ini"} }
	game := store.Game{ID: "g", SavePath: t.TempDir(), SyncIgnore: "local.cfg"}

	if got, want := d.RestoreIgnoreText(game), d.IgnoreText(game); got != want {
		t.Fatalf("with no restore list: %q, want the sync rules %q", got, want)
	}
	for _, c := range []struct {
		list, path string
		left       bool
	}{
		{"config.ini", "config.ini", true},
		{"config.ini", "slot1.sav", false},
		{"!local.cfg", "local.cfg", false},
		{"!/settings.ini", "settings.ini", false},
		{"", "local.cfg", true},
		{"", "settings.ini", true},
		{"*\n!*.sav", "slot1.sav", false},
		{"*\n!*.sav", "notes.txt", true},
	} {
		g := game
		g.RestoreIgnore = c.list
		if got := ignore.Parse(d.RestoreIgnoreText(g)).Match(c.path); got != c.left {
			t.Errorf("restore list %q: %s left alone = %v, want %v", c.list, c.path, got, c.left)
		}
	}
}

// A restore follows the restore list: a file it names is left alone though it
// syncs, and a "!" line writes back a file that does not sync.
func TestRestoreFollowsTheRestoreList(t *testing.T) {
	d := newTestDaemon(t)
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(rel string) string {
		raw, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			return "<absent>"
		}
		return string(raw)
	}
	write("slot1.sav", "then")
	write("config.ini", "then")
	write("local.cfg", "then")
	game := store.Game{ID: "g-restore-list", Name: "Restore List", SavePath: dir, MaxSnapshots: 5}
	if err := d.Store.CreateGame(game); err != nil {
		t.Fatal(err)
	}
	game, err := d.Store.GetGame(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	game.SyncIgnore = "local.cfg" // not stored by CreateGame
	if err := d.Store.SetSyncIgnoreForTest(game.ID, game.SyncIgnore, 0); err != nil {
		t.Fatal(err)
	}
	snap, err := d.Snapshots.Create(game.ID, "", false)
	if err != nil {
		t.Fatal(err)
	}
	write("slot1.sav", "now")
	write("config.ini", "now")
	write("local.cfg", "now")

	game, err = d.Store.GetGame(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Without a restore list, local.cfg (not synced) is left alone and
	// config.ini (synced) is written back.
	if got := ignore.Parse(d.RestoreIgnoreText(game)); !got.Match("local.cfg") || got.Match("config.ini") {
		t.Fatalf("set-up: the sync list is not in force (%q)", d.RestoreIgnoreText(game))
	}
	game.RestoreIgnore = "config.ini\n!local.cfg"
	if err := d.Store.UpdateGame(game); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Snapshots.Restore(game.ID, snap.ID); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"slot1.sav": "then", "config.ini": "now", "local.cfg": "then"} {
		if got := read(rel); got != want {
			t.Errorf("%s is %q after the restore, want %q", rel, got, want)
		}
	}
}
