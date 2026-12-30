package api

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/opensave/opensave/internal/daemon"
)

// Quitting stops the answer to a conflict as it stops a sync, and waits for it.
// One being applied went on by itself, with the database closed under it, and
// kept the file open: now and then a test here failed on Windows for not being
// able to remove it.
func TestAnsweringAConflictEndsWithTheApp(t *testing.T) {
	for range 10 {
		d, err := daemon.New(daemon.Options{HomeOverride: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		d.Scanner.ManifestURL = ""
		srv := New(d)
		addr, err := srv.Start(0)
		if err != nil {
			t.Fatal(err)
		}
		ts := &testServer{base: "http://" + addr, daemon: d, server: srv, saveDir: t.TempDir()}
		if err := os.WriteFile(filepath.Join(ts.saveDir, "a.sav"), []byte("chapter one"), 0o666); err != nil {
			t.Fatal(err)
		}
		ts.do(t, http.MethodPost, "/api/games", map[string]string{"name": "Moonlit Harbor", "savePath": ts.saveDir})
		for _, answer := range []string{"keep-local", "keep-remote", "merge-branch"} {
			ts.do(t, http.MethodPost, "/api/games/moonlit-harbor/resolve-conflict", map[string]string{"peerId": "gone", "resolution": answer})
			ts.do(t, http.MethodPost, "/api/games/moonlit-harbor/resolve-location-conflict", map[string]string{"peerId": "gone", "root": "config", "resolution": "keep-local"})
		}
		srv.Stop()
		d.Stop()

		stacks := make([]byte, 1<<20)
		stacks = stacks[:runtime.Stack(stacks, true)]
		for _, at := range []string{"handleResolveConflict", "handleResolveRootConflict"} {
			if strings.Contains(string(stacks), at) {
				t.Fatalf("still at work after the app stopped: %s", at)
			}
		}
	}
}
