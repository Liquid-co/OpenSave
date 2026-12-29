package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v2/pkg/assetserver"
	options "github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

func page(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	body, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(body)
}

// The window's page comes through Wails' own asset handler, which looks for
// index.html once when it is made. A switch afterwards must still change
// what it serves, with nothing of the other interface left behind.
//
// Windows only: importing that handler on Linux needs the GTK and WebKit
// development files, which a machine that only runs the tests does not have.
func TestTheWindowIsServedTheInterfaceInUse(t *testing.T) {
	ui := newInterfaces(filepath.Join(t.TempDir(), interfaceFileName), builtInterfaces())
	h, err := assetserver.NewAssetHandler(options.Options{Assets: ui}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := page(t, h, "/"); code != 200 || !strings.Contains(body, "new") {
		t.Fatalf("GET / = %d %q, want the new page", code, body)
	}
	if code, _ := page(t, h, "/assets/classic.js"); code != 404 {
		t.Fatalf("the classic interface's files are served while the new one is in use (%d)", code)
	}
	if err := ui.Use(interfaceClassic); err != nil {
		t.Fatal(err)
	}
	if code, body := page(t, h, "/"); code != 200 || !strings.Contains(body, "classic") {
		t.Fatalf("after switching, GET / = %d %q, want the classic page", code, body)
	}
	if code, body := page(t, h, "/assets/classic.js"); code != 200 || body != "classic" {
		t.Fatalf("after switching, the classic interface's files: %d %q", code, body)
	}
	if code, _ := page(t, h, "/assets/new.js"); code != 404 {
		t.Fatalf("the new interface's files are still served after switching (%d)", code)
	}
}
