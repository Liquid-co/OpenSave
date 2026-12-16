package e2e

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/watcher"
	"github.com/opensave/opensave/testutil"
)

// Pointing a game at another folder is not playing it.
//
// The devices had agreed on the save in the old folder. Read against that
// agreement, whatever the new folder held was what this device had done to the
// save since: files that differed were newer versions, and files it lacked
// were deletions. Both devices came to that on their own — this one when it
// synced, the other when it asked — and the other's save was replaced and
// partly deleted, with nothing asked on either.
//
// What the new folder holds is another save until somebody says otherwise. An
// empty one is filled; one with a save of its own is asked about.

// folderPair is two devices in step over a save of two files.
func folderPair(t *testing.T, name string) (a, b *testutil.TestDaemon, game string) {
	t.Helper()
	a, b, game = pairAndTrack(t, name, map[string]string{"slot1.sav": "v1", "slot2.sav": "second"})
	syncTo(a, game, b.NodeID())
	syncTo(b, game, a.NodeID())
	testutil.SettleSync(t, game, a, b)
	return a, b, game
}

func pointAt(t *testing.T, d *testutil.TestDaemon, game, folder string) {
	t.Helper()
	d.API(http.MethodPatch, "/api/games/"+game, map[string]any{"savePath": folder}, nil)
	d.SaveDir = folder
}

// everybodySyncs has each device start syncs, first being the one whose word
// would go first.
func everybodySyncs(t *testing.T, game string, first, second *testutil.TestDaemon) {
	t.Helper()
	for range 3 {
		syncTo(first, game, second.NodeID())
		syncTo(second, game, first.NodeID())
		testutil.SettleSync(t, game, first, second)
	}
}

func holds(t *testing.T, d *testutil.TestDaemon, what string, files map[string]string) {
	t.Helper()
	for rel, want := range files {
		if got := d.ReadSave(rel); got != want {
			t.Errorf("%s: %s's %s is %q, want %q", what, d.Name(), rel, got, want)
		}
	}
}

func asked(d *testutil.TestDaemon, game string) bool {
	_, ok := d.Daemon.P2P.Sync.ActiveConflicts()[game]
	return ok
}

func TestSaveFolderChanged_AnotherSaveIsAskedAbout(t *testing.T) {
	for _, tc := range []struct {
		name       string
		otherFirst bool
	}{{"this device syncs first", false}, {"the other device syncs first", true}} {
		t.Run(tc.name, func(t *testing.T) {
			a, b, game := folderPair(t, "FolderOther")
			other := extraDir(t, a, "another")
			writeIn(t, other, "slot1.sav", "another save")
			pointAt(t, a, game, other)
			if tc.otherFirst {
				everybodySyncs(t, game, b, a)
			} else {
				everybodySyncs(t, game, a, b)
			}
			holds(t, b, "before anyone answered", map[string]string{"slot1.sav": "v1", "slot2.sav": "second"})
			holds(t, a, "before anyone answered", map[string]string{"slot1.sav": "another save", "slot2.sav": ""})
			if !asked(a, game) {
				t.Error("nothing was asked on the device whose folder changed")
			}
		})
	}
}

