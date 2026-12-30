package store

import (
	"testing"
	"time"
)

func newFolderStore(t *testing.T) (*Store, Game) {
	t.Helper()
	s := openTestStore(t)
	for _, id := range []string{"p1", "p2"} {
		if err := s.UpsertPeer(Peer{ID: id, Name: id, Address: "127.0.0.1", Port: 1, Status: "online"}); err != nil {
			t.Fatal(err)
		}
	}
	g := Game{ID: "g", Name: "G", SavePath: t.TempDir(), ActiveBranch: "main"}
	if err := s.CreateGame(g); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGameRoot("g", "config", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"p1", "p2"} {
		for _, root := range []string{"", "config"} {
			if err := s.SetSyncStateForRoot("g", id, root, []string{"a"}, nil); err != nil {
				t.Fatal(err)
			}
			if err := s.SetAgreedHashForRoot("g", id, root, "agreed"); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.UpdateGamePeerLastSynced("g", id, "2026-01-01T00:00:00.000Z"); err != nil {
			t.Fatal(err)
		}
	}
	g, err := s.GetGame("g")
	if err != nil {
		t.Fatal(err)
	}
	return s, g
}

// What a location agreed goes with its folder: with every peer, and of no
// other location.
func TestNewFolderForgetsWhatTheOldOneAgreed(t *testing.T) {
	for _, tc := range []struct{ root, other string }{{"", "config"}, {"config", ""}} {
		s, g := newFolderStore(t)
		if err := s.RecordDeletedFiles("g", []DeletedFile{{Root: tc.root, Path: "x", Hash: "h", DeletedAtMs: 1}}); err != nil {
			t.Fatal(err)
		}
		var err error
		if tc.root == "" {
			g.SavePath = t.TempDir()
			err = s.UpdateGame(g)
		} else {
			err = s.AddGameRoot("g", tc.root, t.TempDir())
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"p1", "p2"} {
			files, _, _ := s.GetSyncStateForRoot("g", id, tc.root)
			if s.GetAgreedHashForRoot("g", id, tc.root) != "" || len(files) != 0 || s.HasSynced("g", id, tc.root) {
				t.Errorf("location %q still has something agreed with %s: %v", tc.root, id, files)
			}
			if !s.NewFolder("g", id, tc.root) || s.NewFolder("g", id, tc.other) {
				t.Errorf("location %q is not the one to settle with %s: %q", tc.root, id, s.NewFolders("g", id))
			}
			if s.GetAgreedHashForRoot("g", id, tc.other) != "agreed" || !s.HasSynced("g", id, tc.other) {
				t.Errorf("location %q lost what it agreed with %s, though its folder is the same", tc.other, id)
			}
		}
		if gone, _ := s.DeletedFiles("g", tc.root); len(gone) != 0 {
			t.Errorf("location %q: deletions of the old folder are still recorded: %v", tc.root, gone)
		}
		// Agreed on with one peer, it is settled with that one.
		if err := s.SetAgreedHashForRoot("g", "p1", tc.root, "new"); err != nil {
			t.Fatal(err)
		}
		if s.NewFolder("g", "p1", tc.root) || !s.NewFolder("g", "p2", tc.root) {
			t.Errorf("location %q: to settle with p1 %v and p2 %v, want p2 alone", tc.root, s.NewFolder("g", "p1", tc.root), s.NewFolder("g", "p2", tc.root))
		}
	}
}

func TestNewFolderWithTheSameSaveKeepsWhatWasAgreed(t *testing.T) {
	s, g := newFolderStore(t)
	g.SavePath = t.TempDir()
	if err := s.UpdateGameMoved(t.Context(), g); err != nil {
		t.Fatal(err)
	}
	if now, _ := s.GetGame("g"); now.SavePath != g.SavePath {
		t.Errorf("the folder is still %s", now.SavePath)
	}
	if s.GetAgreedHash("g", "p1") != "agreed" || s.NewFolder("g", "p1", "") || s.SaveFolderSince("g") != 0 {
		t.Error("a save that only moved starts over")
	}
}

// A location that had no folder before replaces nothing.
func TestNewFolderIsNotOneThatNeverHadAnother(t *testing.T) {
	s, _ := newFolderStore(t)
	if s.NewFolder("g", "p1", "config") || s.NewFolder("g", "p1", "") {
		t.Error("a first folder counts as another one")
	}
	// Taken away and given back, it is another, whatever it is.
	if err := s.RemoveGameRoot("g", "config"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGameRoot("g", "config", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if !s.NewFolder("g", "p1", "config") {
		t.Error("a location given back in another folder does not count as one")
	}
}

// A branch switch forgets what was agreed on both devices, so there is nothing
// left to keep a peer from: it has to be able to follow.
func TestNewFolderIsSettledByABranchSwitch(t *testing.T) {
	s, g := newFolderStore(t)
	g.SavePath = t.TempDir()
	if err := s.UpdateGame(g); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateBranch("g", "other"); err != nil {
		t.Fatal(err)
	}
	if err := s.SwitchActiveBranch("g", "other"); err != nil {
		t.Fatal(err)
	}
	if left := s.NewFolders("g", "p1"); len(left) != 0 {
		t.Errorf("still to settle after a branch switch: %q", left)
	}
}

// Tracked again after it was untracked, a game has nothing agreed here, while
// a peer that was off may still have its side. Tracked for the first time, it
// has nothing to settle.
func TestAGameTrackedAgainIsToBeSettled(t *testing.T) {
	s, g := newFolderStore(t)
	if s.NewFolder("g", "p1", "") {
		t.Error("a game tracked for the first time is to be settled")
	}
	for _, create := range []func(Game) error{
		s.CreateGame,
		func(g Game) error { _, err := s.CreateGameUnlessAliased(g); return err },
	} {
		if err := s.DeleteGame("g"); err != nil {
			t.Fatal(err)
		}
		if err := s.ForgetGameSyncState("g"); err != nil {
			t.Fatal(err)
		}
		if err := create(g); err != nil {
			t.Fatal(err)
		}
		if !s.NewFolder("g", "p1", "") {
			t.Error("a game tracked again is served as if nothing had happened")
		}
	}
}

// When a game last synced with each device outlives an untrack, for the folder
// it was in. It is all that does.
func TestWhenAGameLastSyncedOutlivesAnUntrack(t *testing.T) {
	again := func(s *Store, g Game) {
		t.Helper()
		if err := s.DeleteGame("g"); err != nil {
			t.Fatal(err)
		}
		if err := s.AddUntrackedTombstone("g", "G", g.SavePath); err != nil {
			t.Fatal(err)
		}
		if err := s.ForgetGameSyncState("g"); err != nil {
			t.Fatal(err)
		}
	}
	want := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()

	s, g := newFolderStore(t)
	again(s, g)
	if err := s.CreateGame(g); err != nil {
		t.Fatal(err)
	}
	if got := s.SyncedUntil("g", "p1"); got != want {
		t.Errorf("in the folder it had: last synced %d, want %d", got, want)
	}
	if s.HasSynced("g", "p1", "") || s.GetAgreedHash("g", "p1") != "" || s.SaveFolderSince("g") != 0 {
		t.Error("more than the time came back")
	}
	// A location named again may be in another folder than it was.
	if err := s.AddGameRoot("g", "config", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if !s.NewFolder("g", "p1", "config") {
		t.Error("a location of a game tracked again is served as if nothing had happened")
	}
	// Untracked again before it ever synced, the time is the one it had.
	again(s, g)
	if got := s.SyncedUntil("g", "p1"); got != want {
		t.Errorf("untracked twice: last synced %d, want %d", got, want)
	}
	// In another folder it says nothing: that save was not the one synced.
	g.SavePath = t.TempDir()
	if err := s.CreateGame(g); err != nil {
		t.Fatal(err)
	}
	if got := s.SyncedUntil("g", "p1"); got != 0 {
		t.Errorf("in another folder: last synced %d, want never", got)
	}
	if s.SaveFolderSince("g") == 0 || !s.NewFolder("g", "p1", "") {
		t.Error("tracked again in another folder, the game does not count as given one")
	}
}
