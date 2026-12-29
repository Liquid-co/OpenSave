package p2p

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/opensave/opensave/internal/e2ee"
	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// trackSyncing tracks a game that syncs by itself.
func trackSyncing(t *testing.T, s *store.Store, id string) {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "slot1.sav"), "one")
	if err := s.CreateGame(store.Game{ID: id, Name: id, SavePath: dir, ActiveBranch: "main", AutoSync: true}); err != nil {
		t.Fatal(err)
	}
}

func syncsByItself(t *testing.T, s *store.Store, gameID string) bool {
	t.Helper()
	g, err := s.GetGame(gameID)
	if err != nil {
		t.Fatal(err)
	}
	return g.AutoSync
}

// A paired device's notice is followed for the game it means, also where this
// device tracks that under an id of its own.
func TestPeerAutoSync_FollowsAPairedDevice(t *testing.T) {
	f := newAuthFixture(t, true)
	f.engine.Sync = syncengine.New(f.store, snapshot.New(f.store), nil)
	var said []string
	f.engine.Sync.OnAutoSyncTaken = func(gameID, peerID string, on bool) {
		said = append(said, gameID+" "+peerID+" "+strconv.FormatBool(on))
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
	send := func(body string) int {
		req := f.lanRequest(t, http.MethodPost, "/api/p2p/auto-sync", []byte(body))
		// Each request once: a second with the same nonce is a replay.
		sent++
		nonce, at := "auto-sync-"+strconv.Itoa(sent), time.Now().UnixMilli()
		req.Header.Set(lanAuthNonceHeader, nonce)
		req.Header.Set(lanAuthTimeHeader, strconv.FormatInt(at, 10))
		req.Header.Set(lanAuthHeader, e2ee.RequestMAC(f.authKey, f.peer.ID, local.NodeID, req.URL.RequestURI(), http.MethodPost, []byte(body), nonce, at))
		req.RemoteAddr = "192.0.2.10:40000"
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := send(`{"gameId":"hades-steam","on":false,"at":200}`); code != http.StatusOK || syncsByItself(t, f.store, "hades") {
		t.Errorf("turned off under another id: HTTP %d, syncs by itself still: %v", code, syncsByItself(t, f.store, "hades"))
	}
	if code := send(`{"gameId":"hades","on":true,"at":100}`); code != http.StatusOK || syncsByItself(t, f.store, "hades") {
		t.Errorf("an older choice, arriving late, was followed (HTTP %d)", code)
	}
	if code := send(`{"gameId":"celeste","on":false,"at":300}`); code != http.StatusOK {
		t.Errorf("a game not tracked here: HTTP %d, want it accepted and left", code)
	}
	for _, bad := range []string{`{"gameId":"hades","at":300}`, `{"on":true,"at":300}`, `nonsense`} {
		if code := send(bad); code != http.StatusBadRequest {
			t.Errorf("%s: HTTP %d, want 400", bad, code)
		}
	}
	if len(said) != 1 || said[0] != "hades "+f.peer.ID+" false" {
		t.Errorf("said it followed %q", said)
	}
}

// The switch as a request on the LAN carries it, and what is not one.
func TestAutoSyncInAnAddress(t *testing.T) {
	for _, want := range []store.AutoSync{{On: true, At: 0}, {On: false, At: 1766400000000}} {
		q := url.Values{}
		autoSyncToQuery(q, &want)
		parsed, err := url.ParseQuery(q.Encode())
		if err != nil {
			t.Fatal(err)
		}
		if got := autoSyncFromQuery(parsed); got == nil || *got != want {
			t.Errorf("%+v arrived as %+v", want, got)
		}
	}
	none := url.Values{}
	autoSyncToQuery(none, nil)
	if len(none) != 0 {
		t.Errorf("nothing to say was sent as %q", none.Encode())
	}
	for _, q := range []string{"", "autoSync=false", "autoSync=maybe&autoSyncAt=1", "autoSync=true&autoSyncAt=soon"} {
		parsed, _ := url.ParseQuery(q)
		if got := autoSyncFromQuery(parsed); got != nil {
			t.Errorf("%q was read as %+v", q, got)
		}
	}
}

// A sync that was interrupted is tried again, and by then the game may be set
// not to sync by itself: then only if somebody had asked for it.
func TestRetry_LeavesAGameTurnedOffAlone(t *testing.T) {
	for _, asked := range []bool{false, true} {
		t.Run("asked for "+strconv.FormatBool(asked), func(t *testing.T) {
			var tried atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "/manifest/") {
					tried.Add(1)
					http.Error(w, "cut off", http.StatusInternalServerError)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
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
			trackSyncing(t, s, "hades")
			e := New(s, snapshot.New(s), func(string, string) {})
			t.Cleanup(e.Stop)

			ctx := context.Background()
			if !asked {
				ctx = syncengine.Automatic(ctx)
			}
			_, _ = e.SyncGame(ctx, "hades")
			if !e.isPending("hades") || tried.Load() == 0 {
				t.Fatal("setup: the sync was not interrupted")
			}
			if err := s.SetAutoSync("hades", false); err != nil {
				t.Fatal(err)
			}
			tried.Store(0)
			e.retryPendingResyncs(context.Background())
			if got := tried.Load() > 0; got != asked {
				t.Errorf("tried again: %v, want %v", got, asked)
			}
			if got := e.isPending("hades"); got != asked {
				t.Errorf("still to be tried: %v, want %v", got, asked)
			}
		})
	}
}
