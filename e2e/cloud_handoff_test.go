package e2e

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/daemon"
	"github.com/opensave/opensave/testutil"
)

// Two devices that are paired AND share a cloud, where one plays while the
// other is off. The save reaches the one that was off through the cloud, and
// the next time both are on they sync directly again.
//
// Each half worked alone (cloud_readback_test.go, lan_sync_test.go). Together
// they did not: a direct sync never told the cloud side whose save this device
// now had, so a save that plainly carried on from it was asked about, as if it
// replaced progress made here; and a save taken from the cloud never told the
// direct sync, so the next one found both devices changed since they last
// agreed and raised a conflict nobody had caused.
//
// A device is "off" here while it is paused: it neither syncs nor reads the
// cloud, and nothing can sync with it.

type handoff struct {
	t    *testing.T
	a, b *testutil.TestDaemon
	game string
}

func newHandoff(t *testing.T, name string) *handoff {
	t.Helper()
	a, b, game := pairedTracking(t, name)
	shareCloud(t, a, b)
	return &handoff{t: t, a: a, b: b, game: game}
}

// shareCloud points several devices at one cloud folder.
func shareCloud(t *testing.T, first *testutil.TestDaemon, others ...*testutil.TestDaemon) {
	t.Helper()
	dir := useLocalCloud(t, first)
	for _, d := range others {
		d.API(http.MethodPost, "/api/settings", map[string]any{
			"cloudSync": map[string]any{"enabled": true, "provider": "local", "url": dir},
		}, nil)
	}
}

// takeFromCloud has A read the cloud and insists it took want without asking.
func (h *handoff) takeFromCloud(want string) {
	h.t.Helper()
	// Looked at again for a moment: a check that meets a sync running gives way
	// to it.
	var offers []daemon.CloudOffer
	testutil.WaitFor(20*time.Second, func() bool {
		offers = h.check(h.a)
		return h.a.ReadSave("slot1.sav") == want || len(offers) != 0
	})
	if got := h.a.ReadSave("slot1.sav"); got != want || len(offers) != 0 {
		h.t.Fatalf("%s should have taken %q from the cloud by itself: it has %q and was offered %+v", h.a.Name(), want, got, offers)
	}
}

func (h *handoff) off(d *testutil.TestDaemon) {
	d.API(http.MethodPost, "/api/sync/pause", map[string]any{"minutes": 60}, nil)
}

func (h *handoff) on(d *testutil.TestDaemon) {
	d.API(http.MethodPost, "/api/sync/resume", map[string]any{}, nil)
}

// play changes the save and waits for the snapshot of it; announced also
// waits until the cloud has been told, which a device that is off does not do.
func (h *handoff) play(d *testutil.TestDaemon, content string, announced bool) {
	h.t.Helper()
	before, _, _ := d.Daemon.Store.GetCloudHead(h.game)
	time.Sleep(50 * time.Millisecond) // ids are milliseconds
	d.WriteSave("slot1.sav", content)
	if !testutil.WaitFor(60*time.Second, func() bool {
		rec, _, _ := d.Daemon.Store.GetCloudHead(h.game)
		return rec.Snapshot != "" && rec.Snapshot != before.Snapshot && (!announced || rec.Published == rec.Snapshot)
	}) {
		h.t.Fatalf("%s never kept %q", d.Name(), content)
	}
}

func (h *handoff) reaches(d *testutil.TestDaemon, content string) {
	h.t.Helper()
	if !testutil.WaitFor(90*time.Second, func() bool { return d.ReadSave("slot1.sav") == content }) {
		h.t.Fatalf("%s never got %q; it has %q", d.Name(), content, d.ReadSave("slot1.sav"))
	}
	testutil.SettleSync(h.t, h.game, h.a, h.b)
}

func (h *handoff) check(d *testutil.TestDaemon) []daemon.CloudOffer {
	h.t.Helper()
	var offers []daemon.CloudOffer
	d.API(http.MethodPost, "/api/cloud/check", nil, &offers)
	return offers
}

