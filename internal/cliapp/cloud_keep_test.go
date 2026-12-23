package cliapp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Lowering what the cloud keeps deletes copies, so `cloud keep` changes nothing
// until it has said how many and been told to.
func TestCloudKeepAsksBeforeItDeletes(t *testing.T) {
	keep, changes := 0, 0
	planFails := false
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/cloud/tidy-plan" && planFails:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"no such host"}`))
		case r.URL.Path == "/api/cloud/tidy-plan" && r.URL.Query().Get("keep") == "5":
			_, _ = w.Write([]byte(`{"copies":12,"bytes":3670016}`))
		case r.URL.Path == "/api/cloud/tidy-plan":
			_, _ = w.Write([]byte(`{"copies":0,"bytes":0}`))
		case r.URL.Path == "/api/settings":
			if r.Method == http.MethodPost {
				var body struct{ CloudKeep int }
				_ = json.NewDecoder(r.Body).Decode(&body)
				keep = body.CloudKeep
				changes++
			}
			_ = json.NewEncoder(w).Encode(map[string]int{"cloudKeep": keep})
		default:
			http.NotFound(w, r)
		}
	}))
	defer daemon.Close()
	home := t.TempDir()
	for _, v := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(v, home)
	}
	if err := os.MkdirAll(filepath.Join(home, ".opensave"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".opensave", "daemon.addr"), []byte(strings.TrimPrefix(daemon.URL, "http://")), 0o666); err != nil {
		t.Fatal(err)
	}

	for _, step := range []struct {
		args      []string
		planFails bool
		code      int
		keep      int // afterwards
	}{
		{args: []string{"5"}, code: 1, keep: 0},
		{args: []string{"5", "--json"}, code: 1, keep: 0},
		{args: []string{"5", "--yes"}, code: 0, keep: 5},
		{args: []string{"all"}, code: 0, keep: -1}, // nothing goes, nothing to ask
		{args: []string{"like-here"}, code: 0, keep: 0},
		{args: []string{"5"}, planFails: true, code: 1, keep: 0},
		{args: []string{"5", "--yes"}, planFails: true, code: 0, keep: 5},
		{args: []string{"0"}, code: 1, keep: 5},
		{args: []string{"5", "6"}, code: 1, keep: 5},
	} {
		planFails = step.planFails
		before := changes
		code := cmdCloud(append([]string{"keep"}, step.args...))
		if code != step.code || keep != step.keep {
			t.Errorf("cloud keep %v (plan fails: %v) exited %d with the setting at %d, want %d and %d",
				step.args, step.planFails, code, keep, step.code, step.keep)
		}
		if step.code != 0 && changes != before {
			t.Errorf("cloud keep %v was refused and changed the setting all the same", step.args)
		}
	}
}
