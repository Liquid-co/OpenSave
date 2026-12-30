package p2p

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/store"
)

// After a start, the other devices are asked how things stand soon, not at the
// first routine check a minute in: what was changed while OpenSave was closed
// waits for that.
func TestResyncLoop_TheFirstCheckComesSoon(t *testing.T) {
	if firstReconcileAfter > 15*time.Second {
		t.Errorf("the first check comes after %v", firstReconcileAfter)
	}
	asked := make(chan struct{}, 10)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked <- struct{}{}
		http.Error(w, "not now", http.StatusServiceUnavailable)
	}))
	defer peer.Close()
	at, err := url.Parse(peer.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(at.Port())

	e, s := newMatchTestEngine(t)
	e.ctx, e.cancel = context.WithCancel(context.Background())
	if err := s.UpsertPeer(store.Peer{ID: "node_other", Name: "Other", Address: at.Hostname(), Port: port, Status: "offline"}); err != nil {
		t.Fatal(err)
	}
	e.FirstCheckAfter = 20 * time.Millisecond
	e.StartResyncLoop()
	defer e.Stop()
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Error("the other device was not asked")
	}
}