// noConflict fails if either device has a conflict open, or raised one at any
// point: one that came and went was still put in front of somebody.
func (h *handoff) noConflict(when string) {
	h.t.Helper()
	for _, d := range []*testutil.TestDaemon{h.a, h.b} {
		if c := d.Daemon.P2P.Sync.ActiveConflicts(); len(c) != 0 {
			h.t.Errorf("%s: %s has a conflict open: %+v", when, d.Name(), c)
		}
		for _, e := range d.Daemon.Log.History() {
			if strings.Contains(e.Message, "sync conflict on") {
				h.t.Errorf("%s: %s raised a conflict: %s", when, d.Name(), e.Message)
			}
		}
	}
}

// missOne leaves B holding a save A was off for, with B off again and A about
// to be switched on: both agreed on v2, and v3 is only on B and in the cloud.
func (h *handoff) missOne(lastPlayed, other *testutil.TestDaemon) {
	h.t.Helper()
	h.play(lastPlayed, "v2", true)
	h.reaches(other, "v2")
	h.off(h.a)
	h.play(h.b, "v3", true)
	h.off(h.b)
}

// The question as it was asked: B was played last and is off now, A wakes up.
// A's save is the one B carried on from, whichever of them had played before,
// so there is nothing to ask.
func TestCloudHandoff_APairedDeviceTakesTheSaveItMissed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		aFirst bool
	}{
		{"after a save of its own", true},
		{"after a save it took from the other", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHandoff(t, "Handoff")
			if tc.aFirst {
				h.missOne(h.a, h.b)
			} else {
				h.missOne(h.b, h.a)
			}
			h.on(h.a)
			h.takeFromCloud("v3")
		})
	}
}

// Having taken it, A plays on, and then B comes back. B is simply behind.
func TestCloudHandoff_PlayingOnIsNotAConflictWhenTheOtherReturns(t *testing.T) {
	h := newHandoff(t, "HandoffOn")
	h.missOne(h.a, h.b)
	h.on(h.a)
	h.takeFromCloud("v3")
	h.play(h.a, "v4", true)
	h.on(h.b)
	h.reaches(h.b, "v4")
	syncTo(h.a, h.game, h.b.NodeID())
	syncTo(h.b, h.game, h.a.NodeID())
	h.noConflict("after both were back")
	if a, b := h.a.ReadSave("slot1.sav"), h.b.ReadSave("slot1.sav"); a != "v4" || b != "v4" {
		t.Errorf("A has %q and B has %q, want v4 on both", a, b)
	}
}

// The other way round: A took it and has not played since, and B carried on
// before the two met. Now A is the one behind.
func TestCloudHandoff_TheOtherPlayingOnIsNotAConflictEither(t *testing.T) {
	h := newHandoff(t, "HandoffBack")
	h.missOne(h.a, h.b)
	h.on(h.a)
	h.takeFromCloud("v3")
	h.play(h.b, "v5", false)
	h.on(h.b)
	h.reaches(h.a, "v5")
	syncTo(h.b, h.game, h.a.NodeID())
	syncTo(h.a, h.game, h.b.NodeID())
	h.noConflict("after both were back")
	if a, b := h.a.ReadSave("slot1.sav"), h.b.ReadSave("slot1.sav"); a != "v5" || b != "v5" {
		t.Errorf("A has %q and B has %q, want v5 on both", a, b)
	}
}

// What must go on being asked. A changed its save while it was off, so the
// newer one in the cloud would replace that.
func TestCloudHandoff_ASaveChangedHereIsStillAskedAbout(t *testing.T) {
	h := newHandoff(t, "HandoffAsk")
	h.play(h.a, "v2", true)
	h.reaches(h.b, "v2")
	h.off(h.a)
	h.play(h.a, "A's own v3", false)
	h.play(h.b, "B's own v3", true)
	h.off(h.b)
	h.on(h.a)
	offers := h.check(h.a)
	if got := h.a.ReadSave("slot1.sav"); got != "A's own v3" {
		t.Fatalf("a save with changes of its own was replaced without asking: %q", got)
	}
	if len(offers) != 1 || !offers[0].Diverged {
		t.Errorf("offers = %+v, want B's save, marked as replacing progress made here", offers)
	}
	// And when both are on, neither takes the other's by itself.
	h.on(h.b)
	syncTo(h.a, h.game, h.b.NodeID())
	if a, b := h.a.ReadSave("slot1.sav"), h.b.ReadSave("slot1.sav"); a != "A's own v3" || b != "B's own v3" {
		t.Errorf("two saves changed apart were settled without asking: A %q, B %q", a, b)
	}
	if len(h.a.Daemon.P2P.Sync.ActiveConflicts())+len(h.b.Daemon.P2P.Sync.ActiveConflicts()) == 0 {
		t.Error("no conflict was raised over two saves changed apart")
	}
}

