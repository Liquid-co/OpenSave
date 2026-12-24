package e2e

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/opensave/opensave/testutil"
)

// The list of files that shouldn't sync is changed while the other device is
// away. What was played meanwhile is still progress the other has not seen:
// changing the list must not make it look like a save both have agreed on.
// The first list, and one after another.
func TestExcluding_WhileTheOtherDeviceIsAway(t *testing.T) {
	excludingApart(t, "", "settings.ini")
	excludingApart(t, "logs/", "logs/\nsettings.ini")
}

func excludingApart(t *testing.T, before, after string) {
	const was, here2, away2 = "shared", "played on here", "played on there"
	for name, c := range map[string]struct {
		here, away string // what each is played to, if at all
		want       string // what both hold in the end; "" = somebody is asked
	}{
		"played here":    {here2, "", here2},
		"played there":   {"", away2, away2},
		"played on both": {here2, away2, ""},
		"not played":     {"", "", was},
	} {
		t.Run(name+", before: "+before, func(t *testing.T) {
			all, gameID := manyDevices(t, "ExcludeApart", 2)
			here, away := all[0], all[1]
			here.WriteSave("logs/here.log", "a log")
			here.WriteSave("settings.ini", "graphics")
			if !testutil.WaitFor(30*time.Second, func() bool { return away.ReadSave("settings.ini") == "graphics" }) {
				t.Fatal("setup: the settings file did not arrive")
			}
			if before != "" {
				here.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{"syncIgnore": before}, nil)
				syncTo(here, gameID, away.NodeID())
			}
			testutil.SettleSync(t, gameID, all...)

			away.API(http.MethodPost, "/api/sync/pause", map[string]any{"untilRestart": true}, nil)
			for d, save := range map[*testutil.TestDaemon]string{here: c.here, away: c.away} {
				if save != "" {
					playedTo(t, d, gameID, save)
				}
			}
			here.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{"syncIgnore": after}, nil)
			away.API(http.MethodPost, "/api/sync/resume", nil, nil)
			syncTo(here, gameID, away.NodeID())
			testutil.SettleSync(t, gameID, all...)

			asked := hasConflict(here, gameID) || hasConflict(away, gameID)
			a, b := here.ReadSave("slot1.sav"), away.ReadSave("slot1.sav")
			if c.want == "" {
				if !asked || a != c.here || b != c.away {
					t.Errorf("both played: the saves are %q and %q, asked: %v; want each its own, and a question", a, b, asked)
				}
				return
			}
			if asked || a != c.want || b != c.want {
				t.Errorf("the saves are %q and %q, asked: %v; want %q on both", a, b, asked, c.want)
			}
		})
	}
}

// A question over a file is over as soon as neither device syncs it, on both.
func TestExcluding_EndsTheQuestionAboutThatFile(t *testing.T) {
	all, gameID := manyDevices(t, "ExcludeEnds", 2)
	for i, d := range all {
		d.API(http.MethodPost, "/api/sync/pause", map[string]any{"untilRestart": true}, nil)
		d.WriteSave("pc.cfg", []string{"one", "another"}[i])
	}
	time.Sleep(syncSettleWindow)
	for _, d := range all {
		d.API(http.MethodPost, "/api/sync/resume", nil, nil)
	}
	syncTo(all[0], gameID, all[1].NodeID())
	if !hasConflict(all[0], gameID) && !hasConflict(all[1], gameID) {
		t.Fatal("setup: nobody is asked about the two versions")
	}
	for _, d := range all {
		d.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{"syncIgnore": "*.cfg"}, nil)
	}
	if !testutil.WaitFor(10*time.Second, func() bool { return !hasConflict(all[0], gameID) && !hasConflict(all[1], gameID) }) {
		t.Errorf("still asked: %v, %v", hasConflict(all[0], gameID), hasConflict(all[1], gameID))
	}
	if a, b := all[0].ReadSave("pc.cfg"), all[1].ReadSave("pc.cfg"); a != "one" || b != "another" {
		t.Errorf("the files left out are %q and %q; want each its own", a, b)
	}
}

