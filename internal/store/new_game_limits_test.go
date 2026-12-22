package store

import "testing"

// How many snapshots a new game keeps is a setting, and holds for every way a
// game comes to be tracked. 0 there keeps them all: it was read as nothing
// set, and a game tracked by somebody who had asked to keep everything kept
// the newest 20.
func TestNewGamesKeepTheSnapshotsSettingsSay(t *testing.T) {
	for _, tc := range []struct {
		name              string
		auto, manual      int // in the settings
		game              Game
		wantAuto, wantMan int
	}{
		{"the numbers set", 7, 3, Game{}, 7, 3},
		{"everything", 0, 0, Game{}, 0, 0},
		{"a game that says its own", 7, 3, Game{MaxSnapshots: 5, MaxManualSnapshots: 2}, 5, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openTestStore(t)
			if err := s.EnsureDefaultSettings(t.TempDir(), t.TempDir()); err != nil {
				t.Fatal(err)
			}
			settings, err := s.GetSettings()
			if err != nil {
				t.Fatal(err)
			}
			settings.DefaultMaxSnapshots, settings.DefaultMaxManualSnapshots = tc.auto, tc.manual
			if err := s.UpdateSettings(settings); err != nil {
				t.Fatal(err)
			}

			tracked, arrived := tc.game, tc.game
			tracked.ID, tracked.Name, tracked.SavePath = "tracked", "Tracked", t.TempDir()
			arrived.ID, arrived.Name, arrived.SavePath = "arrived", "Arrived", t.TempDir()
			if err := s.CreateGame(tracked); err != nil {
				t.Fatal(err)
			}
			if _, err := s.CreateGameUnlessAliased(arrived); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"tracked", "arrived"} {
				g, err := s.GetGame(id)
				if err != nil {
					t.Fatal(err)
				}
				if g.MaxSnapshots != tc.wantAuto || g.MaxManualSnapshots != tc.wantMan {
					t.Errorf("%s: keeps %d automatic and %d manual, want %d and %d",
						id, g.MaxSnapshots, g.MaxManualSnapshots, tc.wantAuto, tc.wantMan)
				}
			}
		})
	}
}