// Both played on after the hand-off, so they did part — from the save that
// went through the cloud.
func TestCloudHandoff_BothPlayingOnIsAConflict(t *testing.T) {
	h := newHandoff(t, "HandoffBoth")
	h.missOne(h.a, h.b)
	h.on(h.a)
	h.takeFromCloud("v3")
	h.off(h.a)
	h.play(h.a, "A's v4", false)
	h.play(h.b, "B's v4", false)
	h.on(h.a)
	h.on(h.b)
	syncTo(h.a, h.game, h.b.NodeID())
	if a, b := h.a.ReadSave("slot1.sav"), h.b.ReadSave("slot1.sav"); a != "A's v4" || b != "B's v4" {
		t.Errorf("two saves changed apart were settled without asking: A %q, B %q", a, b)
	}
	if len(h.a.Daemon.P2P.Sync.ActiveConflicts())+len(h.b.Daemon.P2P.Sync.ActiveConflicts()) == 0 {
		t.Error("no conflict was raised over two saves changed apart")
	}
}

// A save somebody put back from their history is one the other device has
// carried on from, too. But going back was the point: it is not "behind".
func TestCloudHandoff_ASavePutBackOnPurposeIsNotTakenForAnOldOne(t *testing.T) {
	h := newHandoff(t, "HandoffRoll")
	h.play(h.a, "v2", true)
	h.reaches(h.b, "v2")
	// B keeps the snapshot it synced under the id A gave it.
	old, _, _ := h.a.Daemon.Store.GetCloudHead(h.game)
	h.play(h.a, "v3", true)
	h.reaches(h.b, "v3")

	h.off(h.a)
	h.off(h.b)
	h.b.API(http.MethodPost, "/api/games/"+h.game+"/rollback", map[string]any{"snapshotId": old.Snapshot}, nil)
	if got := h.b.ReadSave("slot1.sav"); got != "v2" {
		t.Fatalf("setup: going back to %s gave %q, want v2", old.Snapshot, got)
	}
	h.play(h.a, "v4", false)
	h.on(h.a)
	h.on(h.b)
	syncTo(h.a, h.game, h.b.NodeID())
	syncTo(h.b, h.game, h.a.NodeID())
	if a, b := h.a.ReadSave("slot1.sav"), h.b.ReadSave("slot1.sav"); a != "v4" || b != "v2" {
		t.Errorf("a save put back on purpose was settled without asking: A %q, B %q", a, b)
	}
	if len(h.a.Daemon.P2P.Sync.ActiveConflicts())+len(h.b.Daemon.P2P.Sync.ActiveConflicts()) == 0 {
		t.Error("nothing was asked")
	}
}

// The same with the other device's save in the cloud by the time this one
// looks. It carries on from the save gone back to, as that one was before
// this device had left it; it is not what comes after going back.
func TestCloudHandoff_ASavePutBackIsNotReplacedFromTheCloud(t *testing.T) {
	h := newHandoff(t, "HandoffBackCloud")
	h.play(h.a, "v2", true)
	h.reaches(h.b, "v2")
	old, _, _ := h.a.Daemon.Store.GetCloudHead(h.game)
	h.play(h.a, "v3", true)
	h.reaches(h.b, "v3")

	h.off(h.b)
	h.b.API(http.MethodPost, "/api/games/"+h.game+"/rollback", map[string]any{"snapshotId": old.Snapshot}, nil)
	if got := h.b.ReadSave("slot1.sav"); got != "v2" {
		t.Fatalf("setup: going back to %s gave %q, want v2", old.Snapshot, got)
	}
	h.play(h.a, "v4", true)
	h.off(h.a) // so that only the cloud can bring it
	h.on(h.b)
	var offers []daemon.CloudOffer
	testutil.WaitFor(15*time.Second, func() bool {
		offers = h.check(h.b)
		return len(offers) != 0 || h.b.ReadSave("slot1.sav") != "v2"
	})
	if got := h.b.ReadSave("slot1.sav"); got != "v2" {
		t.Errorf("the save put back was replaced from the cloud without asking: %q", got)
	} else if len(offers) != 1 || !offers[0].Diverged {
		t.Errorf("the other device's later save was not asked about: %+v", offers)
	}
}