// A file taken off the list again was never agreed on. The device that has it
// is asked about it if the other has another one, and gives it where there is
// none.
func TestExcluding_AFileThatSyncsAgain(t *testing.T) {
	for name, theirs := range map[string]string{"the other has its own": "theirs", "the other has none": ""} {
		t.Run(name, func(t *testing.T) {
			all, gameID := manyDevices(t, "ExcludeBack", 2)
			here, there := all[0], all[1]
			for _, d := range all {
				d.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{"syncIgnore": "*.cfg"}, nil)
			}
			here.WriteSave("pc.cfg", "ours")
			if theirs != "" {
				there.WriteSave("pc.cfg", theirs)
			}
			playedTo(t, here, gameID, "day 2")
			if !testutil.WaitFor(30*time.Second, func() bool { return there.ReadSave("slot1.sav") == "day 2" }) {
				t.Fatal("setup: the save did not arrive")
			}
			testutil.SettleSync(t, gameID, all...)
			if got := there.ReadSave("pc.cfg"); got != theirs {
				t.Fatalf("setup: the other device's file is %q, want %q", got, theirs)
			}

			for _, d := range all {
				d.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{"syncIgnore": ""}, nil)
			}
			if theirs == "" {
				if !testutil.WaitFor(15*time.Second, func() bool { return there.ReadSave("pc.cfg") == "ours" }) {
					t.Errorf("the file did not go to the device without one: %q", there.ReadSave("pc.cfg"))
				}
				return
			}
			if !testutil.WaitFor(15*time.Second, func() bool { return hasConflict(here, gameID) || hasConflict(there, gameID) }) {
				t.Error("nobody was asked which of the two files to keep")
			}
			if a, b := here.ReadSave("pc.cfg"), there.ReadSave("pc.cfg"); a != "ours" || b != theirs {
				t.Errorf("the files are %q and %q; want each its own until somebody chooses", a, b)
			}
		})
	}
}

// playedTo changes the save and waits for the snapshot of it.
func playedTo(t *testing.T, d *testutil.TestDaemon, gameID, save string) {
	t.Helper()
	before, _ := d.Daemon.Store.GetGame(gameID)
	d.WriteSave("slot1.sav", save)
	if !testutil.WaitFor(30*time.Second, func() bool {
		now, err := d.Daemon.Store.GetGame(gameID)
		return err == nil && now.LastManifestHash != before.LastManifestHash
	}) {
		t.Fatalf("setup: %s did not record the change", d.Name())
	}
}

// The same for an extra save location: what the two agreed on about it still
// counts after the list changed. The file changed here has an old date, as one
// copied from a backup does, so the clocks say nothing of who changed what.
func TestExcluding_KeepsWhatWasAgreedAboutAnExtraLocation(t *testing.T) {
	a, b, gameID, aConfig, bConfig := twoLocationPair(t, "ExcludeExtra", map[string]string{"keys.cfg": "jump=space", "a.log": "a log"})
	testutil.SettleSync(t, gameID, a, b)
	pauseAutoSync(t, a, b, gameID)
	writeIn(t, aConfig, "keys.cfg", "jump=enter")
	old := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(filepath.Join(aConfig, "keys.cfg"), old, old); err != nil {
		t.Fatal(err)
	}
	setIgnore(t, a, gameID, "*.log")
	time.Sleep(syncSettleWindow)
	syncTo(a, gameID, b.NodeID())
	testutil.WaitFor(15*time.Second, func() bool { return readIn(bConfig, "keys.cfg") == "jump=enter" })
	testutil.SettleSync(t, gameID, a, b)
	if here, there := readIn(aConfig, "keys.cfg"), readIn(bConfig, "keys.cfg"); here != "jump=enter" || there != "jump=enter" {
		t.Errorf("the extra location holds %q here and %q there; want the change made here on both", here, there)
	}
}