// Both answers do what they say, and the devices are in step after.
func TestSaveFolderChanged_TheAnswerIsFollowed(t *testing.T) {
	for _, tc := range []struct {
		answer string
		both   map[string]string
	}{
		{"keep-local", map[string]string{"slot1.sav": "another save", "slot2.sav": ""}},
		{"keep-remote", map[string]string{"slot1.sav": "v1", "slot2.sav": "second"}},
	} {
		t.Run(tc.answer, func(t *testing.T) {
			a, b, game := folderPair(t, "FolderAnswer")
			other := extraDir(t, a, "another")
			writeIn(t, other, "slot1.sav", "another save")
			pointAt(t, a, game, other)
			everybodySyncs(t, game, a, b)
			if !asked(a, game) {
				t.Fatal("nothing was asked")
			}
			a.API(http.MethodPost, "/api/games/"+game+"/resolve-conflict", map[string]any{"peerId": b.NodeID(), "resolution": tc.answer}, nil)
			if !testutil.WaitFor(60*time.Second, func() bool {
				syncTo(a, game, b.NodeID())
				if asked(b, game) { // a large part of B's save would go: it asks too, and is told the same
					b.API(http.MethodPost, "/api/games/"+game+"/resolve-conflict", map[string]any{"peerId": a.NodeID(), "resolution": "keep-remote"}, nil)
				}
				syncTo(b, game, a.NodeID())
				for rel, want := range tc.both {
					if a.ReadSave(rel) != want || b.ReadSave(rel) != want {
						return false
					}
				}
				return true
			}) {
				holds(t, a, "after "+tc.answer, tc.both)
				holds(t, b, "after "+tc.answer, tc.both)
			}
			// And playing on is an ordinary sync again.
			testutil.SettleSync(t, game, a, b)
			time.Sleep(syncSettleWindow)
			a.WriteSave("slot1.sav", "played on")
			if status, _ := syncTo(a, game, b.NodeID()); status == "conflict" {
				t.Error("the next save was asked about, though the folder is settled")
			}
			if !testutil.WaitFor(60*time.Second, func() bool { return b.ReadSave("slot1.sav") == "played on" }) {
				t.Errorf("B has %q after A played on", b.ReadSave("slot1.sav"))
			}
		})
	}
}

// An empty folder has no save to ask about: it gets the one the devices have.
func TestSaveFolderChanged_AnEmptyFolderIsFilled(t *testing.T) {
	for _, otherFirst := range []bool{false, true} {
		a, b, game := folderPair(t, "FolderEmpty")
		pointAt(t, a, game, extraDir(t, a, "empty"))
		if otherFirst {
			syncTo(b, game, a.NodeID())
		}
		save := map[string]string{"slot1.sav": "v1", "slot2.sav": "second"}
		if !testutil.WaitFor(60*time.Second, func() bool {
			syncTo(a, game, b.NodeID())
			return a.ReadSave("slot1.sav") == "v1" && a.ReadSave("slot2.sav") == "second"
		}) {
			t.Errorf("the new folder was never filled (other first: %v)", otherFirst)
		}
		everybodySyncs(t, game, a, b)
		holds(t, a, "filled", save)
		holds(t, b, "filled", save)
		if asked(a, game) || asked(b, game) {
			t.Error("asked about a folder with nothing in it")
		}
	}
}

// The same save in another place is the same save: the game was moved and its
// folder with it. Nothing is asked, and playing on is an ordinary change —
// deleting a slot included.
func TestSaveFolderChanged_TheSameSaveMovedIsStillThatSave(t *testing.T) {
	a, b, game := folderPair(t, "FolderMoved")
	moved := extraDir(t, a, "moved")
	writeIn(t, moved, "slot1.sav", "v1")
	writeIn(t, moved, "slot2.sav", "second")
	pointAt(t, a, game, moved)
	time.Sleep(syncSettleWindow)
	a.WriteSave("slot1.sav", "v2")
	a.RemoveSave("slot2.sav")
	if !testutil.WaitFor(90*time.Second, func() bool {
		syncTo(a, game, b.NodeID())
		return b.ReadSave("slot1.sav") == "v2" && b.ReadSave("slot2.sav") == ""
	}) {
		t.Errorf("B has slot1 %q and slot2 %q, want what A did after moving the folder", b.ReadSave("slot1.sav"), b.ReadSave("slot2.sav"))
	}
	if asked(a, game) || asked(b, game) {
		t.Error("asked about a save that only moved")
	}
}