// Once the other device has the save gone back to, what it makes from there
// does carry on from it, and is taken without a question.
func TestCloudHandoff_PlayingOnFromASavePutBackIsTaken(t *testing.T) {
	h := newHandoff(t, "HandoffBackOn")
	h.play(h.a, "v2", true)
	h.reaches(h.b, "v2")
	old, _, _ := h.a.Daemon.Store.GetCloudHead(h.game)
	h.play(h.a, "v3", true)
	h.reaches(h.b, "v3")

	h.b.API(http.MethodPost, "/api/games/"+h.game+"/rollback", map[string]any{"snapshotId": old.Snapshot}, nil)
	syncToEventually(h.b, h.game, h.a.NodeID())
	h.reaches(h.a, "v2")
	h.off(h.b)
	h.play(h.a, "v4", true)
	h.off(h.a)
	h.on(h.b)
	var offers []daemon.CloudOffer
	testutil.WaitFor(20*time.Second, func() bool {
		offers = h.check(h.b)
		return len(offers) != 0 || h.b.ReadSave("slot1.sav") == "v4"
	})
	if got := h.b.ReadSave("slot1.sav"); got != "v4" || len(offers) != 0 {
		t.Errorf("the save the other device carried on with was not taken: %q, asked %+v", got, offers)
	}
}

// Over the relay the two devices exchange the same records.
func TestCloudHandoff_OverTheRelay(t *testing.T) {
	relayURL := startRelay(t)
	a, b, game := pairedAndSynced(t, relayURL, "handoff-relay")
	shareCloud(t, a, b)
	h := &handoff{t: t, a: a, b: b, game: game}

	h.missOne(a, b)
	h.on(a)
	h.takeFromCloud("v3")
	h.play(a, "v4", true)
	h.on(b)
	h.reaches(b, "v4")
	syncToEventually(a, game, b.NodeID())
	syncToEventually(b, game, a.NodeID())
	h.noConflict("after both were back")
}

// Both devices had the same save before they were ever paired, each with a
// snapshot of its own of it: one save, two names. Whichever is played on
// carries on from both.
func TestCloudHandoff_TheSameSaveKeptOnBothBeforePairing(t *testing.T) {
	a := testutil.NewTestDaemon(t, "HandoffTwin-A")
	b := testutil.NewTestDaemon(t, "HandoffTwin-B")
	a.WriteSave("slot1.sav", "v1")
	b.WriteSave("slot1.sav", "v1")
	game := a.TrackGame("Twin Game")
	if id := b.TrackGame("Twin Game"); id != game {
		t.Fatalf("setup: tracked as %q and %q", game, id)
	}
	shareCloud(t, a, b)
	own := func(d *testutil.TestDaemon) string {
		rec, _, _ := d.Daemon.Store.GetCloudHead(game)
		return rec.Snapshot
	}
	if !testutil.WaitFor(30*time.Second, func() bool { return own(a) != "" && own(b) != "" && own(a) != own(b) }) {
		t.Fatalf("setup: the devices should each have a snapshot of their own, have %q and %q", own(a), own(b))
	}
	a.PairWith(b)
	syncTo(a, game, b.NodeID())
	syncTo(b, game, a.NodeID())
	testutil.SettleSync(t, game, a, b)
	h := &handoff{t: t, a: a, b: b, game: game}
	h.noConflict("on pairing")

	h.off(a)
	h.play(b, "v2", true)
	h.off(b)
	h.on(a)
	h.takeFromCloud("v2")
	h.play(a, "v3", true)
	h.on(b)
	h.reaches(b, "v3")
	syncTo(a, game, b.NodeID())
	h.noConflict("after both were back")
}

