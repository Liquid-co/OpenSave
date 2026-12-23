package e2e

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/opensave/opensave/testutil"
)

// "Keep mine" about one of a game's extra save locations holds until the other
// device has answered too, as it does for the main save folder (#81): this
// device's own next sync must not take the copy that was just declined.
func TestOtherDeviceWaits_KeepMineForALocationSurvivesTheNextSync(t *testing.T) {
	a, b, gameID, aConfig, bConfig := twoLocationPair(t, "LocKeepMineHolds", map[string]string{
		"settings.ini": "shared v1",
	})
	pauseAutoSync(t, a, b, gameID)
	writeIn(t, aConfig, "settings.ini", "A-version")
	writeIn(t, bConfig, "settings.ini", "B-version")
	time.Sleep(syncSettleWindow)
	a.API(http.MethodPost, "/api/games/"+gameID+"/sync", nil, nil)
	if !testutil.WaitFor(45*time.Second, func() bool {
		return len(a.Daemon.P2P.Sync.ActiveRootConflicts()) > 0
	}) {
		t.Fatal("a two-sided change in a save location raised no conflict")
	}
	a.API(http.MethodPost, "/api/games/"+gameID+"/resolve-location-conflict",
		map[string]string{"peerId": b.NodeID(), "root": "config", "resolution": "keep-local"}, nil)

	for i := 0; i < 2; i++ {
		syncTo(a, gameID, b.NodeID())
		time.Sleep(syncSettleWindow)
	}
	if got := readIn(aConfig, "settings.ini"); got != "A-version" {
		t.Errorf("\"keep mine\" was undone by this device's own next sync: its copy is now %q", got)
	}
	if got := readIn(bConfig, "settings.ini"); got != "B-version" {
		t.Errorf("the other device's copy changed to %q before anyone there answered", got)
	}
}

// Both devices are told to go on with their own save. The answers contradict
// each other, so somebody is asked again; neither save is touched meanwhile,
// and the two do not go on asking each other many times a second, as they did.
func TestOtherDeviceWaits_BothKeepTheirOwn(t *testing.T) {
	for _, answer := range []string{"keep-local", "merge-branch"} {
		t.Run(answer, func(t *testing.T) {
			a, b, gameID := pairAndTrack(t, "BothOwn-"+answer, map[string]string{"slot1.sav": "shared"})
			bothAsk(t, a, b, gameID)
			before := countSyncs(a) + countSyncs(b)
			resolve(a, b, gameID, answer)
			resolve(b, a, gameID, answer)
			if !testutil.WaitFor(30*time.Second, func() bool { return hasConflict(a, gameID) || hasConflict(b, gameID) }) {
				t.Error("two answers that contradict each other, and nobody is asked again")
			}
			time.Sleep(3 * time.Second)
			if n := countSyncs(a) + countSyncs(b) - before; n > 25 {
				t.Errorf("%d syncs in a few seconds: the two go on asking each other", n)
			}
			if got := a.ReadSave("slot1.sav"); got != "A-version" {
				t.Errorf("A was told to keep its own save and holds %q", got)
			}
			if got := b.ReadSave("slot1.sav"); got != "B-version" {
				t.Errorf("B was told to keep its own save and holds %q", got)
			}
			// And answered the other way where it asks, it is settled.
			asks, other, want := a, b, "B-version"
			if !hasConflict(a, gameID) {
				asks, other, want = b, a, "A-version"
			}
			resolve(asks, other, gameID, "keep-remote")
			if !testutil.WaitFor(45*time.Second, func() bool {
				syncTo(a, gameID, b.NodeID())
				return a.ReadSave("slot1.sav") == want && b.ReadSave("slot1.sav") == want &&
					!hasConflict(a, gameID) && !hasConflict(b, gameID)
			}) {
				t.Errorf("not settled: A holds %q (asks: %v), B holds %q (asks: %v)",
					a.ReadSave("slot1.sav"), hasConflict(a, gameID), b.ReadSave("slot1.sav"), hasConflict(b, gameID))
			}
		})
	}
}

// Both devices ask about one of a game's extra save locations. Once one of
// them takes the other's copy there is nothing left to choose between, and
// the other device's question goes by itself.
func TestOtherDeviceWaits_ALocationQuestionGoesOnceBothHoldTheSame(t *testing.T) {
	a, b, gameID, aConfig, bConfig := twoLocationPair(t, "LocQuestionGoes", map[string]string{"settings.ini": "shared v1"})
	pauseAutoSync(t, a, b, gameID)
	writeIn(t, aConfig, "settings.ini", "A-version")
	writeIn(t, bConfig, "settings.ini", "B-version")
	time.Sleep(syncSettleWindow)
	asks := func(td *testutil.TestDaemon) bool { return len(td.Daemon.P2P.Sync.ActiveRootConflicts()) > 0 }
	if !testutil.WaitFor(45*time.Second, func() bool {
		syncTo(a, gameID, b.NodeID())
		syncTo(b, gameID, a.NodeID())
		return asks(a) && asks(b)
	}) {
		t.Fatal("setup: both devices should ask")
	}
	a.API(http.MethodPost, "/api/games/"+gameID+"/resolve-location-conflict",
		map[string]string{"peerId": b.NodeID(), "root": "config", "resolution": "keep-remote"}, nil)
	if !testutil.WaitFor(45*time.Second, func() bool {
		syncTo(b, gameID, a.NodeID())
		return readIn(aConfig, "settings.ini") == "B-version" && !asks(a) && !asks(b)
	}) {
		t.Errorf("A holds %q (asks: %v), B asks: %v — two copies that are the same, and still a question",
			readIn(aConfig, "settings.ini"), asks(a), asks(b))
	}
}

// bothAsk has the two devices change the save differently and waits until each
// asks which one to go on with.
func bothAsk(t *testing.T, a, b *testutil.TestDaemon, gameID string) {
	t.Helper()
	time.Sleep(syncSettleWindow)
	a.WriteSave("slot1.sav", "A-version")
	b.WriteSave("slot1.sav", "B-version")
	if !testutil.WaitFor(45*time.Second, func() bool {
		syncTo(a, gameID, b.NodeID())
		syncTo(b, gameID, a.NodeID())
		return hasConflict(a, gameID) && hasConflict(b, gameID)
	}) {
		t.Fatal("setup: both devices should ask")
	}
}

func resolve(on, about *testutil.TestDaemon, gameID, resolution string) {
	on.T.Helper()
	on.API(http.MethodPost, "/api/games/"+gameID+"/resolve-conflict",
		map[string]string{"peerId": about.NodeID(), "resolution": resolution}, nil)
}

// countSyncs is how many syncs a device has started, from its log.
func countSyncs(td *testutil.TestDaemon) int {
	n := 0
	for _, e := range td.Daemon.Log.History() {
		if strings.HasPrefix(e.Message, "syncing ") {
			n++
		}
	}
	return n
}