// The same for one of a game's other locations.
func TestSaveFolderChanged_ALocationGivenAnotherFolder(t *testing.T) {
	for _, tc := range []struct {
		name          string
		remove, empty bool
		otherFirst    bool
	}{
		{"taken away and added again", true, false, false},
		{"taken away and added again, the other first", true, false, true},
		{"given another folder", false, false, false},
		{"given another folder, the other first", false, false, true},
		{"an empty folder", true, true, false},
		{"an empty folder, the other first", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b, game, _, bConfig := twoLocationPair(t, "FolderLoc", map[string]string{"settings.ini": "v1", "keys.cfg": "k1"})
			everybodySyncs(t, game, a, b)
			fresh := extraDir(t, a, "config-elsewhere")
			if !tc.empty {
				writeIn(t, fresh, "settings.ini", "another")
			}
			if tc.remove {
				a.API(http.MethodDelete, "/api/games/"+game+"/roots/config", nil, nil)
			}
			addRoot(t, a, game, "config", fresh)
			if tc.otherFirst {
				everybodySyncs(t, game, b, a)
			} else {
				everybodySyncs(t, game, a, b)
			}
			for rel, want := range map[string]string{"settings.ini": "v1", "keys.cfg": "k1"} {
				if got := readIn(bConfig, rel); got != want {
					t.Errorf("B's %s is %q, want %q", rel, got, want)
				}
				if tc.empty {
					if got := readIn(fresh, rel); got != want {
						t.Errorf("the empty folder's %s is %q, want it filled with %q", rel, got, want)
					}
				}
			}
			if !tc.empty && readIn(fresh, "settings.ini") != "another" {
				t.Errorf("the new folder's settings.ini became %q without anyone being asked", readIn(fresh, "settings.ini"))
			}
		})
	}
}

// A folder with everything the other device has and more is not asked about:
// what is new in it goes over. The device asked to come for it must be let in.
func TestSaveFolderChanged_WhatTheNewFolderAddsGoesOver(t *testing.T) {
	a, b, game := folderPair(t, "FolderMore")
	more := extraDir(t, a, "more")
	writeIn(t, more, "slot1.sav", "v1")
	writeIn(t, more, "slot2.sav", "second")
	writeIn(t, more, "slot3.sav", "third")
	pointAt(t, a, game, more)
	if status, _ := syncTo(a, game, b.NodeID()); status == "conflict" {
		t.Fatal("asked about a folder that only adds to the save")
	}
	if !testutil.WaitFor(15*time.Second, func() bool { return b.ReadSave("slot3.sav") == "third" }) {
		t.Error("the file the new folder adds never reached the other device")
	}
	everybodySyncs(t, game, a, b)
	all := map[string]string{"slot1.sav": "v1", "slot2.sav": "second", "slot3.sav": "third"}
	holds(t, a, "after", all)
	holds(t, b, "after", all)
}

// A folder missing one of the files gets it back. It did not delete it.
func TestSaveFolderChanged_WhatTheNewFolderLacksComesBack(t *testing.T) {
	for _, otherFirst := range []bool{false, true} {
		a, b, game := folderPair(t, "FolderLess")
		less := extraDir(t, a, "less")
		writeIn(t, less, "slot1.sav", "v1")
		pointAt(t, a, game, less)
		if otherFirst {
			everybodySyncs(t, game, b, a)
		} else {
			everybodySyncs(t, game, a, b)
		}
		save := map[string]string{"slot1.sav": "v1", "slot2.sav": "second"}
		holds(t, a, "after", save)
		holds(t, b, "after", save)
	}
}

// A copy made a while ago is not the save the game was on a moment ago, even
// when it is what this device last took a snapshot of. Taken for that, the old
// copy was a change made here, and replaced what the other device had played.
func TestSaveFolderChanged_AnOldCopyDoesNotReplaceANewerSave(t *testing.T) {
	a, b, game := folderPair(t, "FolderOld")
	a.API(http.MethodPost, "/api/games/"+game+"/snapshot", map[string]any{"comment": "before the copy"}, nil)
	old := extraDir(t, a, "copied-earlier")
	writeIn(t, old, "slot1.sav", "v1")
	writeIn(t, old, "slot2.sav", "second")
	time.Sleep(syncSettleWindow)
	b.WriteSave("slot1.sav", "v2 played on B")
	if !testutil.WaitFor(60*time.Second, func() bool {
		syncTo(b, game, a.NodeID())
		return a.ReadSave("slot1.sav") == "v2 played on B"
	}) {
		t.Fatal("setup: B's save never reached A")
	}
	testutil.SettleSync(t, game, a, b)
	pointAt(t, a, game, old)
	everybodySyncs(t, game, a, b)
	if got := b.ReadSave("slot1.sav"); got != "v2 played on B" {
		t.Errorf("B's newer save was replaced by the old copy: %q", got)
	}
	if got := a.ReadSave("slot1.sav"); got != "v2 played on B" && !asked(a, game) {
		t.Errorf("A has %q and was not asked", got)
	}
}

