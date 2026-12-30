package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// DNS rebinding: a page on evil.example re-points its name at 127.0.0.1 after
// loading, then asks http://evil.example:<port>/... — same-origin to the
// browser, so a GET carries no Origin header and the Origin check never sees
// it. What gives it away is the Host header.

func getWithHost(t *testing.T, ts *testServer, host, path string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func portOf(ts *testServer) string {
	return ts.base[strings.LastIndex(ts.base, ":")+1:]
}

func TestAPI_ARebindingPageCannotRead(t *testing.T) {
	ts := startTestServer(t)
	port := portOf(ts)
	for _, host := range []string{"evil.example:" + port, "evil.example", "localhost.evil.example:" + port, "127.0.0.1.nip.io:" + port} {
		for _, path := range []string{
			"/api/games",     // save paths, which hold the account name
			"/api/settings",  // a WebDAV password, the room code
			"/api/p2p/games", // the peer routes serve loopback without a signature
			"/api/folders",   // any folder's listing
		} {
			if resp := getWithHost(t, ts, host, path); resp.StatusCode != http.StatusForbidden {
				t.Errorf("Host %s: GET %s answered %d, want 403", host, path, resp.StatusCode)
			}
		}
	}
}

// What the app's window, the CLI, the Steam Deck plugin and the other
// devices' daemons send.
func TestAPI_LocalHostsAreServed(t *testing.T) {
	ts := startTestServer(t)
	port := portOf(ts)
	for _, host := range []string{
		"127.0.0.1:" + port, "localhost:" + port, "LocalHost:" + port, "[::1]:" + port,
		"0.0.0.0:" + port, "localhost", "127.0.0.1", "[::1]", "192.168.1.20:" + port,
	} {
		for _, path := range []string{"/api/settings", "/api/p2p/games", "/api/p2p/ping"} {
			if resp := getWithHost(t, ts, host, path); resp.StatusCode != http.StatusOK {
				t.Errorf("Host %s: GET %s answered %d, want 200", host, path, resp.StatusCode)
			}
		}
	}
}

// A device on the network may know this one by a name (steamdeck.local); the
// peer routes it calls do their own checking, so its Host is not judged.
func TestAPI_NetworkPeersMayUseANameForThisDevice(t *testing.T) {
	served := false
	h := refuseForeignHost(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { served = true }))

	req := httptest.NewRequest(http.MethodGet, "http://steamdeck.local:8383/api/p2p/ping", nil)
	req.RemoteAddr = "192.168.1.20:51000"
	h.ServeHTTP(httptest.NewRecorder(), req)
	if !served {
		t.Error("a request from another device, by name, was refused")
	}

	served = false
	req = httptest.NewRequest(http.MethodGet, "http://steamdeck.local:8383/api/p2p/ping", nil)
	req.RemoteAddr = "[::1]:51000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if served || rec.Code != http.StatusForbidden {
		t.Errorf("the same name from this machine was served (code %d)", rec.Code)
	}
}
