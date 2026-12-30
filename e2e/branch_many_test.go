package e2e

import (
	"net/http"
	"testing"
	"time"

	"github.com/opensave/opensave/testutil"
)

// Branches with three devices, all paired with one another: whichever of them
// is switched, all of them end up there, and none brings the others back.

// allOn waits until every device is on a branch and holds want, with nothing
// asked on the way.
func allOn(t *testing.T, all []*testutil.TestDaemon, gameID, branch, want, when string) {
	t.Helper()
	there := func(d *testutil.TestDaemon) bool {
		game, err := d.Daemon.Store.GetGame(gameID)
		return err == nil && game.ActiveBranch == branch && d.ReadSave("slot1.sav") == want
	}
	check := func() {
		t.Helper()
		for _, d := range all {
			if !testutil.WaitFor(30*time.Second, func() bool { return there(d) || hasConflict(d, gameID) }) || !there(d) {
				game, _ := d.Daemon.Store.GetGame(gameID)
				t.Fatalf("%s: %s is on %q with %q, asked: %v; want %q with %q", when, d.Name(), game.ActiveBranch, d.ReadSave("slot1.sav"), hasConflict(d, gameID), branch, want)
			}
		}
	}
	check()
	// And it stays that way once each has met each.
	for _, d := range all {
		for _, other := range all {
			if d != other {
				syncTo(d, gameID, other.NodeID())
			}
		}
	}
	testutil.SettleSync(t, gameID, all...)
	check()
	for _, d := range all {
		if state := emptiedState(t, d, gameID); state != nil {
			t.Fatalf("%s: %s asks about an emptied save: %+v", when, d.Name(), *state)
		}
	}
}

func switchTo(d *testutil.TestDaemon, gameID, branch string) {
	d.T.Helper()
	d.API(http.MethodPost, "/api/games/"+gameID+"/branch/switch", map[string]string{"name": branch}, nil)
}

// A fresh start empties the save on all of them. That is a switch, not a save
// somebody deleted, and the old save must not come back into the new branch.
func TestThreeDevices_AFreshStart(t *testing.T) {
	all, gameID := manyDevices(t, "FreshThree", 3)
	var made struct{ Name string }
	all[0].API(http.MethodPost, "/api/games/"+gameID+"/branch", map[string]any{"name": "fresh", "copyCurrentSave": false}, &made)
	switchTo(all[0], gameID, made.Name)
	allOn(t, all, gameID, made.Name, "", "started afresh")
	all[1].WriteSave("slot1.sav", "a new game")
	allOn(t, all, gameID, made.Name, "a new game", "played on the new branch")
	switchTo(all[2], gameID, "main")
	allOn(t, all, gameID, "main", "shared", "back on the first branch")
	switchTo(all[1], gameID, made.Name)
	allOn(t, all, gameID, made.Name, "a new game", "on the new branch again")
}

// One device is away for the switch, and for a save made after it. Back, it
// follows; the others do not follow it back to the branch they left.
func TestThreeDevices_ASwitchWhileOneIsAway(t *testing.T) {
	all, gameID := manyDevices(t, "AwayThree", 3)
	away, here := all[2], all[:2]
	var made struct{ Name string }
	here[0].API(http.MethodPost, "/api/games/"+gameID+"/branch", map[string]any{"name": "copy"}, &made)
	switchTo(here[0], gameID, made.Name)
	allOn(t, all, gameID, made.Name, "shared", "a copy made")

	away.API(http.MethodPost, "/api/sync/pause", map[string]any{"untilRestart": true}, nil)
	switchTo(here[0], gameID, "main")
	for _, d := range here {
		if !testutil.WaitFor(30*time.Second, func() bool {
			// Its save too: a switch names the branch once the folder is empty,
			// and then puts that branch's files in it. A save written between
			// the two is written over.
			game, err := d.Daemon.Store.GetGame(gameID)
			return err == nil && game.ActiveBranch == "main" && d.ReadSave("slot1.sav") == "shared"
		}) {
			t.Fatalf("%s did not follow", d.Name())
		}
	}
	here[1].WriteSave("slot1.sav", "played on main")
	if !testutil.WaitFor(30*time.Second, func() bool { return here[0].ReadSave("slot1.sav") == "played on main" }) {
		t.Fatal("setup: the save did not reach the other device that is on")
	}
	away.API(http.MethodPost, "/api/sync/resume", nil, nil)
	allOn(t, all, gameID, "main", "played on main", "the third one back")
	switchTo(away, gameID, made.Name)
	allOn(t, all, gameID, made.Name, "shared", "switched on the one that was away")
}
