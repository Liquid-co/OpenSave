package daemon

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/watcher"
)

// For a recognised game the watcher hashes with the settings files the game
// database names (IgnoreText), not the written rules alone. Restating the
// last-snapshot hash with the written rules alone never matched once such a
// file existed, so every edit of the list cleared it and the next file event
// of any kind took a snapshot of a save nobody had changed.
func TestLastSnapshotHashUnderCountsDeviceSettings(t *testing.T) {
	d := newTestDaemon(t)
	d.P2P.Sync.DeviceSettingsFor = func(store.Game) []string { return []string{"/settings.ini"} }

	dir := t.TempDir()
	for rel, content := range map[string]string{"slot1.sav": "act 1", "settings.ini": "graphics", "logs/a.log": "log"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	delta.InvalidateRoot(dir)
	m, _, err := delta.BuildMultiManifest(dir, nil)
	if err != nil {
		t.Fatal(err)
	}

	game := store.Game{ID: "g-settings", SavePath: dir}
	oldIgnore := d.IgnoreText(game)
	game.LastManifestHash = watcher.ContentHash(m, oldIgnore)

	t.Run("a line added: restated", func(t *testing.T) {
		g := game
		g.SyncIgnore = "logs/"
		want := watcher.ContentHash(m, d.IgnoreText(g))
		if got := d.LastSnapshotHashUnder(g, oldIgnore); got != want {
			t.Errorf("got %q, want the save's hash under the new rules %q", got, want)
		}
	})
	t.Run("the settings file brought back: cleared", func(t *testing.T) {
		g := game
		g.SyncIgnore = "!/settings.ini"
		if got := d.LastSnapshotHashUnder(g, oldIgnore); got != "" {
			t.Errorf("got %q, though settings.ini was never part of the recorded hash", got)
		}
	})
}

// Adding an empty save location to a recognised game restates its hash, as
// it does for any game: the hash is compared with the settings files left out,
// as the watcher recorded it.
func TestLocationsChangedCountsDeviceSettings(t *testing.T) {
	d := newTestDaemon(t)
	d.P2P.Sync.DeviceSettingsFor = func(store.Game) []string { return []string{"/settings.ini"} }

	dir := t.TempDir()
	for rel, content := range map[string]string{"slot1.sav": "act 1", "settings.ini": "graphics"} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	game := store.Game{ID: "g-locations", Name: "Locations", SavePath: dir, MaxSnapshots: 3}
	if err := d.Store.CreateGame(game); err != nil {
		t.Fatal(err)
	}
	delta.InvalidateRoot(dir)
	before, _, err := delta.BuildMultiManifest(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	rules := d.IgnoreText(game)
	if err := d.Store.SetLastManifestHash(game.ID, watcher.ContentHash(before, rules)); err != nil {
		t.Fatal(err)
	}

	extra := t.TempDir()
	if err := d.Store.AddGameRoot(game.ID, "config", extra); err != nil {
		t.Fatal(err)
	}
	d.LocationsChanged(game.ID, map[string]string{})

	after, _, err := delta.BuildMultiManifest(dir, map[string]string{"config": extra})
	if err != nil {
		t.Fatal(err)
	}
	got, err := d.Store.GetGame(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := watcher.ContentHash(after, rules); got.LastManifestHash != want {
		t.Errorf("hash %q after adding an empty location, want it restated to %q", got.LastManifestHash, want)
	}
}
