package store

import (
	"path/filepath"
	"testing"
)

// Which of the saves held is a later one than the one put back.
func TestPutBackAt(t *testing.T) {
	for _, tc := range []struct {
		name string
		held []string
		at   string
		late []string // held after it, so to be taken from the other device
		not  []string
	}{
		{"the last one held", []string{"one", "two"}, "two", nil, []string{"one", "two"}},
		{"one from before it", []string{"one", "two", "three"}, "two", []string{"three"}, []string{"one", "two", "never here"}},
		{"held twice", []string{"two", "one", "two"}, "two", nil, []string{"one"}},
		{"not known, so from before all", []string{"one", "two"}, "old", []string{"one", "two"}, []string{"old", "never here"}},
		{"nothing known", nil, "old", nil, []string{"old", "never here"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHeldFixture(t)
			if err := f.s.UpsertPeer(Peer{ID: "p", Name: "P"}); err != nil {
				t.Fatal(err)
			}
			f.hold(tc.held...)
			upTo, err := f.s.PuttingBack("g")
			if err != nil {
				t.Fatal(err)
			}
			if !f.s.WithheldPutBack("g", "p") {
				t.Error("given to the other device while it is being put in place")
			}
			f.hold(tc.at) // read once it is in place
			if err := f.s.PutBackAt("g", "", tc.at, upTo); err != nil {
				t.Fatal(err)
			}
			if got := f.s.WithheldPutBack("g", "p"); got != (len(tc.late) > 0) {
				t.Errorf("withheld from the other device: %v", got)
			}
			for _, hash := range tc.late {
				if at, after := f.s.HeldAfterPutBack("g", "p", "", hash); !after || at != tc.at {
					t.Errorf("%q does not read as held after %q", hash, tc.at)
				}
			}
			if _, after := f.s.HeldAfterPutBack("g", "p", "", tc.not...); after {
				t.Errorf("one of %q reads as held after %q", tc.not, tc.at)
			}
		})
	}
}

// Files of a save put back that are to come from the other devices: each is
// given the save once it has been synced with, and a note that says which save
// was put back is not written over.
func TestAwaitPutBack(t *testing.T) {
	f := newHeldFixture(t)
	for _, id := range []string{"p", "q", "elsewhere"} {
		if err := f.s.UpsertPeer(Peer{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"p", "q"} {
		if err := f.s.SetSyncState("g", id, []string{"a"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.s.SetSyncStateForRoot("g", "p", "config", []string{"c"}, nil); err != nil {
		t.Fatal(err)
	}
	f.hold("one", "two")
	upTo, err := f.s.PuttingBack("g")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.PutBackAt("g", "", "one", upTo); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{"", "config"} {
		if err := f.s.AwaitPutBack("g", root); err != nil {
			t.Fatal(err)
		}
	}
	if at, after := f.s.HeldAfterPutBack("g", "p", "", "two"); at != "one" || !after {
		t.Errorf("the save put back is %q (%v), want one", at, after)
	}
	given := func(main, config bool) {
		t.Helper()
		if m, c := f.s.PutBackGiven("g", ""), f.s.PutBackGiven("g", "config"); m != main || c != config {
			t.Errorf("given: %v in the main folder, %v in the other; want %v, %v", m, c, main, config)
		}
	}
	given(false, false)
	if !f.s.PutBackGiven("g", "nobody else has it") {
		t.Error("a location that no other device has is waited for")
	}
	f.s.SettleNewFolder("g", "q", "")
	if f.s.WithheldPutBack("g", "q") {
		t.Error("withheld over a location that device does not sync")
	}
	given(true, false) // that device has nothing of the other one to give
	f.s.SettleNewFolder("g", "p", "")
	if !f.s.WithheldPutBack("g", "p") {
		t.Error("given to a device whose other location is still to be synced")
	}
	f.s.SettleNewFolder("g", "p", "config")
	given(true, true)
}

// A save being put back as OpenSave is updated to a version that notes for each
// device whether it was synced with since.
func TestAwaitPutBack_FromBeforeThereWereNotes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opensave.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range []string{"fetching", "asked"} {
		if err := s.CreateGame(Game{ID: g, Name: g, SavePath: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"p", "q"} {
		if err := s.UpsertPeer(Peer{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetSyncStateForRoot("fetching", "q", "config", []string{"c"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeletionHold("fetching", HoldFetching, 1, map[string][]string{"": {"a"}, "config": {"c"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeletionHold("asked", HoldAsking, 1, map[string][]string{"": {"a"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM schema_migrations WHERE name = '0060_put_back_awaited.sql'`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.SettleNewFolder("fetching", "p", "")
	s.SettleNewFolder("fetching", "q", "")
	for _, tc := range []struct {
		game, peer string
		want       bool
	}{{"fetching", "p", false}, {"fetching", "q", true}, {"asked", "p", false}} {
		if got := s.WithheldPutBack(tc.game, tc.peer); got != tc.want {
			t.Errorf("%s withheld from %s: %v", tc.game, tc.peer, got)
		}
	}
	s.SettleNewFolder("fetching", "q", "config")
	if s.WithheldPutBack("fetching", "q") {
		t.Error("withheld after everything was synced")
	}
}
