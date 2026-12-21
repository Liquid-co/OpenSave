package cliapp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/opensave/opensave/internal/daemon"
	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/watcher"
)

// `opensave ignore add` on a recognised game keeps the record of the last
// snapshot, as the app does. It passed the written rules alone as the rules
// that record was made under, which never matched once the game's settings
// file existed, so every edit from the command line cleared it.
func TestIgnoreAddKeepsTheLastSnapshotHash(t *testing.T) {
	d, err := daemon.New(daemon.Options{HomeOverride: t.TempDir(), DisableDiscovery: true})
	if err != nil {
		t.Fatal(err)
	}
	d.Scanner.ManifestURL = ""
	t.Cleanup(d.Stop)
	d.P2P.Sync.DeviceSettingsFor = func(store.Game) []string { return []string{"/settings.ini"} }

	dir := t.TempDir()
	for rel, content := range map[string]string{"slot1.sav": "act 1", "settings.ini": "graphics", "run.log": "log"} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	game := store.Game{ID: "g-cli", Name: "CLI", SavePath: dir, MaxSnapshots: 3}
	if err := d.Store.CreateGame(game); err != nil {
		t.Fatal(err)
	}
	delta.InvalidateRoot(dir)
	m, _, err := delta.BuildMultiManifest(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Store.SetLastManifestHash(game.ID, watcher.ContentHash(m, d.IgnoreText(game))); err != nil {
		t.Fatal(err)
	}

	if code := saveIgnore(d, true, game.ID, game.Name, []string{"*.log"}); code != 0 {
		t.Fatalf("saveIgnore exited %d", code)
	}
	got, err := d.Store.GetGame(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := watcher.ContentHash(m, d.IgnoreText(got)); got.LastManifestHash != want {
		t.Errorf("last-snapshot hash %q after adding a line, want it restated to %q", got.LastManifestHash, want)
	}
}
