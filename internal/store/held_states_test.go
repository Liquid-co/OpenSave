package store

import (
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
)

type heldFixture struct {
	*testing.T
	s *Store
}

func newHeldFixture(t *testing.T) heldFixture {
	f := heldFixture{t, openTestStore(t)}
	if err := f.s.CreateGame(Game{ID: "g", Name: "G", SavePath: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f heldFixture) hold(hashes ...string) {
	f.Helper()
	for _, h := range hashes {
		if err := f.s.NoteHeld("g", "", h); err != nil {
			f.Fatal(err)
		}
	}
}

func (f heldFixture) agree(h string) {
	f.Helper()
	if err := f.s.SetAgreedHash("g", "p", h); err != nil {
		f.Fatal(err)
	}
}

func TestAgreementWith(t *testing.T) {
	f := newHeldFixture(t)
	want := func(when, hash string, count int64, since ...string) {
		t.Helper()
		if a := f.s.AgreementWith("g", "p", ""); a.Hash != hash || a.Count != count || !slices.Equal(a.Since, since) {
			t.Errorf("%s: agreed %d times, on %q, and held %q since; want %d, %q, %q", when, a.Count, a.Hash, a.Since, count, hash, since)
		}
	}
	f.hold("x0", "x1", "x1", "x2")
	want("nothing agreed", "", 0)
	f.agree("x1")
	want("on x1, now at x2", "x1", 1, "x2")
	f.hold("x1", "x3")
	want("back at x1, and gone on", "x1", 1, "x2", "x1", "x3")
	f.agree("x1")
	want("seen the same at x1 again", "x1", 1, "x3")
	f.agree("elsewhere")
	want("on a state never noted here", "elsewhere", 2)
	f.hold("x4")
	want("and gone on from it", "elsewhere", 2, "x4")

	// Written by a version that keeps no order: it says nothing.
	if _, err := f.s.db.Exec(`UPDATE game_peer_sync_state SET agreed_hash = 'x2'`); err != nil {
		t.Fatal(err)
	}
	want("by a version from before", "x2", 0)
	f.agree("x4")
	f.hold("x5")
	want("agreed again", "x4", 3, "x5")

	if err := f.s.CreateBranch("g", "other"); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SwitchActiveBranch("g", "other"); err != nil {
		t.Fatal(err)
	}
	f.agree("y")
	want("on another branch", "y", 1)
}

// A peer asks while the two are agreeing on another state. It is told one of the
// two agreements, whole: without the states held since, it could not tell that
// the save here carries on from its own.
func TestAgreementWith_WhileAgreeing(t *testing.T) {
	rootAt := func(s *Store) int64 { at, _ := s.GameRootsMappedSince("g"); return at["config"] }
	ways := map[string]struct {
		root  string
		agree func(s *Store, hash string) error
	}{
		"the main folder":   {"", func(s *Store, h string) error { return s.SetAgreedHash("g", "p", h) }},
		"another location":  {"config", func(s *Store, h string) error { return s.SetAgreedHashForRoot("g", "p", "config", h) }},
		"a state both held": {"", func(s *Store, h string) error { return s.StartFrom("g", "p", "", h) }},
		"a comparison": {"config", func(s *Store, h string) error {
			ok, err := s.CommitRefreshedRootLineage("g", "p", "config", rootAt(s), nil, nil, h)
			if err == nil && !ok {
				err = fmt.Errorf("not recorded")
			}
			return err
		}},
		"a choice": {"config", func(s *Store, h string) error {
			return s.SetResolvedRootSyncState("g", "p", "config", h, nil, nil)
		}},
	}
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			f := newHeldFixture(t)
			if err := f.s.AddGameRoot("g", "config", t.TempDir()); err != nil {
				t.Fatal(err)
			}
			for _, h := range []string{"one", "two", "played on"} {
				if err := f.s.NoteHeld("g", way.root, h); err != nil {
					t.Fatal(err)
				}
			}
			if err := way.agree(f.s, "one"); err != nil {
				t.Fatal(err)
			}
			var over atomic.Bool
			asked := make(chan string)
			go func() {
				wrong := ""
				for !over.Load() {
					if a := f.s.AgreementWith("g", "p", way.root); a.Count == 0 || len(a.Since) == 0 || a.Since[len(a.Since)-1] != "played on" {
						wrong = fmt.Sprintf("agreed %d times, on %q, and held %q since", a.Count, a.Hash, a.Since)
					}
				}
				asked <- wrong
			}()
			for i := range 200 {
				if err := way.agree(f.s, []string{"two", "one"}[i%2]); err != nil {
					t.Error(err)
					break
				}
			}
			over.Store(true)
			if wrong := <-asked; wrong != "" {
				t.Errorf("a peer that asks in between is told: %s", wrong)
			}
		})
	}
}

