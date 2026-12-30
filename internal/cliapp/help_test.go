package cliapp

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A --help that a command did not know was ignored, and the command ran:
// `opensave prune --help` deleted snapshots, `opensave remove <game> --help`
// stopped tracking the game and `opensave daemon --help` started a daemon.
// Asking about a command, in any of the ways there are, asks nothing of a
// running daemon and leaves no file.
func TestHelpForACommandRunsNothing(t *testing.T) {
	var asked atomic.Value
	asked.Store("")
	running := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Store(r.Method + " " + r.URL.Path)
		_, _ = w.Write([]byte("{}"))
	}))
	defer running.Close()

	home := t.TempDir()
	for _, v := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(v, home)
	}
	dataDir := filepath.Join(home, ".opensave")
	if err := os.MkdirAll(dataDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "daemon.addr"), []byte(strings.TrimPrefix(running.URL, "http://")), 0o666); err != nil {
		t.Fatal(err)
	}

	for _, name := range append(commandNames(), "collections") {
		for _, args := range [][]string{{name, "--help"}, {name, "-h"}, {name, "something", "--help"}, {"help", name}} {
			line := "opensave " + strings.Join(args, " ")
			code := make(chan int, 1)
			go func() { code <- quietly(t, func() int { return Run(args) }) }()
			select {
			case rc := <-code:
				if rc != 0 {
					t.Errorf("%s exited %d", line, rc)
				}
			case <-time.After(15 * time.Second):
				t.Fatalf("%s is still running: it did what the command does instead of explaining it", line)
			}
			if what := asked.Swap(""); what != "" {
				t.Errorf("%s asked the running daemon: %s", line, what)
			}
			files, err := os.ReadDir(dataDir)
			if err != nil || len(files) != 1 {
				t.Fatalf("%s left files behind (%v): %v", line, err, files)
			}
		}
	}
}

// What follows "--" belongs to the game that `opensave wrap` runs.
func TestHelpAfterASeparatorIsTheOtherProgrammes(t *testing.T) {
	if asksForHelp([]string{"celeste", "--", "game.exe", "--help"}) {
		t.Error("a --help for the wrapped program was taken for ours")
	}
	if !asksForHelp([]string{"celeste", "--help", "--", "game.exe"}) {
		t.Error("a --help before the separator was not seen")
	}
}

// A command that does not exist has no help, and says so without making a
// database first.
func TestHelpForAnUnknownCommand(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(v, home)
	}
	if rc := quietly(t, func() int { return Run([]string{"prnue", "--help"}) }); rc == 0 {
		t.Error("help for a command that does not exist exited 0")
	}
	if files, _ := os.ReadDir(home); len(files) != 0 {
		t.Errorf("it left files behind: %v", files)
	}
}
