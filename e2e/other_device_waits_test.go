package e2e

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/p2p/syncengine"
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

// Both devices are told to keep their own save. The answers contradict each
// other, so somebody is asked again; neither save is touched meanwhile, and
// the two do not go on asking each other many times a second, as they did.
func TestOtherDeviceWaits_BothKeepTheirOwn(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "BothOwn", map[string]string{"slot1.sav": "shared"})
	bothAsk(t, a, b, gameID)
	before := countSyncs(a) + countSyncs(b)
	resolve(a, b, gameID, "keep-local")
	resolve(b, a, gameID, "keep-local")
	if !testutil.WaitFor(30*time.Second, func() bool { return hasConflict(a, gameID) || hasConflict(b, gameID) }) {
		t.Error("two answers that contradict each other, and nobody is asked again")
	}
	fewSyncs(t, a, b, before)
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
}

// With "Keep both" on one of the two, or on both, nothing is left to ask: a
// device that keeps the other's save on a branch goes on with it where the
// other device keeps its own.
func TestOtherDeviceWaits_KeepBothGivesWay(t *testing.T) {
	for name, answers := range map[string][2]string{
		"both, both": {"merge-branch", "merge-branch"},
		"both, mine": {"merge-branch", "keep-local"},
		"mine, both": {"keep-local", "merge-branch"},
	} {
		t.Run(name, func(t *testing.T) {
			a, b, gameID := pairAndTrack(t, "GivesWay-"+strings.ReplaceAll(name, ", ", "-"), map[string]string{"slot1.sav": "shared"})
			bothAsk(t, a, b, gameID)
			before := countSyncs(a) + countSyncs(b)
			resolve(a, b, gameID, answers[0])
			resolve(b, a, gameID, answers[1])
			if !testutil.WaitFor(45*time.Second, func() bool {
				got := a.ReadSave("slot1.sav")
				return got != "" && got == b.ReadSave("slot1.sav")
			}) {
				t.Fatalf("not settled: A holds %q, B holds %q", a.ReadSave("slot1.sav"), b.ReadSave("slot1.sav"))
			}
			fewSyncs(t, a, b, before)
			got := a.ReadSave("slot1.sav")
			if want := map[string]string{"both, mine": "B-version", "mine, both": "A-version"}[name]; want != "" && got != want {
				t.Errorf("both hold %q, and the device told to keep its own has %q", got, want)
			}
			if got != b.ReadSave("slot1.sav") || hasConflict(a, gameID) || hasConflict(b, gameID) {
				t.Errorf("A holds %q (asks: %v), B holds %q (asks: %v)", got, hasConflict(a, gameID), b.ReadSave("slot1.sav"), hasConflict(b, gameID))
			}
			if n := len(waitingThere(a)) + len(waitingThere(b)); n != 0 {
				t.Errorf("settled, and %d answers are still said to be wanted", n)
			}
		})
	}
}

