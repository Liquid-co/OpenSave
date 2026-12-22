package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/winreg"
)

// setFolder saves one of the two snapshot folders as Settings does, and gives
// the answer: what is kept now, or why it was refused.
func (ts *testServer) setFolder(t *testing.T, key, path string) (int, string) {
	t.Helper()
	resp, body := ts.do(t, http.MethodPost, "/api/settings", map[string]any{key: path})
	field := key
	if resp.StatusCode != http.StatusOK {
		field = "error"
	}
	var text string
	if err := json.Unmarshal(body[field], &text); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, text
}

// The box emptied is the folder there was to begin with, not a folder without
// a name: snapshots went below wherever OpenSave had been started from, which
// on Windows is mostly somewhere it may not write.
func TestSnapshotsFolderEmptiedIsTheUsualOne(t *testing.T) {
	ts := startTestServer(t)
	usual := ts.daemon.Paths.BackupsDir
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if status, kept := ts.setFolder(t, "backupsDir", elsewhere); status != http.StatusOK || kept != elsewhere {
		t.Fatalf("another folder was not taken: %d %s", status, kept)
	}
	if left, err := os.ReadDir(elsewhere); err != nil || len(left) != 0 {
		t.Errorf("trying the folder left %v in it (%v)", left, err)
	}

	if status, kept := ts.setFolder(t, "backupsDir", "  "); status != http.StatusOK || kept != usual {
		t.Errorf("emptied it is %q (%d), want %q", kept, status, usual)
	}
	// The other one may be empty: those are then kept with the rest.
	if status, kept := ts.setFolder(t, "syncBackupsDir", " "); status != http.StatusOK || kept != "" {
		t.Errorf("the folder for saves that arrive, emptied, is %q (%d), want empty", kept, status)
	}
}

// A folder snapshots cannot be kept in is refused with the reason, and the one
// there was stays.
func TestSnapshotsFolderThatCannotHoldThemIsRefused(t *testing.T) {
	ts := startTestServer(t)
	usual, more := ts.daemon.Paths.BackupsDir, t.TempDir()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := ts.daemon.Store.CreateGame(store.Game{ID: "g", Name: "Some Game", SavePath: ts.saveDir}); err != nil {
		t.Fatal(err)
	}
	if err := ts.daemon.Store.AddGameRoot("g", "config", more); err != nil {
		t.Fatal(err)
	}

	for label, c := range map[string]struct{ path, says string }{
		"only part of a path":         {"OpenSave snapshots", "whole path"},
		"a file":                      {file, "cannot be kept there"},
		"below a file":                {filepath.Join(file, "snapshots"), "cannot be kept there"},
		"a game's save folder":        {ts.saveDir, "Some Game"},
		"inside a game's save folder": {filepath.Join(ts.saveDir, "snapshots"), "Some Game"},
		"inside another folder of it": {filepath.Join(more, "snapshots"), "Some Game"},
		"holding a game's save":       {filepath.Dir(ts.saveDir), "Some Game"},
	} {
		for _, key := range []string{"backupsDir", "syncBackupsDir"} {
			if status, why := ts.setFolder(t, key, c.path); status != http.StatusBadRequest || !strings.Contains(why, c.says) {
				t.Errorf("%s, %s: %d %q, want it refused, saying %q", key, label, status, why, c.says)
			}
		}
	}
	settings, err := ts.daemon.Store.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.BackupsDir != usual || settings.SyncBackupsDir != usual {
		t.Errorf("a refused folder was kept: %q and %q", settings.BackupsDir, settings.SyncBackupsDir)
	}
}

// Back to a folder that holds a game's registry saves: those are OpenSave's own
// copies, kept among the snapshots.
func TestSnapshotsFolderMayHoldRegistryCaptures(t *testing.T) {
	ts := startTestServer(t)
	usual := ts.daemon.Paths.BackupsDir
	if err := ts.daemon.Store.CreateGame(store.Game{ID: "g", Name: "Some Game", SavePath: ts.saveDir}); err != nil {
		t.Fatal(err)
	}
	if err := ts.daemon.Store.AddGameRoot("g", winreg.LocationName, snapshot.RegistryDir(usual, "g")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{t.TempDir(), usual} {
		if status, kept := ts.setFolder(t, "backupsDir", path); status != http.StatusOK || kept != path {
			t.Errorf("%s: %d %s", path, status, kept)
		}
	}
}

// What was set before any of this was checked never stands in the way of
// another setting.
func TestSnapshotsFolderIsOnlyCheckedWhenItChanges(t *testing.T) {
	ts := startTestServer(t)
	settings, err := ts.daemon.Store.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.BackupsDir = ts.saveDir
	if err := ts.daemon.Store.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	if err := ts.daemon.Store.CreateGame(store.Game{ID: "g", Name: "Some Game", SavePath: ts.saveDir}); err != nil {
		t.Fatal(err)
	}
	if resp, body := ts.do(t, http.MethodPost, "/api/settings", map[string]any{
		"backupsDir": ts.saveDir, "deviceName": "Renamed",
	}); resp.StatusCode != http.StatusOK {
		t.Errorf("another setting could not be saved: %d %s", resp.StatusCode, body["error"])
	}
}
