package cliapp

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// `cloud connect <provider> --code <code>` finishes the sign-in the code came
// from. It used to start another one first, and the provider refuses a code
// for any sign-in but its own.
func TestCloudConnect_ACodeDoesNotStartAnotherSignIn(t *testing.T) {
	var asked []string
	d := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		_, _ = w.Write([]byte(`{"authUrl":"https://example.test","success":true,"userEmail":"a@example.test"}`))
	}))
	defer d.Close()

	home := t.TempDir()
	for _, v := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(v, home)
	}
	dataDir := filepath.Join(home, ".opensave")
	if err := os.MkdirAll(dataDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "daemon.addr"), []byte(strings.TrimPrefix(d.URL, "http://")), 0o666); err != nil {
		t.Fatal(err)
	}

	if code := cloudConnect(true, []string{"dropbox", "--code", "abc"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if want := []string{"/api/auth/callback"}; !slices.Equal(asked, want) {
		t.Errorf("asked the daemon for %v, want %v", asked, want)
	}
}
