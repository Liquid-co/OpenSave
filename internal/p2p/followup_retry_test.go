package p2p

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// failsFirst holds the first manifest request until released and then fails
// it, as a list that does not arrive in time does. After that it answers with
// the same save this device holds.
type failsFirst struct {
	syncengine.Transport
	dir              string
	calls            atomic.Int32
	entered, release chan struct{}
}

func (f *failsFirst) FetchManifest(context.Context, syncengine.Peer, string, syncengine.ManifestQuery) (syncengine.ManifestResponse, error) {
	if f.calls.Add(1) == 1 {
		close(f.entered)
		<-f.release
		return syncengine.ManifestResponse{}, errors.New("context deadline exceeded")
	}
	m, err := delta.BuildManifest(f.dir)
	return syncengine.ManifestResponse{Manifest: m, ActiveBranch: "main"}, err
}

func newFailsFirst(t *testing.T) (*Engine, *failsFirst) {
	t.Helper()
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "opensave.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.EnsureDefaultSettings(home, filepath.Join(home, "backups")); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "save")
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.bin"), []byte("same"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateGame(store.Game{ID: "g", Name: "G", SavePath: dir, AutoSync: true, ActiveBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	// A device that answers pings: the retry round asks first who is there.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) }))
	t.Cleanup(srv.Close)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	if err := st.UpsertPeer(store.Peer{ID: "p", Name: "P", Address: "127.0.0.1", Port: port, Status: "online"}); err != nil {
		t.Fatal(err)
	}
	e := New(st, snapshot.New(st), func(string, string) {})
	f := &failsFirst{Transport: e.Sync.Transport, dir: dir, entered: make(chan struct{}), release: make(chan struct{})}
	e.Sync.Transport = f
	return e, f
}

func waitIdle(t *testing.T, e *Engine) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); e.Sync.SyncBusy("g"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the game is still syncing")
		}
	}
}

// A retry that succeeds as a queued follow-up is a retry that succeeded. Its
// result went nowhere, so the game stayed marked and was synced again every 20
// seconds for good: seen on a save of 238,000 files, at 1.3 cores and 1 GB.
func TestFollowUpSuccessClearsTheRetry(t *testing.T) {
	e, f := newFailsFirst(t)
	// Marked, as after a sync that failed.
	e.trackSyncOutcome(context.Background(), "g", map[string]syncengine.Result{"p": {Status: "error"}})
	peers := e.OnlinePeers()
	done := make(chan struct{})
	go func() { defer close(done); _, _ = e.Sync.SyncGame(context.Background(), "g", peers) }()
	<-f.entered
	if _, err := e.Sync.SyncGame(context.Background(), "g", peers); !errors.Is(err, syncengine.ErrSyncQueued) {
		t.Fatalf("a second request while syncing: %v, want queued", err)
	}
	close(f.release)
	<-done
	waitIdle(t, e)
	if n := f.calls.Load(); n != 2 {
		t.Fatalf("%d passes ran, want the failed one and its follow-up", n)
	}
	if e.isPending("g") {
		t.Error("the follow-up succeeded, but the game is still marked for retry")
	}
}

// The failsafe's own rounds do not queue a game behind the sync already
// running for it: a pass longer than the interval would then never end.
func TestFailsafeRounds_DoNotQueueBehindARunningSync(t *testing.T) {
	for name, round := range map[string]func(*Engine){
		"retry":     func(e *Engine) { e.retryPendingResyncs(context.Background()) },
		"reconcile": func(e *Engine) { e.syncAllGames(context.Background(), true) },
	} {
		t.Run(name, func(t *testing.T) {
			e, f := newFailsFirst(t)
			e.trackSyncOutcome(context.Background(), "g", map[string]syncengine.Result{"p": {Status: "error"}})
			peers := e.OnlinePeers()
			done := make(chan struct{})
			go func() { defer close(done); _, _ = e.Sync.SyncGame(context.Background(), "g", peers) }()
			<-f.entered
			round(e)
			close(f.release)
			<-done
			waitIdle(t, e)
			if n := f.calls.Load(); n != 1 {
				t.Errorf("%d passes ran, want only the one under way", n)
			}
			if !e.isPending("g") {
				t.Fatal("the sync failed, but nothing will retry it")
			}
			// And the next round, with nothing running, does retry it.
			round(e)
			if e.isPending("g") || f.calls.Load() != 2 {
				t.Errorf("after the next round: marked %v, %d passes; want the retry to have run and cleared it", e.isPending("g"), f.calls.Load())
			}
		})
	}
}
