package p2p

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/opensave/opensave/internal/e2ee"
	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// A paired device's list is gone by for the game it means, also where this
// device tracks that under an id of its own.
func TestPeerSyncList_GoesByAPairedDevice(t *testing.T) {
	f := newAuthFixture(t, true)
	f.engine.Sync = syncengine.New(f.store, snapshot.New(f.store), nil)
	f.engine.Sync.ReplaceSyncList = func(gameID, peerID string, theirs store.SyncList) error {
		if peerID != f.peer.ID {
			t.Errorf("taken as %q's", peerID)
		}
		return f.store.SetSyncIgnoreForTest(gameID, theirs.List, theirs.At)
	}
	trackSyncing(t, f.store, "hades")
	if err := f.store.AddGameAlias("hades-steam", "hades"); err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	f.engine.RegisterRoutes(r)
	local, err := f.store.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	sent := 0
	send := func(body string, signed bool) int {
		req := f.lanRequest(t, http.MethodPost, "/api/p2p/sync-list", []byte(body))
		sent++
		nonce, at := "sync-list-"+strconv.Itoa(sent), time.Now().UnixMilli()
		req.Header.Set(lanAuthNonceHeader, nonce)
		req.Header.Set(lanAuthTimeHeader, strconv.FormatInt(at, 10))
		mac := e2ee.RequestMAC(f.authKey, f.peer.ID, local.NodeID, req.URL.RequestURI(), http.MethodPost, []byte(body), nonce, at)
		if !signed {
			mac = "AAAA" + mac[4:]
		}
		req.Header.Set(lanAuthHeader, mac)
		req.RemoteAddr = "192.0.2.10:40000"
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	want := func(what string, code, wantCode int, list store.SyncList) {
		t.Helper()
		if now, err := f.store.SyncListOf("hades"); err != nil || now != list || code != wantCode {
			t.Errorf("%s: HTTP %d, and the list is %+v (%v); want %d and %+v", what, code, now, err, wantCode, list)
		}
	}

	first := store.SyncList{List: "*.log\npc.cfg", At: 200}
	want("under another id", send(`{"gameId":"hades-steam","list":"*.log\npc.cfg","at":200}`, true), 200, first)
	want("an older one, arriving late", send(`{"gameId":"hades","list":"","at":100}`, true), 200, first)
	want("one nobody signed", send(`{"gameId":"hades","list":"*","at":300}`, false), 401, first)
	want("a game not tracked here", send(`{"gameId":"celeste","list":"*","at":300}`, true), 200, first)
	for _, bad := range []string{`{"gameId":"hades","at":300}`, `{"list":"*","at":300}`, `nonsense`} {
		want(bad, send(bad, true), 400, first)
	}
	want("emptied", send(`{"gameId":"hades","list":"","at":300}`, true), 200, store.SyncList{At: 300})
}