// Two devices' records of what they last agreed on can differ, and the later
// one holds. The states alone don't tell which that is: a device goes back to
// one it has been at.
func TestAgreementAsOf(t *testing.T) {
	f := newHeldFixture(t)
	want := func(when string, theirs Agreement, hash string, later bool, since ...string) {
		t.Helper()
		if a, l := f.s.AgreementAsOf("g", "p", "", theirs); a.Hash != hash || l != later || !slices.Equal(a.Since, since) {
			t.Errorf("%s: %q (later: %v), and held %q since; want %q (%v), %q", when, a.Hash, l, a.Since, hash, later, since)
		}
	}
	f.hold("x1")
	want("nothing agreed here, and no other device decides that", Agreement{Hash: "x1", Count: 4}, "", false)
	f.agree("x1")
	f.hold("x2")
	f.agree("x2")
	f.hold("x1") // put back
	want("theirs is from before", Agreement{Hash: "x1", Count: 1}, "x2", false, "x1")
	want("theirs is from after", Agreement{Hash: "x1", Count: 3}, "x1", true)
	want("as many, and the peer held ours before its own", Agreement{Hash: "x1", Count: 2, Since: []string{"x3"}}, "x1", true)
	want("as many, and the peer is at its own", Agreement{Hash: "x1", Count: 2}, "x1", true)
	want("as many, and the peer has held ours since", Agreement{Hash: "x1", Count: 2, Since: []string{"x2", "x3"}}, "x2", false, "x1")
	want("as many, and the peer has held more than it tells", Agreement{Hash: "x1", Count: 2, Since: slices.Repeat([]string{"y", "z"}, sinceSent/2)}, "x2", false, "x1")
	f.hold("x3")
	want("theirs is from after, and gone on", Agreement{Hash: "x1", Count: 3}, "x1", true, "x3")
	want("theirs is of a state never held here", Agreement{Hash: "never", Count: 9}, "x2", false, "x1", "x3")
	want("as many, of a state never held here", Agreement{Hash: "never", Count: 2}, "x2", false, "x1", "x3")
	want("the peer keeps no count", Agreement{Hash: "x1"}, "x2", false, "x1", "x3")
	want("the same, reached there in more steps", Agreement{Hash: "x2", Count: 7}, "x2", false, "x1", "x3")
	if a := f.s.AgreementWith("g", "p", ""); a.Count != 7 {
		t.Errorf("counted %d, want the peer's 7", a.Count)
	}
}

func TestHeldStates_AreBounded(t *testing.T) {
	s := openTestStore(t)
	if err := s.CreateGame(Game{ID: "g", Name: "G", SavePath: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < heldStatesKept+50; i++ {
		if err := s.NoteHeld("g", "", string(rune('a'+i%26))+string(rune('a'+i/26))); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := s.db.Get(&n, `SELECT COUNT(*) FROM held_states`); err != nil || n != heldStatesKept {
		t.Errorf("%d states kept (%v), want %d", n, err, heldStatesKept)
	}
}
