package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/opensave/opensave/internal/store"
)

func postLook(t *testing.T, ts *testServer, body any) (int, store.SharedLook) {
	t.Helper()
	raw, _ := json.Marshal(body)
	resp, err := http.Post(ts.base+"/api/look", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var l store.SharedLook
	_ = json.NewDecoder(resp.Body).Decode(&l)
	return resp.StatusCode, l
}

func TestLook_AnOlderLookFromTheWindowDoesNotWin(t *testing.T) {
	ts := startTestServer(t)
	if code, l := postLook(t, ts, map[string]any{"look": `{"family":"frost"}`, "changedMs": 2000, "shared": true}); code != 200 || l.Look != `{"family":"frost"}` {
		t.Fatalf("first look: %d %+v", code, l)
	}
	// The window had not yet taken the newer one another device sent.
	code, l := postLook(t, ts, map[string]any{"look": `{"family":"opensave"}`, "changedMs": 1000, "shared": true})
	if code != 200 || l.Look != `{"family":"frost"}` || l.ChangedMs != 2000 {
		t.Fatalf("an older look replaced a newer one: %d %+v", code, l)
	}
	// Turning sharing off keeps the look but stops sharing it.
	if _, l := postLook(t, ts, map[string]any{"shared": false}); l.Shared || l.Look != `{"family":"frost"}` {
		t.Fatalf("after turning off: %+v", l)
	}
	if code, _ := postLook(t, ts, map[string]any{"look": "not json", "changedMs": 3000, "shared": true}); code != 400 {
		t.Errorf("a look that is not JSON answered %d", code)
	}
	if code, _ := postLook(t, ts, map[string]any{"look": `{"x":"` + strings.Repeat("a", store.MaxLookBytes) + `"}`, "changedMs": 4000, "shared": true}); code != 400 {
		t.Errorf("an oversized look answered %d", code)
	}
}