// A third device, paired with both, that got the save from B directly while A
// got it through the cloud. A and the third one last met on an older save, and
// neither has a record of the other holding this one.
func TestCloudHandoff_AThirdDeviceIsOnlyBehind(t *testing.T) {
	h := newHandoff(t, "HandoffTrio")
	c := testutil.NewTestDaemon(t, "HandoffTrio-C")
	c.PairWith(h.a)
	c.PairWith(h.b)
	restore := suppressSyncOnTrack(c)
	c.API(http.MethodPost, "/api/games", map[string]string{"name": "Pause Game", "savePath": c.SaveDir}, nil)
	restore()
	syncTo(c, h.game, h.a.NodeID())
	syncTo(c, h.game, h.b.NodeID())
	all := []*testutil.TestDaemon{h.a, h.b, c}
	testutil.SettleSync(t, h.game, all...)

	h.play(h.a, "v2", true)
	for _, d := range []*testutil.TestDaemon{h.b, c} {
		h.reaches(d, "v2")
	}
	testutil.SettleSync(t, h.game, all...)

	h.off(h.a)
	h.play(h.b, "v3", true)
	h.reaches(c, "v3")
	testutil.SettleSync(t, h.game, all...)
	h.off(h.b)
	h.off(c)

	h.on(h.a)
	h.takeFromCloud("v3")
	h.play(h.a, "v4", true)
	h.on(c)
	h.reaches(c, "v4")
	syncTo(h.a, h.game, c.NodeID())
	syncTo(c, h.game, h.a.NodeID())
	h.noConflict("after the third was back")
	for _, e := range c.Daemon.Log.History() {
		if strings.Contains(e.Message, "sync conflict on") {
			t.Errorf("the third device raised a conflict: %s", e.Message)
		}
	}
}

// A game with a second save location carries both through the cloud, and each
// location has a base of its own to go stale.
func TestCloudHandoff_EveryLocationOfTheGame(t *testing.T) {
	for _, tc := range []struct {
		name  string
		aNext bool
	}{{"this device plays on", true}, {"the other one plays on", false}} {
		t.Run(tc.name, func(t *testing.T) {
			a, b, game, aConfig, bConfig := twoLocationPair(t, "HandoffLoc", map[string]string{"settings.ini": "v1"})
			shareCloud(t, a, b)
			h := &handoff{t: t, a: a, b: b, game: game}
			both := func(d *testutil.TestDaemon, dir, content string, announced bool) {
				writeIn(t, dir, "settings.ini", content)
				h.play(d, content, announced)
			}
			holds := func(d *testutil.TestDaemon, dir, content string) {
				t.Helper()
				h.reaches(d, content)
				if !testutil.WaitFor(60*time.Second, func() bool { return readIn(dir, "settings.ini") == content }) {
					t.Fatalf("%s's second location has %q, want %q", d.Name(), readIn(dir, "settings.ini"), content)
				}
			}
			both(a, aConfig, "v2", true)
			holds(b, bConfig, "v2")
			testutil.SettleSync(t, game, a, b)
			h.off(a)
			both(b, bConfig, "v3", true)
			h.off(b)
			h.on(a)
			h.takeFromCloud("v3")
			holds(a, aConfig, "v3")
			if tc.aNext {
				both(a, aConfig, "v4", true)
				h.on(b)
				holds(b, bConfig, "v4")
			} else {
				both(b, bConfig, "v4", false)
				h.on(b)
				holds(a, aConfig, "v4")
			}
			syncTo(a, game, b.NodeID())
			syncTo(b, game, a.NodeID())
			h.noConflict("after both were back")
			for _, d := range []*testutil.TestDaemon{a, b} {
				if c := d.Daemon.P2P.Sync.ActiveRootConflicts(); len(c) != 0 {
					t.Errorf("%s has a conflict open in the second location: %+v", d.Name(), c)
				}
				for _, e := range d.Daemon.Log.History() {
					if strings.Contains(e.Message, "both devices changed the") {
						t.Errorf("%s raised a conflict in the second location: %s", d.Name(), e.Message)
					}
				}
			}
		})
	}
}

