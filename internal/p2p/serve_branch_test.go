package p2p

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/opensave/opensave/internal/store"
)

// A peer asks for a save while its branch is being switched: it is answered
// once the switch is done, with that branch's save under that branch's name.
// Under the name of the one before, the asker put a whole save into a branch
// that was started empty.
func TestManifest_NamesTheBranchItIsOf(t *testing.T) {
	for name, ask := range map[string]func(e *Engine) (branch string, files int, since *int64){
		"on the network": func(e *Engine) (string, int, *int64) {
			w := httptest.NewRecorder()
			r := chi.NewRouter()
			r.Get("/m/{gameId}", e.handleManifest)
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/m/elden-ring?name=Elden+Ring", nil))
			return readManifestAnswer(t, w.Body.Bytes())
		},
		"over the relay": func(e *Engine) (string, int, *int64) {
			_, answer := (&WanClient{engine: e}).serveManifest("/m/elden-ring?name=Elden+Ring", nil, "peer")
			b, err := json.Marshal(answer)
			if err != nil {
				t.Error(err)
			}
			return readManifestAnswer(t, b)
		},
	} {
		t.Run(name, func(t *testing.T) {
			old, s := newMatchTestEngine(t)
			e := New(s, old.Snapshots, func(string, string) {})
			save := t.TempDir()
			if err := s.CreateGame(store.Game{ID: "elden-ring", Name: "Elden Ring", SavePath: save}); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(save, "slot1.sav"), []byte("old"), 0o666); err != nil {
				t.Fatal(err)
			}
			if _, err := e.Snapshots.CreateBranch("elden-ring", "fresh", false); err != nil {
				t.Fatal(err)
			}

			writing := e.Sync.Writing("elden-ring")
			type answer struct {
				branch string
				files  int
				since  *int64
			}
			got := make(chan answer, 1)
			go func() {
				b, n, since := ask(e)
				got <- answer{b, n, since}
			}()
			time.Sleep(200 * time.Millisecond) // it has the game, and waits for the save
			if _, err := e.Sync.SwitchBranch("elden-ring", "fresh"); err != nil {
				t.Fatal(err)
			}
			writing()

			a := <-got
			if a.branch != "fresh" || a.files != 0 {
				t.Errorf("answered with %d file(s) of branch %q, want none of fresh", a.files, a.branch)
			}
			if a.since == nil || *a.since != s.BranchSince("elden-ring", "fresh") {
				t.Errorf("switched at %v, want %d", a.since, s.BranchSince("elden-ring", "fresh"))
			}
		})
	}
}

func readManifestAnswer(t *testing.T, b []byte) (string, int, *int64) {
	var resp struct {
		ActiveBranch string `json:"activeBranch"`
		BranchSince  *int64 `json:"branchSince"`
		Manifest     struct {
			Files map[string]any `json:"files"`
		} `json:"manifest"`
	}
	if err := json.Unmarshal(b, &resp); err != nil {
		t.Errorf("%v: %s", err, b)
	}
	return resp.ActiveBranch, len(resp.Manifest.Files), resp.BranchSince
}