// Both devices given another folder at once: neither may wait on the other for
// good, and neither save is lost.
func TestSaveFolderChanged_OnBothDevices(t *testing.T) {
	a, b, game := folderPair(t, "FolderBoth")
	an, bn := extraDir(t, a, "a-new"), extraDir(t, b, "b-new")
	writeIn(t, an, "slot1.sav", "A's other save")
	writeIn(t, bn, "slot1.sav", "B's other save")
	pointAt(t, a, game, an)
	pointAt(t, b, game, bn)
	everybodySyncs(t, game, a, b)
	holds(t, a, "before anyone answered", map[string]string{"slot1.sav": "A's other save"})
	holds(t, b, "before anyone answered", map[string]string{"slot1.sav": "B's other save"})
	if !asked(a, game) {
		t.Fatal("nothing was asked on A")
	}
	a.API(http.MethodPost, "/api/games/"+game+"/resolve-conflict", map[string]any{"peerId": b.NodeID(), "resolution": "keep-remote"}, nil)
	if !testutil.WaitFor(60*time.Second, func() bool {
		syncTo(a, game, b.NodeID())
		syncTo(b, game, a.NodeID())
		return a.ReadSave("slot1.sav") == "B's other save" && b.ReadSave("slot1.sav") == "B's other save"
	}) {
		t.Errorf("after the answer: A %q, B %q", a.ReadSave("slot1.sav"), b.ReadSave("slot1.sav"))
	}
	if !testutil.WaitFor(30*time.Second, func() bool {
		syncTo(b, game, a.NodeID())
		return !asked(a, game) && !asked(b, game)
	}) {
		t.Errorf("still asked after the answer: A %v, B %v", asked(a, game), asked(b, game))
	}
}

// The other device played on before anyone answered. Its save is the newer
// one, and still not replaced.
func TestSaveFolderChanged_TheOtherDevicePlaysOn(t *testing.T) {
	a, b, game := folderPair(t, "FolderPlays")
	other := extraDir(t, a, "another")
	writeIn(t, other, "slot1.sav", "another save")
	pointAt(t, a, game, other)
	time.Sleep(syncSettleWindow)
	b.WriteSave("slot1.sav", "v2 played on B")
	b.RemoveSave("slot2.sav")
	everybodySyncs(t, game, b, a)
	holds(t, b, "before anyone answered", map[string]string{"slot1.sav": "v2 played on B", "slot2.sav": ""})
	holds(t, a, "before anyone answered", map[string]string{"slot1.sav": "another save", "slot2.sav": ""})
	if !asked(a, game) {
		t.Error("nothing was asked on the device whose folder changed")
	}
}

// A third device is not written over either, nor by way of the second.
func TestSaveFolderChanged_AThirdDeviceKeepsItsSave(t *testing.T) {
	a, b, game := folderPair(t, "FolderThird")
	c := testutil.NewTestDaemon(t, "FolderThird-C")
	a.PairWith(c)
	b.PairWith(c)
	restore := suppressSyncOnTrack(a, b, c)
	c.API(http.MethodPost, "/api/games", map[string]string{"name": "FolderThird", "savePath": c.SaveDir}, nil)
	restore()
	save := map[string]string{"slot1.sav": "v1", "slot2.sav": "second"}
	if !testutil.WaitFor(60*time.Second, func() bool {
		syncTo(c, game, a.NodeID())
		syncTo(c, game, b.NodeID())
		return c.ReadSave("slot1.sav") == "v1" && c.ReadSave("slot2.sav") == "second"
	}) {
		t.Fatal("setup: C never got the save")
	}
	testutil.SettleSync(t, game, a, b, c)
	other := extraDir(t, a, "another")
	writeIn(t, other, "slot1.sav", "another save")
	pointAt(t, a, game, other)
	for range 3 {
		syncTo(c, game, a.NodeID())
		syncTo(b, game, a.NodeID())
		syncTo(a, game, b.NodeID())
		syncTo(a, game, c.NodeID())
		syncTo(b, game, c.NodeID())
		testutil.SettleSync(t, game, a, b, c)
	}
	holds(t, b, "before anyone answered", save)
	holds(t, c, "before anyone answered", save)
	holds(t, a, "before anyone answered", map[string]string{"slot1.sav": "another save", "slot2.sav": ""})
}