// Keeping the other device's version gives this one up. What is played here
// afterwards carries on from theirs and not from that, and says so.
func TestCloudHandoff_AfterKeepingTheirsTheRecordIsTheirs(t *testing.T) {
	h := newHandoff(t, "HandoffTheirs")
	h.off(h.a)
	h.off(h.b)
	h.play(h.a, "A's", false)
	h.play(h.b, "B's", false)
	given, _, _ := h.b.Daemon.Store.GetCloudHead(h.game)
	taken, _, _ := h.a.Daemon.Store.GetCloudHead(h.game)
	h.on(h.a)
	h.on(h.b)
	syncTo(h.b, h.game, h.a.NodeID())
	if len(h.b.Daemon.P2P.Sync.ActiveConflicts()) == 0 {
		t.Fatal("setup: no conflict to answer")
	}
	h.b.API(http.MethodPost, "/api/games/"+h.game+"/resolve-conflict", map[string]any{
		"peerId": h.a.NodeID(), "resolution": "keep-remote"}, nil)
	h.reaches(h.b, "A's")
	// The answer is done with when the conflict goes, a moment after the files
	// are in place.
	if !testutil.WaitFor(30*time.Second, func() bool { return len(h.b.Daemon.P2P.Sync.ActiveConflicts()) == 0 }) {
		t.Fatal("the conflict never went")
	}

	rec, _, _ := h.b.Daemon.Store.GetCloudHead(h.game)
	if rec.Snapshot != taken.Snapshot || rec.CarriesOnFrom(given.Snapshot) {
		t.Errorf("after keeping A's version B says it is at %+v, want A's %s and nothing of its own %s", rec, taken.Snapshot, given.Snapshot)
	}
	h.play(h.b, "B plays on", false)
	if rec, _, _ = h.b.Daemon.Store.GetCloudHead(h.game); !rec.CarriesOnFrom(taken.Snapshot) || rec.CarriesOnFrom(given.Snapshot) {
		t.Errorf("the next save says it carries on from %v, want A's %s and not the %s given up", rec.Chain, taken.Snapshot, given.Snapshot)
	}
}

// Two saves changed apart are asked about, and then come to be the same
// another way: copied across by hand here. There is nothing left to decide, and
// the question goes by itself.
func TestConflict_GoesOnceBothHoldTheSameSave(t *testing.T) {
	h := newHandoff(t, "HandoffSame")
	h.off(h.a)
	h.off(h.b)
	h.play(h.a, "A's", false)
	h.play(h.b, "B's", false)
	h.on(h.a)
	h.on(h.b)
	syncTo(h.b, h.game, h.a.NodeID())
	if len(h.b.Daemon.P2P.Sync.ActiveConflicts()) == 0 {
		t.Fatal("setup: no conflict was raised")
	}
	// Still there while the saves differ, however often it is looked at.
	syncTo(h.b, h.game, h.a.NodeID())
	if len(h.b.Daemon.P2P.Sync.ActiveConflicts()) == 0 {
		t.Fatal("the conflict went while there was still something to decide")
	}
	raised := 0
	for _, e := range h.b.Daemon.Log.History() {
		if strings.Contains(e.Message, "sync conflict on") {
			raised++
		}
	}
	if raised != 1 {
		t.Errorf("the conflict was raised %d times over the same two saves, want once", raised)
	}
	h.b.WriteSave("slot1.sav", "A's")
	if !testutil.WaitFor(60*time.Second, func() bool {
		syncTo(h.b, h.game, h.a.NodeID())
		syncTo(h.a, h.game, h.b.NodeID())
		return len(h.b.Daemon.P2P.Sync.ActiveConflicts())+len(h.a.Daemon.P2P.Sync.ActiveConflicts()) == 0
	}) {
		t.Error("the conflict stayed over two saves with nothing between them")
	}
	if a, b := h.a.ReadSave("slot1.sav"), h.b.ReadSave("slot1.sav"); a != "A's" || b != "A's" {
		t.Errorf("A has %q and B has %q", a, b)
	}
}

// A branch is another line of saves. The first one kept on it does not carry on
// from the branch left behind.
func TestCloudHandoff_ABranchStartsItsOwnRecord(t *testing.T) {
	a := testutil.NewTestDaemon(t, "HandoffBranch")
	useLocalCloud(t, a)
	a.WriteSave("slot1.sav", "main")
	game := a.TrackGame("Branch Game")
	h := &handoff{t: t, a: a, b: a, game: game}
	h.play(a, "main 2", true)
	before, _, _ := a.Daemon.Store.GetCloudHead(game)
	a.API(http.MethodPost, "/api/games/"+game+"/branch", map[string]any{"name": "other"}, nil)
	a.API(http.MethodPost, "/api/games/"+game+"/branch/switch", map[string]any{"name": "other"}, nil)
	if g, _ := a.Daemon.Store.GetGame(game); g.ActiveBranch != "other" {
		t.Fatalf("setup: still on branch %q", g.ActiveBranch)
	}
	h.play(a, "other 1", true)
	rec, _, _ := a.Daemon.Store.GetCloudHead(game)
	if rec.CarriesOnFrom(before.Snapshot) {
		t.Errorf("the first save on the new branch claims to carry on from %s, on the branch left: %v", before.Snapshot, rec.Chain)
	}
}

