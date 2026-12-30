package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// blockSnapshots has no snapshot succeed from here on: the folder they go to
// is a file.
func blockSnapshots(t *testing.T, ts *testServer) {
	t.Helper()
	settings, err := ts.daemon.Store.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.BackupsDir = filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(settings.BackupsDir, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := ts.daemon.Store.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
}

func trackOneFile(t *testing.T, ts *testServer, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(ts.saveDir, "a.sav"), []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
	if resp, body := ts.do(t, http.MethodPost, "/api/games", map[string]string{"name": "Moonlit Harbor", "savePath": ts.saveDir}); resp.StatusCode >= 300 {
		t.Fatalf("track: %d %v", resp.StatusCode, body)
	}
	waitInitialSnapshot(t, ts, "moonlit-harbor")
}

// A backup made under the name of an earlier one replaces it once it is whole.
// It emptied that one first, and if it then could not be finished there was
// neither.
func TestABackupFileThatFailsLeavesTheOneBefore(t *testing.T) {
	ts := startTestServer(t)
	trackOneFile(t, ts, "chapter one")
	dir := t.TempDir()
	path := filepath.Join(dir, "saves.sscb")
	if err := os.WriteFile(path, []byte("the backup before"), 0o666); err != nil {
		t.Fatal(err)
	}
	// Each save is put together in the temporary folder first.
	nowhere := filepath.Join(dir, "nowhere")
	for _, v := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(v, nowhere)
	}

	resp, body := ts.do(t, http.MethodPost, "/api/backup/export", map[string]any{
		"targetPath": path, "games": []map[string]string{{"id": "moonlit-harbor"}},
	})
	if resp.StatusCode < 400 {
		t.Fatalf("the backup succeeded: %v", body)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "the backup before" {
		t.Errorf("the earlier backup holds %d byte(s): %q", len(raw), raw)
	}
	if in, _ := os.ReadDir(dir); len(in) != 1 {
		t.Errorf("left behind: %v", in)
	}
}

// Nearly all of a backup is written as it is closed. A full disk was only
// heard of then, and the backup was said to be made.
func TestABackupFileOnAFullDiskIsNotMade(t *testing.T) {
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("no /dev/full here")
	}
	ts := startTestServer(t)
	trackOneFile(t, ts, "chapter one")
	path := filepath.Join(t.TempDir(), "saves.sscb")
	for _, p := range []string{path, path + ".part"} {
		if err := os.Symlink("/dev/full", p); err != nil {
			t.Fatal(err)
		}
	}

	resp, body := ts.do(t, http.MethodPost, "/api/backup/export", map[string]any{
		"targetPath": path, "games": []map[string]string{{"id": "moonlit-harbor"}},
	})
	if resp.StatusCode < 400 || !strings.Contains(string(body["error"]), "space") {
		t.Errorf("a backup on a full disk: %d %v", resp.StatusCode, body)
	}
}

// Putting one file back keeps the save as it is first, and does not go on
// without that copy.
func TestRestoringOneFileLeavesASaveItCouldNotKeep(t *testing.T) {
	ts := startTestServer(t)
	trackOneFile(t, ts, "chapter one")
	snaps, err := ts.daemon.Store.ListSnapshots("moonlit-harbor", "main")
	if err != nil || len(snaps) == 0 {
		t.Fatalf("no snapshot: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ts.saveDir, "a.sav"), []byte("chapter nine"), 0o666); err != nil {
		t.Fatal(err)
	}
	blockSnapshots(t, ts)

	resp, body := ts.do(t, http.MethodPost, "/api/games/moonlit-harbor/snapshot/"+snaps[0].ID+"/restore-file", map[string]string{"relPath": "a.sav"})
	if resp.StatusCode < 400 || !strings.Contains(string(body["error"]), "nothing was changed") {
		t.Errorf("restoring a file: %d %v", resp.StatusCode, body)
	}
	if raw, _ := os.ReadFile(filepath.Join(ts.saveDir, "a.sav")); string(raw) != "chapter nine" {
		t.Errorf("the save holds %q", raw)
	}
}
