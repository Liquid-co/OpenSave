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
	home := t.TempDir() // no OpenSave runs there, to pass the change to
	for _, v := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(v, home)
	}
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
	// The others go by it once they sync, as it is the latest.
	if now, err := d.Store.SyncListOf(game.ID); err != nil || now.List != "*.log" || now.At == 0 {
		t.Errorf("the list is %+v (%v), want *.log as changed now", now, err)
	}
}

// `opensave ignore <game> restore …` edits the restore list and nothing else:
// the sync list, the last-snapshot hash and what syncs stay as they were.
func TestIgnoreRestoreEditsOnlyTheRestoreList(t *testing.T) {
	d, err := daemon.New(daemon.Options{HomeOverride: t.TempDir(), DisableDiscovery: true})
	if err != nil {
		t.Fatal(err)
	}
	d.Scanner.ManifestURL = ""
	t.Cleanup(d.Stop)
	dir := t.TempDir()
	game := store.Game{ID: "g-cli-restore", Name: "CLI Restore", SavePath: dir, MaxSnapshots: 3}
	if err := d.Store.CreateGame(game); err != nil {
		t.Fatal(err)
	}
	if err := d.Store.SetSyncIgnoreForTest(game.ID, "local.cfg", 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Store.SetLastManifestHash(game.ID, "recorded"); err != nil {
		t.Fatal(err)
	}
	reload := func() store.Game {
		t.Helper()
		g, err := d.Store.GetGame(game.ID)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}

	if code := cmdIgnore(d, []string{game.ID, "restore", "add", "config.ini", "!local.cfg", "--json"}); code != 0 {
		t.Fatalf("restore add exited %d", code)
	}
	g := reload()
	if g.RestoreIgnore != "config.ini\n!local.cfg" {
		t.Errorf("restore list = %q", g.RestoreIgnore)
	}
	if g.SyncIgnore != "local.cfg" || g.LastManifestHash != "recorded" {
		t.Errorf("the restore list touched the sync list (%q) or the hash (%q)", g.SyncIgnore, g.LastManifestHash)
	}
	left := leftAloneByRestores(d, g, []string{"config.ini", "local.cfg", "slot1.sav"})
	if !left["config.ini"] || left["local.cfg"] || left["slot1.sav"] {
		t.Errorf("verdicts %v, want only config.ini left alone", left)
	}

	if code := cmdIgnore(d, []string{game.ID, "restore", "remove", "!local.cfg", "--json"}); code != 0 {
		t.Fatalf("restore remove exited %d", code)
	}
	if g := reload(); g.RestoreIgnore != "config.ini" {
		t.Errorf("after remove the restore list is %q", g.RestoreIgnore)
	}
	if code := cmdIgnore(d, []string{game.ID, "restore", "clear", "--json"}); code != 0 {
		t.Fatalf("restore clear exited %d", code)
	}
	if g := reload(); g.RestoreIgnore != "" || g.LastManifestHash != "recorded" {
		t.Errorf("after clear: list %q, hash %q", g.RestoreIgnore, g.LastManifestHash)
	}
}