// Over the relay, which has its own way of asking and answering.
func TestSaveFolderChanged_OverTheRelay(t *testing.T) {
	for _, otherFirst := range []bool{false, true} {
		a, b, game := trackBothOverRelay(t, "FolderRelay", map[string]string{"slot1.sav": "v1", "slot2.sav": "second"})
		syncTo(a, game, b.NodeID())
		syncTo(b, game, a.NodeID())
		testutil.SettleSync(t, game, a, b)
		other := extraDir(t, a, "another")
		writeIn(t, other, "slot1.sav", "another save")
		pointAt(t, a, game, other)
		if otherFirst {
			everybodySyncs(t, game, b, a)
		} else {
			everybodySyncs(t, game, a, b)
		}
		holds(t, b, "before anyone answered", map[string]string{"slot1.sav": "v1", "slot2.sav": "second"})
		holds(t, a, "before anyone answered", map[string]string{"slot1.sav": "another save", "slot2.sav": ""})
		if !asked(a, game) {
			t.Error("nothing was asked on the device whose folder changed")
		}
	}
}

// Untracked and tracked again in another folder: the long way to the same
// thing.
func TestSaveFolderChanged_ByTrackingTheGameAgain(t *testing.T) {
	for _, tc := range []struct{ otherFirst, relay bool }{{false, false}, {true, false}, {true, true}} {
		otherFirst := tc.otherFirst
		a, b, game := folderPair(t, "FolderAgain")
		if tc.relay {
			a, b, game = trackBothOverRelay(t, "FolderAgain", map[string]string{"slot1.sav": "v1", "slot2.sav": "second"})
			syncTo(a, game, b.NodeID())
			syncTo(b, game, a.NodeID())
			testutil.SettleSync(t, game, a, b)
		}
		other := extraDir(t, a, "another")
		writeIn(t, other, "slot1.sav", "another save")
		restore := suppressSyncOnTrack(a, b)
		a.API(http.MethodDelete, "/api/games/"+game, nil, nil)
		a.API(http.MethodPost, "/api/games", map[string]string{"name": "FolderAgain", "savePath": other}, nil)
		a.SaveDir = other
		restore()
		if otherFirst {
			everybodySyncs(t, game, b, a)
		} else {
			everybodySyncs(t, game, a, b)
		}
		holds(t, b, "before anyone answered", map[string]string{"slot1.sav": "v1", "slot2.sav": "second"})
		holds(t, a, "before anyone answered", map[string]string{"slot1.sav": "another save"})
		if !asked(a, game) {
			t.Errorf("nothing was asked (%+v)", tc)
		}
	}
}

// What another location's new folder adds goes over, and what it lacks comes
// back, as for the main one.
func TestSaveFolderChanged_ALocationThatAddsOrLacksFiles(t *testing.T) {
	a, b, game, _, bConfig := twoLocationPair(t, "FolderLocMore", map[string]string{"settings.ini": "v1", "keys.cfg": "k1"})
	everybodySyncs(t, game, a, b)
	more := extraDir(t, a, "config-more")
	writeIn(t, more, "settings.ini", "v1")
	writeIn(t, more, "keys.cfg", "k1")
	writeIn(t, more, "new.cfg", "n1")
	addRoot(t, a, game, "config", more)
	syncTo(a, game, b.NodeID())
	if !testutil.WaitFor(15*time.Second, func() bool { return readIn(bConfig, "new.cfg") == "n1" }) {
		t.Error("the file the new folder adds never reached the other device")
	}
	everybodySyncs(t, game, a, b)
	less := extraDir(t, a, "config-less")
	writeIn(t, less, "settings.ini", "v1")
	addRoot(t, a, game, "config", less)
	everybodySyncs(t, game, b, a)
	for rel, want := range map[string]string{"settings.ini": "v1", "keys.cfg": "k1"} {
		if got := readIn(bConfig, rel); got != want {
			t.Errorf("B's %s is %q, want %q", rel, got, want)
		}
		if got := readIn(less, rel); got != want {
			t.Errorf("the new folder's %s is %q, want %q", rel, got, want)
		}
	}
}

