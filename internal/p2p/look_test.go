package p2p

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/opensave/opensave/internal/store"
)

func lookFixture(t *testing.T, theirs lookReply) (*Engine, *store.Store, *int) {
	t.Helper()
	lookSkips = &playUnsupported{until: lookSkips.until}
	asked := new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked++
		_ = json.NewEncoder(w).Encode(theirs)
	}))
	t.Cleanup(srv.Close)
	host, portText, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	s, err := store.Open(filepath.Join(t.TempDir(), "opensave.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.EnsureDefaultSettings(t.TempDir(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertPeer(store.Peer{ID: "deck", Name: "Steam Deck", Address: host, Port: port, Status: "online"}); err != nil {
		t.Fatal(err)
	}
	return &Engine{Store: s, Log: func(string, string) {}}, s, asked
}

func TestPullLooks_TakesANewerSharedLook(t *testing.T) {
	e, s, _ := lookFixture(t, lookReply{Shared: true, Look: `{"family":"frost"}`, ChangedMs: 2000})
	_ = s.SetSharedLook(store.SharedLook{Look: `{"family":"opensave"}`, ChangedMs: 1000, Shared: true})
	var told store.SharedLook
	e.OnLookChanged = func(l store.SharedLook) { told = l }
	if !e.PullLooks(context.Background()) {
		t.Fatal("a newer look from a device that shares it was not taken")
	}
	got, _ := s.GetSharedLook()
	if got.Look != `{"family":"frost"}` || got.ChangedMs != 2000 || !got.Shared || told.Look != got.Look {
		t.Fatalf("kept %+v, told the window %+v", got, told)
	}
}

func TestPullLooks_KeepsItsOwnWhenNewerOrNotSharing(t *testing.T) {
	// Theirs is older.
	e, s, _ := lookFixture(t, lookReply{Shared: true, Look: `{"family":"frost"}`, ChangedMs: 500})
	_ = s.SetSharedLook(store.SharedLook{Look: `{"family":"opensave"}`, ChangedMs: 1000, Shared: true})
	if e.PullLooks(context.Background()) {
		t.Fatal("an older look replaced this device's")
	}
	// This device does not share: it asks nobody.
	e2, s2, asked := lookFixture(t, lookReply{Shared: true, Look: `{"family":"frost"}`, ChangedMs: 9000})
	_ = s2.SetSharedLook(store.SharedLook{Look: `{"family":"opensave"}`, ChangedMs: 1000, Shared: false})
	if e2.PullLooks(context.Background()) || *asked != 0 {
		t.Fatalf("a device that does not share took a look (asked %d)", *asked)
	}
	// Theirs is not shared, or not JSON.
	for _, theirs := range []lookReply{{Shared: false, Look: `{"x":1}`, ChangedMs: 9000}, {Shared: true, Look: `not json`, ChangedMs: 9000}} {
		e3, s3, _ := lookFixture(t, theirs)
		_ = s3.SetSharedLook(store.SharedLook{Look: `{"family":"opensave"}`, ChangedMs: 1000, Shared: true})
		if e3.PullLooks(context.Background()) {
			t.Fatalf("took %+v", theirs)
		}
	}
}

// A device answers with its look only while it shares it.
func TestLookForPeers_OnlyWhenShared(t *testing.T) {
	e, s, _ := lookFixture(t, lookReply{})
	_ = s.SetSharedLook(store.SharedLook{Look: `{"family":"moss"}`, ChangedMs: 1, Shared: false})
	if r := e.lookForPeers(); r.Shared || r.Look != "" {
		t.Fatalf("a look that is not shared was handed out: %+v", r)
	}
	_ = s.SetSharedLook(store.SharedLook{Look: `{"family":"moss"}`, ChangedMs: 1, Shared: true})
	if r := e.lookForPeers(); !r.Shared || r.Look != `{"family":"moss"}` {
		t.Fatalf("a shared look was not handed out: %+v", r)
	}
}

// Over the relay, as on the LAN: only a paired device that proves itself.
func TestLook_OverTheRelayNeedsAProvenPairing(t *testing.T) {
	stranger := newAuthFixture(t, true)
	w := &WanClient{engine: stranger.engine}
	if status, _ := w.routeRequest(t.Context(), RelayMessage{Type: "request", From: "someone-else", Route: lookRoute, Method: http.MethodPost}); status != http.StatusUnauthorized {
		t.Fatalf("an unpaired device was answered: HTTP %d, want 401", status)
	}
	keyless := newAuthFixture(t, false)
	w = &WanClient{engine: keyless.engine}
	if status, _ := w.routeRequest(t.Context(), RelayMessage{Type: "request", From: keyless.peer.ID, Route: lookRoute, Method: http.MethodPost}); status != http.StatusUnauthorized {
		t.Fatalf("a keyless pairing was answered: HTTP %d, want 401", status)
	}
	f := newAuthFixture(t, true)
	_ = f.store.SetSharedLook(store.SharedLook{Look: `{"family":"moss"}`, ChangedMs: 7, Shared: true})
	w = &WanClient{engine: f.engine}
	status, data := w.routeRequest(t.Context(), f.signedRequest(lookRoute))
	if reply, ok := data.(lookReply); status != http.StatusOK || !ok || reply.Look != `{"family":"moss"}` {
		t.Fatalf("a signed request from the paired device: HTTP %d, %#v", status, data)
	}
}