// fewSyncs waits a little and fails if the two devices go on syncing.
func fewSyncs(t *testing.T, a, b *testutil.TestDaemon, before int) {
	t.Helper()
	time.Sleep(3 * time.Second)
	if n := countSyncs(a) + countSyncs(b) - before; n > 40 {
		t.Errorf("%d syncs in a few seconds: the two go on asking each other", n)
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

// Only one of the two devices sees a conflict: the other takes itself for the
// newer one and has nothing to ask. It used to say that everything was backed
// up, and to ask the first, every minute, to take a save that device was
// waiting for an answer about. Now both ask, and an answer on either settles it.
func TestOtherDeviceWaits_BothAskWhenOneDoes(t *testing.T) {
	setups := map[string]func(t *testing.T, name string, files map[string]string) (*testutil.TestDaemon, *testutil.TestDaemon, string){
		"home network": pairAndTrack,
		"internet":     trackBothOverRelay,
	}
	for where, setup := range setups {
		t.Run(where, func(t *testing.T) {
			name := "OneAsks-" + strings.Fields(where)[0]
			a, b, gameID := setup(t, name, map[string]string{"slot1.sav": "shared"})
			pauseAutoSync(t, a, b, gameID)
			onlyBAsks(t, a, b, gameID)
			if status, _ := syncTo(a, gameID, b.NodeID()); status != "conflict" || !hasConflict(a, gameID) {
				t.Fatalf("B is waiting for an answer and A says nothing of it (sync: %q)", status)
			}
			if w := waitingThere(a); len(w) != 0 {
				t.Errorf("A asks itself, and says as well that B is waiting: %+v", w)
			}
			// A few more rounds change nothing: neither goes on asking only
			// because the other does, and nothing is taken.
			for i := 0; i < 2; i++ {
				syncTo(b, gameID, a.NodeID())
				syncTo(a, gameID, b.NodeID())
			}
			if a.ReadSave("slot1.sav") != "A-version" || b.ReadSave("slot1.sav") != "B-version" {
				t.Fatal("a save changed before anyone answered")
			}
			resolve(a, b, gameID, "keep-remote")
			if !testutil.WaitFor(45*time.Second, func() bool {
				syncTo(b, gameID, a.NodeID())
				return a.ReadSave("slot1.sav") == "B-version" && !hasConflict(a, gameID) && !hasConflict(b, gameID)
			}) {
				t.Errorf("not settled by taking B's save on A: A holds %q (asks: %v), B asks: %v",
					a.ReadSave("slot1.sav"), hasConflict(a, gameID), hasConflict(b, gameID))
			}
			if n := len(waitingThere(a)) + len(waitingThere(b)); n != 0 {
				t.Errorf("settled, and %d answers are still said to be wanted", n)
			}
		})
	}
}

// Answered on the device that asks, the other one's question goes with it.
func TestOtherDeviceWaits_AnsweredThereItGoesHere(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "AnsweredThere", map[string]string{"slot1.sav": "shared"})
	pauseAutoSync(t, a, b, gameID)
	onlyBAsks(t, a, b, gameID)
	syncTo(a, gameID, b.NodeID())
	if !hasConflict(a, gameID) {
		t.Fatal("setup: A should ask as well")
	}
	resolve(b, a, gameID, "keep-remote")
	if !testutil.WaitFor(45*time.Second, func() bool {
		syncTo(a, gameID, b.NodeID())
		return b.ReadSave("slot1.sav") == "A-version" && !hasConflict(a, gameID) && !hasConflict(b, gameID)
	}) {
		t.Errorf("B took A's save (holds %q) and A still asks: %v", b.ReadSave("slot1.sav"), hasConflict(a, gameID))
	}
}

// "Keep mine" on one device leaves the other one asking. The first says so,
// by name, in its status and to the interface, until it is answered there.
func TestOtherDeviceWaits_SaysWhereTheAnswerIsStillWanted(t *testing.T) {
	setups := map[string]func(t *testing.T, name string, files map[string]string) (*testutil.TestDaemon, *testutil.TestDaemon, string){
		"home network": pairAndTrack,
		"internet":     trackBothOverRelay,
	}
	for where, setup := range setups {
		t.Run(where, func(t *testing.T) {
			name := "StillWanted-" + strings.Fields(where)[0]
			a, b, gameID := setup(t, name, map[string]string{"slot1.sav": "shared"})
			bothAsk(t, a, b, gameID)
			if n := len(waitingThere(a)); n != 0 {
				t.Fatalf("nothing is answered yet, and %d answers are said to be wanted on B", n)
			}
			resolve(a, b, gameID, "keep-local")
			if !testutil.WaitFor(30*time.Second, func() bool { return len(waitingThere(a)) == 1 }) {
				t.Fatal("A kept its own save, B still asks, and A doesn't say so")
			}
			w := waitingThere(a)[0]
			if w.GameID != gameID || w.Root != "" || w.Peer.ID != b.NodeID() || w.Peer.Name != b.Name() {
				t.Errorf("A says an answer is wanted for %+v, want %s on %s (%s)", w, gameID, b.Name(), b.NodeID())
			}
			if n := len(waitingThere(b)); n != 0 {
				t.Errorf("B says that A is waiting, and A has answered (%d)", n)
			}
			// It stays while B asks.
			syncTo(a, gameID, b.NodeID())
			if n := len(waitingThere(a)); n != 1 || !hasConflict(b, gameID) || hasConflict(a, gameID) {
				t.Errorf("after another sync: %d answers wanted on B, B asks: %v, A asks: %v", n, hasConflict(b, gameID), hasConflict(a, gameID))
			}
			resolve(b, a, gameID, "keep-remote")
			if !testutil.WaitFor(45*time.Second, func() bool {
				return b.ReadSave("slot1.sav") == "A-version" && len(waitingThere(a)) == 0
			}) {
				t.Errorf("B took A's save (holds %q), and A still says %+v", b.ReadSave("slot1.sav"), waitingThere(a))
			}
		})
	}
}

// The same for one of a game's extra save locations.
func TestOtherDeviceWaits_AnExtraLocation(t *testing.T) {
	a, b, gameID, aConfig, bConfig := twoLocationPair(t, "LocOneAsks", map[string]string{"settings.ini": "shared v1"})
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
	answer := func(on, about *testutil.TestDaemon, resolution string) {
		on.API(http.MethodPost, "/api/games/"+gameID+"/resolve-location-conflict",
			map[string]string{"peerId": about.NodeID(), "root": "config", "resolution": resolution}, nil)
	}
	answer(a, b, "keep-local")
	if !testutil.WaitFor(30*time.Second, func() bool {
		w := waitingThere(a)
		return len(w) == 1 && w[0].Root == "config" && w[0].Peer.ID == b.NodeID()
	}) {
		t.Fatalf("A kept its own copy of config, B still asks, and A says %+v", waitingThere(a))
	}
	answer(b, a, "keep-remote")
	if !testutil.WaitFor(45*time.Second, func() bool {
		syncTo(a, gameID, b.NodeID())
		return readIn(bConfig, "settings.ini") == "A-version" && len(waitingThere(a)) == 0 && !asks(a) && !asks(b)
	}) {
		t.Errorf("B holds %q; A still says %+v", readIn(bConfig, "settings.ini"), waitingThere(a))
	}
}

// onlyBAsks leaves the two devices with different saves and only B asking
// which one to go on with: A's record of what the two last agreed on is B's
// save, so that A takes itself for the one that carried on.
func onlyBAsks(t *testing.T, a, b *testutil.TestDaemon, gameID string) {
	t.Helper()
	time.Sleep(syncSettleWindow)
	a.WriteSave("slot1.sav", "A-version")
	b.WriteSave("slot1.sav", "B-version")
	if !testutil.WaitFor(45*time.Second, func() bool {
		syncTo(b, gameID, a.NodeID())
		return hasConflict(b, gameID)
	}) {
		t.Fatal("setup: B should ask")
	}
	m, err := delta.BuildManifest(b.SaveDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Daemon.Store.SetAgreedHash(gameID, b.NodeID(), m.ManifestHash()); err != nil {
		t.Fatal(err)
	}
	if hasConflict(a, gameID) {
		t.Fatal("setup: A asks already")
	}
}

// waitingThere is what a device says of answers still wanted on another one.
func waitingThere(td *testutil.TestDaemon) []syncengine.WaitingThere {
	td.T.Helper()
	var status struct {
		WaitingThere []syncengine.WaitingThere `json:"waitingThere"`
	}
	td.API(http.MethodGet, "/api/status", nil, &status)
	return status.WaitingThere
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