// Whoever syncs first, the question comes up on the device whose folder
// changed: the other one asking for the save is enough, even where this device
// does not sync the game by itself.
func TestSaveFolderChanged_TheOtherAskingIsEnough(t *testing.T) {
	a, b, game := folderPair(t, "FolderNudge")
	a.API(http.MethodPatch, "/api/games/"+game, map[string]any{"autoSync": false}, nil)
	other := extraDir(t, a, "another")
	writeIn(t, other, "slot1.sav", "another save")
	pointAt(t, a, game, other)
	time.Sleep(3 * time.Second)
	if asked(a, game) {
		t.Fatal("setup: this device synced the game by itself")
	}
	syncTo(b, game, a.NodeID())
	if !testutil.WaitFor(20*time.Second, func() bool { return asked(a, game) }) {
		t.Error("the other device asked for the save, and nothing was asked here")
	}
	holds(t, b, "after", map[string]string{"slot1.sav": "v1", "slot2.sav": "second"})
}

// A save moved away, so that nothing is left in the old folder to compare it
// with: what was last kept of it is what it is compared with. What was played
// before the move and not synced yet is still a change made here.
func TestSaveFolderChanged_TheOldFolderIsGone(t *testing.T) {
	a, b, game := folderPair(t, "FolderGone")
	a.API(http.MethodPost, "/api/sync/pause", map[string]any{"untilRestart": true}, nil)
	time.Sleep(syncSettleWindow)
	a.WriteSave("slot1.sav", "v2")
	a.RemoveSave("slot2.sav")
	if !testutil.WaitFor(60*time.Second, func() bool {
		// Both records of it, which are made one after the other: the snapshot,
		// and the hash of what it holds.
		m, err := delta.BuildManifest(a.SaveDir)
		g, gameErr := a.Daemon.Store.GetGame(game)
		snaps, _ := a.Daemon.Store.ListSnapshots(game, "main")
		return err == nil && gameErr == nil && len(snaps) > 0 &&
			g.LastManifestHash == watcher.ContentHash(m, a.Daemon.IgnoreText(g)) &&
			a.Daemon.P2P.Sync.SaveIs(game, snaps[0].ID, m)
	}) {
		t.Fatal("setup: what was played was never kept")
	}
	moved := extraDir(t, a, "moved")
	writeIn(t, moved, "slot1.sav", "v2")
	if err := os.RemoveAll(a.SaveDir); err != nil {
		t.Fatal(err)
	}
	pointAt(t, a, game, moved)
	a.API(http.MethodPost, "/api/sync/resume", nil, nil)
	everybodySyncs(t, game, a, b)
	save := map[string]string{"slot1.sav": "v2", "slot2.sav": ""}
	holds(t, a, "after", save)
	holds(t, b, "after", save)
	if asked(a, game) || asked(b, game) {
		t.Error("asked about a save that only moved")
	}
}

// A question already open was about the old folder. The new one is asked about
// as it is, or not at all.
func TestSaveFolderChanged_AQuestionAboutTheOldFolderGoes(t *testing.T) {
	a, b, game := conflictOnBoth(t, "FolderOpen")
	empty := extraDir(t, a, "empty")
	pointAt(t, a, game, empty)
	if asked(a, game) {
		t.Error("the question about the old folder is still up")
	}
	if !testutil.WaitFor(60*time.Second, func() bool {
		syncTo(a, game, b.NodeID())
		return a.ReadSave("slot1.sav") == "B-version"
	}) {
		t.Errorf("the empty folder was not filled: %q", a.ReadSave("slot1.sav"))
	}
	if b.ReadSave("slot1.sav") != "B-version" {
		t.Errorf("B's save became %q", b.ReadSave("slot1.sav"))
	}
}

