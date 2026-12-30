package store

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSyncList_WhichOneGivesWay(t *testing.T) {
	for _, tc := range []struct {
		name         string
		here, theirs SyncList
		want         bool
	}{
		{"changed there later", SyncList{"*.log", 100}, SyncList{"*.cfg", 200}, true},
		{"emptied there later", SyncList{"*.log", 100}, SyncList{"", 200}, true},
		{"changed there earlier", SyncList{"*.log", 200}, SyncList{"*.cfg", 100}, false},
		{"changed there since it is shared", SyncList{"*.log", 0}, SyncList{"", 100}, true},
		{"chosen again there", SyncList{"*.log", 100}, SyncList{"*.log", 200}, true},
		{"the same", SyncList{"*.log", 100}, SyncList{"*.log", 100}, false},
		{"none here, from before", SyncList{" \n", 0}, SyncList{"*.cfg", 0}, true},
		{"none there, from before", SyncList{"*.cfg", 0}, SyncList{"\n", 0}, false},
		{"two that differ, from before", SyncList{"*.cfg", 0}, SyncList{"*.log", 0}, false},
		{"not a time", SyncList{"", 0}, SyncList{"*.log", 1<<53 + 1}, false},
		{"before all time", SyncList{"", 0}, SyncList{"*.log", -1}, false},
		{"too long", SyncList{"", 0}, SyncList{strings.Repeat("a", MaxSyncList+1), 100}, false},
	} {
		if got := tc.here.GivesWayTo(tc.theirs); got != tc.want {
			t.Errorf("%s: gives way: %v, want %v", tc.name, got, tc.want)
		}
	}
	// Changed on two devices at the same moment: both pick the same one.
	a, b := SyncList{"*.log", 100}, SyncList{"*.cfg", 100}
	if a.GivesWayTo(b) == b.GivesWayTo(a) {
		t.Error("two lists of the same moment: both devices keep theirs, or swap them")
	}
}

func TestSyncList_ChangedHereIsTheLatest(t *testing.T) {
	before := time.Now().UnixMilli()
	if now := (SyncList{"*.log", 5}).Changed("*.cfg"); now.List != "*.cfg" || now.At < before || now.At > time.Now().UnixMilli() {
		t.Errorf("changed now: %+v", now)
	}
	// After one from a device whose clock is a year ahead.
	ahead := time.Now().AddDate(1, 0, 0).UnixMilli()
	if now := (SyncList{"*.log", ahead}).Changed(""); now.At <= ahead {
		t.Errorf("changed after one with a clock ahead: %+v, want later than %d", now, ahead)
	}
}

func TestReplaceSyncList(t *testing.T) {
	s := openTestStore(t)
	trackGames(t, s, "hades", "celeste")
	if err := s.SetLastManifestHash("hades", "old view"); err != nil {
		t.Fatal(err)
	}
	was, err := s.SyncListOf("hades")
	if err != nil || was != (SyncList{}) {
		t.Fatalf("a new game's list: %+v, %v", was, err)
	}
	first := SyncList{"*.log", 100}
	if ok, err := s.ReplaceSyncList("hades", was, first, "", "old view", "new view"); err != nil || !ok {
		t.Fatalf("replaced: %v, %v", ok, err)
	}
	g, _ := s.GetGame("hades")
	if now, _ := s.SyncListOf("hades"); now != first || g.SyncIgnore != "*.log" || g.LastManifestHash != "new view" {
		t.Errorf("the list is %+v, hash %q", now, g.LastManifestHash)
	}
	if got := s.FormerRules("hades"); !slices.Equal(got, []string{""}) {
		t.Errorf("former rules %q, want the empty ones", got)
	}

	// Another list has come since it was read.
	if ok, err := s.ReplaceSyncList("hades", was, SyncList{"*.tmp", 300}, "", "new view", "x"); err != nil || ok {
		t.Errorf("one read before the last change was replaced: %v, %v", ok, err)
	}
	// The same text, chosen again elsewhere: only later.
	if ok, err := s.ReplaceSyncList("hades", first, SyncList{"*.log", 200}, "*.log", "new view", "new view"); err != nil || !ok {
		t.Fatalf("stamped: %v, %v", ok, err)
	}
	if got := s.FormerRules("hades"); len(got) != 1 {
		t.Errorf("former rules %q after a list that stayed the same", got)
	}
	// A snapshot was recorded meanwhile, under the old list: nothing is known
	// of the save under the new one.
	if err := s.SetLastManifestHash("hades", "another"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ReplaceSyncList("hades", SyncList{"*.log", 200}, SyncList{"", 400}, "*.log", "new view", "x"); err != nil || !ok {
		t.Fatalf("replaced: %v, %v", ok, err)
	}
	if g, _ := s.GetGame("hades"); g.LastManifestHash != "" {
		t.Errorf("hash %q, want none", g.LastManifestHash)
	}

	if _, err := s.ReplaceSyncList("hades", SyncList{"", 400}, SyncList{strings.Repeat("a", MaxSyncList+1), 500}, "", "", ""); !errors.Is(err, ErrSyncListTooLong) {
		t.Errorf("a list past the limit: %v", err)
	}
	if now, _ := s.SyncListOf("celeste"); now != (SyncList{}) {
		t.Errorf("another game's list became %+v", now)
	}
	if _, err := s.SyncListOf("nothing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a game that is not tracked: %v", err)
	}
}

// What is written of a game elsewhere was read a moment before, and must not
// bring back the list as it was then.
func TestUpdateGame_LeavesTheSyncListAlone(t *testing.T) {
	s := openTestStore(t)
	trackGames(t, s, "hades")
	read, err := s.GetGame("hades")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ReplaceSyncList("hades", SyncList{}, SyncList{"*.log", 100}, "", "", ""); err != nil || !ok {
		t.Fatal(ok, err)
	}
	read.CoverURL = "cover"
	if err := s.UpdateGame(read); err != nil {
		t.Fatal(err)
	}
	if now, _ := s.SyncListOf("hades"); now != (SyncList{"*.log", 100}) {
		t.Errorf("the list became %+v", now)
	}
}

// Tracked again, a game takes the list the other devices have, whichever is
// the later.
func TestUntrackedGame_ForgetsWhenItsListChanged(t *testing.T) {
	s := openTestStore(t)
	trackGames(t, s, "hades")
	if ok, err := s.ReplaceSyncList("hades", SyncList{}, SyncList{"*.log", 100}, "", "", ""); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := s.DeleteGame("hades"); err != nil {
		t.Fatal(err)
	}
	trackGames(t, s, "hades")
	if now, _ := s.SyncListOf("hades"); now != (SyncList{}) {
		t.Errorf("tracked again, its list is %+v", now)
	}
}
