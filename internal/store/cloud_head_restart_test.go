package store

import (
	"slices"
	"testing"
)

// Which save a game is at is said of the folders it is in. Any of them
// changed, and nothing is known until the next snapshot.
func TestCloudHeadStartsAgainWhenAFolderChanges(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(s *Store, g Game) error
		goes   bool
	}{
		{"the main folder", func(s *Store, g Game) error { g.SavePath = t.TempDir(); return s.UpdateGame(g) }, true},
		{"a location added", func(s *Store, g Game) error { return s.AddGameRoot(g.ID, "mods", t.TempDir()) }, true},
		{"a location given another folder", func(s *Store, g Game) error { return s.AddGameRoot(g.ID, "config", t.TempDir()) }, true},
		{"a location removed", func(s *Store, g Game) error { return s.RemoveGameRoot(g.ID, "config") }, true},
		{"the same folder saved again", func(s *Store, g Game) error {
			paths, err := s.GameRootPaths(g.ID)
			if err != nil {
				return err
			}
			return s.AddGameRoot(g.ID, "config", paths["config"])
		}, false},
		{"anything else about the game", func(s *Store, g Game) error { g.Name = "Renamed"; return s.UpdateGame(g) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openTestStore(t)
			g := Game{ID: "g", Name: "G", SavePath: t.TempDir(), ActiveBranch: "main"}
			if err := s.CreateGame(g); err != nil {
				t.Fatal(err)
			}
			if err := s.AddGameRoot("g", "config", t.TempDir()); err != nil {
				t.Fatal(err)
			}
			g, err := s.GetGame("g")
			if err != nil {
				t.Fatal(err)
			}
			was := CloudHead{GameID: "g", Snapshot: "snap_2", Since: "2026-01-01T00:00:00.000Z", File: "f.zip",
				Chain: []string{"snap_1", "snap_2"}, Published: "snap_2", Dismissed: "snap_0", PutBack: true}
			if err := s.SetCloudHead(was); err != nil {
				t.Fatal(err)
			}
			if err := tc.change(s, g); err != nil {
				t.Fatal(err)
			}
			rec, ok, err := s.GetCloudHead("g")
			if err != nil || !ok {
				t.Fatalf("record = %v, %v", ok, err)
			}
			if !tc.goes {
				if rec.Snapshot != was.Snapshot || len(rec.Chain) != 2 || !rec.PutBack {
					t.Errorf("record = %+v, though no folder changed", rec)
				}
				return
			}
			if rec.Snapshot != "" || len(rec.Chain) != 0 || rec.PutBack || rec.Since <= was.Since {
				t.Errorf("record = %+v, want none as of now", rec)
			}
			if rec.Published != was.Published || rec.Dismissed != was.Dismissed {
				t.Errorf("what was announced and turned down went with it: %+v", rec)
			}
		})
	}
}

// A record is read, changed and written back, by snapshots and uploads that
// finish in the background. One read before the folder changed and written
// after would bring back what the change made the game forget.
func TestCloudHeadReadBeforeAFolderChangeIsNotWrittenAfterIt(t *testing.T) {
	s := openTestStore(t)
	if err := s.CreateGame(Game{ID: "g", Name: "G", SavePath: t.TempDir(), ActiveBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCloudHead(CloudHead{GameID: "g", Snapshot: "snap_2", Since: "2026-01-01T00:00:00.000Z",
		Chain: []string{"snap_1", "snap_2"}}); err != nil {
		t.Fatal(err)
	}
	read := func() CloudHead {
		t.Helper()
		rec, ok, err := s.GetCloudHead("g")
		if err != nil || !ok {
			t.Fatalf("record = %v, %v", ok, err)
		}
		return rec
	}

	before := read()
	if err := s.AddGameRoot("g", "mods", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	before.Published = "snap_2"
	if err := s.SetCloudHead(before); err != nil {
		t.Fatal(err)
	}
	after := read()
	if after.Snapshot != "" || len(after.Chain) != 0 {
		t.Errorf("record = %+v, though the folders it was of have changed", after)
	}

	// Read since, it is written as ever, one change after another.
	after.Snapshot, after.Since, after.Chain = "snap_3", "2026-01-02T00:00:00.000Z", []string{"snap_3"}
	if err := s.SetCloudHead(after); err != nil {
		t.Fatal(err)
	}
	next := read()
	next.Published = "snap_3"
	if err := s.SetCloudHead(next); err != nil {
		t.Fatal(err)
	}
	if rec := read(); rec.Snapshot != "snap_3" || rec.Published != "snap_3" || !slices.Equal(rec.Chain, []string{"snap_3"}) {
		t.Errorf("record = %+v, want snap_3 announced", rec)
	}
}