// A game added on two devices that already sync another, each with progress of
// its own in it. When those two last synced says nothing about this game: its
// saves were last played before that, and so neither had "changed since", and
// the older was replaced without a word.
func TestFirstSyncOfAnotherGame_AsksWhichToKeep(t *testing.T) {
	for _, theirsIsNewer := range []bool{false, true} {
		a, b, _ := folderPair(t, "FirstOfTwo")
		x, y := extraDir(t, a, "x"), extraDir(t, b, "y")
		writeIn(t, x, "slot1.sav", "A's progress")
		writeIn(t, y, "slot1.sav", "B's progress")
		older, newer := time.Now().Add(-72*time.Hour), time.Now().Add(-48*time.Hour)
		if theirsIsNewer {
			older, newer = newer, older
		}
		for dir, at := range map[string]time.Time{x: newer, y: older} {
			if err := os.Chtimes(filepath.Join(dir, "slot1.sav"), at, at); err != nil {
				t.Fatal(err)
			}
		}
		restore := suppressSyncOnTrack(a, b)
		var made struct {
			ID string `json:"id"`
		}
		a.API(http.MethodPost, "/api/games", map[string]string{"name": "Another Game", "savePath": x}, &made)
		b.API(http.MethodPost, "/api/games", map[string]string{"name": "Another Game", "savePath": y}, nil)
		restore()
		everybodySyncs(t, made.ID, a, b)
		if got := readIn(x, "slot1.sav"); got != "A's progress" {
			t.Errorf("A's progress was replaced without a question: %q", got)
		}
		if got := readIn(y, "slot1.sav"); got != "B's progress" {
			t.Errorf("B's progress was replaced without a question: %q", got)
		}
		if !asked(a, made.ID) || !asked(b, made.ID) {
			t.Errorf("asked on A %v, on B %v, want both", asked(a, made.ID), asked(b, made.ID))
		}
	}
}

// And for a location both devices add to a game they already sync.
func TestFirstSyncOfAnotherLocation_AsksWhichToKeep(t *testing.T) {
	a, b, game := folderPair(t, "FirstLoc")
	x, y := extraDir(t, a, "x"), extraDir(t, b, "y")
	writeIn(t, x, "settings.ini", "A's settings")
	writeIn(t, y, "settings.ini", "B's settings")
	for i, dir := range []string{x, y} {
		at := time.Now().Add(-time.Duration(48+24*i) * time.Hour)
		if err := os.Chtimes(filepath.Join(dir, "settings.ini"), at, at); err != nil {
			t.Fatal(err)
		}
	}
	addRoot(t, a, game, "config", x)
	addRoot(t, b, game, "config", y)
	everybodySyncs(t, game, a, b)
	if readIn(x, "settings.ini") != "A's settings" || readIn(y, "settings.ini") != "B's settings" {
		t.Errorf("a location's files were replaced without a question: A %q, B %q", readIn(x, "settings.ini"), readIn(y, "settings.ini"))
	}
}

// While a question waits, the devices are quiet. The main save being the same
// was reported each time, the other read the game again for it, and found the
// location still withheld, which had this one sync again: without end.
func TestSaveFolderChanged_AWaitingQuestionKeepsNobodyBusy(t *testing.T) {
	a, b, game, _, _ := twoLocationPair(t, "FolderQuiet", map[string]string{"settings.ini": "v1"})
	everybodySyncs(t, game, a, b)
	fresh := extraDir(t, a, "config-elsewhere")
	writeIn(t, fresh, "settings.ini", "another")
	addRoot(t, a, game, "config", fresh)
	syncs := func() (n int) {
		for _, d := range []*testutil.TestDaemon{a, b} {
			for _, line := range d.Daemon.Log.History() {
				if strings.HasPrefix(line.Message, "syncing ") {
					n++
				}
			}
		}
		return n
	}
	before := syncs()
	syncTo(b, game, a.NodeID())
	time.Sleep(5 * time.Second)
	if n := syncs() - before; n > 8 {
		t.Errorf("%d syncs in five seconds with a question waiting, want a handful", n)
	}
	testutil.SettleSync(t, game, a, b)
}

