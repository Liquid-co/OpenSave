package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opensave/opensave/internal/store"
)

func keepSnapshotsIn(t *testing.T, d *Daemon, first, second string) {
	t.Helper()
	settings, err := d.Store.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.BackupsDir, settings.SyncBackupsDir = first, second
	if err := d.Store.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
}

// A save folder snapshots are written into is not tracked: each would have the
// ones before it in it.
func TestTrackingRefusesAFolderThatHoldsTheSnapshots(t *testing.T) {
	d := newTestDaemon(t)
	usual := d.Paths.BackupsDir
	games := t.TempDir()
	folder := func(name string) string {
		dir := filepath.Join(games, name)
		if err := os.MkdirAll(dir, 0o777); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	for label, c := range map[string]struct{ first, second, name, save string }{
		"holds them":                               {filepath.Join(folder("Holds"), "snapshots"), usual, "Holds", folder("Holds")},
		"holds those of saves that arrive":         {usual, filepath.Join(folder("Holds Too"), "snapshots"), "Holds Too", folder("Holds Too")},
		"is the folder the game's own would be in": {games, usual, "Balatro", folder("Balatro")},
	} {
		keepSnapshotsIn(t, d, c.first, c.second)
		_, err := d.TrackGame(store.Game{Name: c.name, SavePath: c.save})
		if err == nil || !strings.Contains(err.Error(), "keeps snapshots in") {
			t.Errorf("%s: tracked (%v)", label, err)
		}
	}
	// Beside the snapshots is fine, under another name.
	keepSnapshotsIn(t, d, games, usual)
	if _, err := d.TrackGame(store.Game{Name: "Another Name", SavePath: folder("Balatro")}); err != nil {
		t.Errorf("a save beside the snapshots: %v", err)
	}

	// Nor given to a game as another folder of it.
	config := folder("Config")
	keepSnapshotsIn(t, d, filepath.Join(config, "snapshots"), usual)
	if _, err := d.CheckRestoreTarget(config); err == nil {
		t.Error("a folder that holds the snapshots was given to a game")
	}
}

// An empty or partial folder from before it was checked is the usual one again
// once OpenSave starts, and every other is left alone.
func TestSnapshotsFolderIsRepairedAtTheStart(t *testing.T) {
	home := t.TempDir()
	start := func() *Daemon {
		d, err := New(Options{HomeOverride: home, DisableDiscovery: true})
		if err != nil {
			t.Fatal(err)
		}
		d.Scanner.ManifestURL = ""
		return d
	}
	d := start()
	usual, chosen := d.Paths.BackupsDir, filepath.Join(t.TempDir(), "chosen")
	for _, c := range []struct{ first, second, wantFirst, wantSecond string }{
		{"", "", usual, ""},
		{"snapshots", "arrived", usual, ""},
		{chosen, "arrived", chosen, ""},
		{chosen, "", chosen, ""},
		{chosen, usual, chosen, usual},
	} {
		keepSnapshotsIn(t, d, c.first, c.second)
		d.Stop()
		d = start()
		settings, err := d.Store.GetSettings()
		if err != nil {
			t.Fatal(err)
		}
		if settings.BackupsDir != c.wantFirst || settings.SyncBackupsDir != c.wantSecond {
			t.Errorf("%q and %q became %q and %q, want %q and %q", c.first, c.second,
				settings.BackupsDir, settings.SyncBackupsDir, c.wantFirst, c.wantSecond)
		}
	}
	d.Stop()
}
