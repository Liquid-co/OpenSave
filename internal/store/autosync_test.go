package store

import (
	"math"
	"testing"
	"time"
)

func autoSyncOf(t *testing.T, s *Store, id string) AutoSync {
	t.Helper()
	g, err := s.GetGame(id)
	if err != nil {
		t.Fatal(err)
	}
	return AutoSync{On: g.AutoSync, At: g.AutoSyncAt}
}

// gameWithAutoSync is a game whose switch is as given, as if taken from
// another device or left by an earlier version.
func gameWithAutoSync(t *testing.T, s *Store, id string, now AutoSync) {
	t.Helper()
	trackGames(t, s, id)
	if _, err := s.db.Exec(`UPDATE games SET auto_sync = ?, auto_sync_at = ? WHERE id = ?`, now.On, now.At, id); err != nil {
		t.Fatal(err)
	}
}

func TestSetAutoSync_IsTheLatestChoice(t *testing.T) {
	s := openTestStore(t)
	before := time.Now().UnixMilli()
	gameWithAutoSync(t, s, "hades", AutoSync{On: true})
	if err := s.SetAutoSync("hades", false); err != nil {
		t.Fatal(err)
	}
	first := autoSyncOf(t, s, "hades")
	if first.On || first.At < before || first.At > time.Now().UnixMilli() {
		t.Fatalf("after turning it off: %+v, want off as of now", first)
	}

	// Another device's clock is a year ahead, and its choice was taken here.
	ahead := time.Now().AddDate(1, 0, 0).UnixMilli()
	gameWithAutoSync(t, s, "hades", AutoSync{On: false, At: ahead})
	if err := s.SetAutoSync("hades", true); err != nil {
		t.Fatal(err)
	}
	if now := autoSyncOf(t, s, "hades"); !now.On || now.At <= ahead {
		t.Errorf("chosen here after one with a clock ahead: %+v, want on and later than %d", now, ahead)
	}

	if err := s.SetAutoSync("nothing", true); err != ErrNotFound {
		t.Errorf("a game that is not tracked: %v, want ErrNotFound", err)
	}
}

func TestTakeAutoSync(t *testing.T) {
	for _, tc := range []struct {
		name         string
		here, theirs AutoSync
		want         AutoSync
		changed      bool
	}{
		{"turned off there later", AutoSync{true, 100}, AutoSync{false, 200}, AutoSync{false, 200}, true},
		{"turned on there later", AutoSync{false, 100}, AutoSync{true, 200}, AutoSync{true, 200}, true},
		{"turned off there earlier", AutoSync{true, 200}, AutoSync{false, 100}, AutoSync{true, 200}, false},
		{"turned on there earlier", AutoSync{false, 200}, AutoSync{true, 100}, AutoSync{false, 200}, false},
		{"off there from before it was shared", AutoSync{true, 0}, AutoSync{false, 0}, AutoSync{false, 0}, true},
		{"off here from before it was shared", AutoSync{false, 0}, AutoSync{true, 0}, AutoSync{false, 0}, false},
		{"both chosen at the same time", AutoSync{true, 100}, AutoSync{false, 100}, AutoSync{false, 100}, true},
		{"the same, chosen again there", AutoSync{false, 100}, AutoSync{false, 200}, AutoSync{false, 200}, false},
		{"the same, chosen again here", AutoSync{false, 200}, AutoSync{false, 100}, AutoSync{false, 200}, false},
		{"not a time", AutoSync{true, 100}, AutoSync{false, math.MaxInt64}, AutoSync{true, 100}, false},
		{"before all time", AutoSync{true, 0}, AutoSync{false, -1}, AutoSync{true, 0}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openTestStore(t)
			gameWithAutoSync(t, s, "hades", tc.here)
			gameWithAutoSync(t, s, "celeste", AutoSync{true, 0})
			changed, err := s.TakeAutoSync("hades", tc.theirs)
			if err != nil {
				t.Fatal(err)
			}
			if got := autoSyncOf(t, s, "hades"); got != tc.want || changed != tc.changed {
				t.Errorf("here %+v, there %+v: now %+v, changed %v; want %+v, changed %v",
					tc.here, tc.theirs, got, changed, tc.want, tc.changed)
			}
			if other := autoSyncOf(t, s, "celeste"); other != (AutoSync{true, 0}) {
				t.Errorf("another game's switch changed with it: %+v", other)
			}
			// Asked again, there is nothing left to follow: two devices that
			// have told each other agree.
			if changed, err := s.TakeAutoSync("hades", tc.theirs); err != nil || changed {
				t.Errorf("the second time: changed %v, %v", changed, err)
			}
		})
	}
	s := openTestStore(t)
	if changed, err := s.TakeAutoSync("nothing", AutoSync{false, 5}); err != nil || changed {
		t.Errorf("a game that is not tracked: changed %v, %v; want neither", changed, err)
	}
}

// Whatever two devices start with, telling each other once leaves both the
// same, whichever tells first.
func TestTakeAutoSync_BothEndUpTheSame(t *testing.T) {
	states := []AutoSync{{true, 0}, {false, 0}, {true, 100}, {false, 100}, {true, 200}, {false, 200}}
	for _, one := range states {
		for _, two := range states {
			a, b := openTestStore(t), openTestStore(t)
			gameWithAutoSync(t, a, "hades", one)
			gameWithAutoSync(t, b, "hades", two)
			if _, err := b.TakeAutoSync("hades", autoSyncOf(t, a, "hades")); err != nil {
				t.Fatal(err)
			}
			if _, err := a.TakeAutoSync("hades", autoSyncOf(t, b, "hades")); err != nil {
				t.Fatal(err)
			}
			if x, y := autoSyncOf(t, a, "hades"), autoSyncOf(t, b, "hades"); x != y {
				t.Errorf("from %+v and %+v: %+v and %+v", one, two, x, y)
			}
		}
	}
}

// A game read, changed and written back while another device turns its switch
// off keeps the switch off: written with the rest, it came back on, as a
// choice nobody made.
func TestUpdateGame_LeavesTheSwitchAlone(t *testing.T) {
	s := openTestStore(t)
	gameWithAutoSync(t, s, "hades", AutoSync{true, 100})
	read, err := s.GetGame("hades")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeAutoSync("hades", AutoSync{false, 200}); err != nil {
		t.Fatal(err)
	}
	read.CoverURL = "cover.png"
	if err := s.UpdateGame(read); err != nil {
		t.Fatal(err)
	}
	if now := autoSyncOf(t, s, "hades"); now != (AutoSync{false, 200}) {
		t.Errorf("the switch after an ordinary update: %+v, want it still off", now)
	}
	if g, _ := s.GetGame("hades"); g.CoverURL != "cover.png" {
		t.Error("the update itself was lost")
	}
}