// A save emptied here is held until somebody says whether that was meant. In
// another folder there is nothing left to ask: those files were in the old one.
func TestSaveFolderChanged_AHeldSaveIsNotHeldInAnotherFolder(t *testing.T) {
	a, b, game := folderPair(t, "FolderHeld")
	a.API(http.MethodPost, "/api/games/"+game+"/snapshot", map[string]any{"comment": "before"}, nil)
	a.RemoveSave("slot1.sav")
	a.RemoveSave("slot2.sav")
	held := func() bool {
		_, has, err := a.Daemon.Store.GetDeletionHold(game)
		return err == nil && has
	}
	if !testutil.WaitFor(60*time.Second, func() bool {
		if held() {
			return true
		}
		_, _ = a.Daemon.P2P.SyncGame(t.Context(), game)
		return held()
	}) {
		t.Fatal("setup: the emptied save was never held")
	}
	other := extraDir(t, a, "another")
	writeIn(t, other, "slot1.sav", "another save")
	pointAt(t, a, game, other)
	if held() {
		t.Error("still held over files that were in the old folder")
	}
	everybodySyncs(t, game, b, a)
	if !asked(a, game) {
		t.Error("nothing was asked about the new folder")
	}
	holds(t, b, "before anyone answered", map[string]string{"slot1.sav": "v1", "slot2.sav": "second"})
}

// Untracked, played on, and tracked again in the folder it had. Played on on
// one device, that save is the newer one; on both, the two are asked.
func TestTrackedAgain_ThePlayedOnSaveGoesOver(t *testing.T) {
	for _, tc := range []struct{ a, b, want string }{
		{"v2 on A", "", "v2 on A"},
		{"", "v2 on B", "v2 on B"},
		{"v2 on A", "v2 on B", ""},
	} {
		t.Run("A "+tc.a+" B "+tc.b, func(t *testing.T) {
			a, b, game := folderPair(t, "AgainPlayed")
			a.API(http.MethodDelete, "/api/games/"+game, nil, nil)
			if !testutil.WaitFor(20*time.Second, func() bool {
				_, err := b.Daemon.Store.GetGame(game)
				return err != nil
			}) {
				t.Fatal("setup: the untrack never reached B")
			}
			// The device has gone on syncing other games, which says nothing
			// about this one.
			time.Sleep(syncSettleWindow)
			if tc.a != "" {
				a.WriteSave("slot1.sav", tc.a)
			}
			if tc.b != "" {
				b.WriteSave("slot1.sav", tc.b)
			}
			time.Sleep(syncSettleWindow)
			stamp := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
			_ = a.Daemon.Store.UpdatePeerLastSynced(b.NodeID(), stamp)
			_ = b.Daemon.Store.UpdatePeerLastSynced(a.NodeID(), stamp)

			a.API(http.MethodPost, "/api/games", map[string]string{"name": "AgainPlayed", "savePath": a.SaveDir}, nil)
			if !testutil.WaitFor(20*time.Second, func() bool {
				_, err := b.Daemon.Store.GetGame(game)
				return err == nil
			}) {
				t.Fatal("B did not track the game again")
			}
			a.Daemon.WaitForTracking()
			b.Daemon.WaitForTracking()
			everybodySyncs(t, game, a, b)
			if tc.want == "" {
				holds(t, a, "played on on both", map[string]string{"slot1.sav": tc.a, "slot2.sav": "second"})
				holds(t, b, "played on on both", map[string]string{"slot1.sav": tc.b, "slot2.sav": "second"})
				if !asked(a, game) || !asked(b, game) {
					t.Errorf("asked on A %v, on B %v, want both", asked(a, game), asked(b, game))
				}
				return
			}
			save := map[string]string{"slot1.sav": tc.want, "slot2.sav": "second"}
			holds(t, a, "after", save)
			holds(t, b, "after", save)
			if asked(a, game) || asked(b, game) {
				t.Error("asked, though only one device played on")
			}
		})
	}
}