// Take snapshot, pressed on a save that has just come from the other device,
// keeps another copy of that save. It is not progress made here.
func TestCloudHandoff_ASnapshotTakenInBetweenIsNotProgress(t *testing.T) {
	h := newHandoff(t, "HandoffSnap")
	h.play(h.b, "v2", true)
	h.reaches(h.a, "v2")
	h.a.API(http.MethodPost, "/api/games/"+h.game+"/snapshot", map[string]any{"comment": "just in case"}, nil)
	testutil.SettleSync(t, h.game, h.a, h.b)
	h.off(h.a)
	h.play(h.b, "v3", true)
	h.off(h.b)
	h.on(h.a)
	h.takeFromCloud("v3")
}

// A location given a new folder after the save came from the cloud holds none
// of the files the other device has, and nobody deleted them. They used to be
// taken for deleted here, and the deletions sent to the other device.
func TestCloudHandoff_ALocationGivenANewFolderDeletesNothing(t *testing.T) {
	a, b, game, aConfig, bConfig := twoLocationPair(t, "HandoffRemap", map[string]string{"settings.ini": "v1", "keys.cfg": "k1"})
	shareCloud(t, a, b)
	h := &handoff{t: t, a: a, b: b, game: game}
	writeIn(t, aConfig, "settings.ini", "v2")
	h.play(a, "v2", true)
	h.reaches(b, "v2")
	if !testutil.WaitFor(60*time.Second, func() bool { return readIn(bConfig, "settings.ini") == "v2" }) {
		t.Fatal("setup: the second location never reached B")
	}
	testutil.SettleSync(t, game, a, b)
	h.off(a)
	writeIn(t, bConfig, "settings.ini", "v3")
	h.play(b, "v3", true)
	h.off(b)
	h.on(a)
	h.takeFromCloud("v3")

	h.off(a)
	fresh := extraDir(t, a, "config-elsewhere")
	writeIn(t, fresh, "new.ini", "only in the new folder")
	a.API(http.MethodDelete, "/api/games/"+game+"/roots/config", nil, nil)
	addRoot(t, a, game, "config", fresh)
	h.play(a, "v4", false)

	h.on(a)
	h.on(b)
	for range 2 {
		syncTo(a, game, b.NodeID())
		syncTo(b, game, a.NodeID())
		testutil.SettleSync(t, game, a, b)
	}
	for rel, want := range map[string]string{"settings.ini": "v3", "keys.cfg": "k1"} {
		if got := readIn(bConfig, rel); got != want {
			t.Errorf("B's %s is %q, want %q: a folder A had only just been given was read as A deleting its files", rel, got, want)
		}
	}
}

// The same for the game's main folder, pointed somewhere else.
func TestCloudHandoff_TheGameGivenAnotherFolderDeletesNothing(t *testing.T) {
	a, b, game := pairAndTrack(t, "HandoffMoved", map[string]string{"slot1.sav": "v1", "slot2.sav": "second"})
	shareCloud(t, a, b)
	h := &handoff{t: t, a: a, b: b, game: game}
	h.missOne(a, b)
	h.on(a)
	h.takeFromCloud("v3")

	h.off(a)
	elsewhere := extraDir(t, a, "saves-elsewhere")
	writeIn(t, elsewhere, "slot1.sav", "another save")
	a.API(http.MethodPatch, "/api/games/"+game, map[string]any{"savePath": elsewhere}, nil)
	h.on(a)
	h.on(b)
	for range 2 {
		syncTo(a, game, b.NodeID())
		syncTo(b, game, a.NodeID())
		testutil.SettleSync(t, game, a, b)
	}
	for rel, want := range map[string]string{"slot1.sav": "v3", "slot2.sav": "second"} {
		if got := b.ReadSave(rel); got != want {
			t.Errorf("B's %s is %q, want %q: a folder A had only just been given was read as A's changes", rel, got, want)
		}
	}
}
