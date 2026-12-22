package e2e

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/testutil"
)

// "Sync automatically" is one switch for all the devices that sync a game.
// It was each device's own: turned off on one, the game went on syncing with
// that very device, because the others still had it on.

func turnAutoSync(d *testutil.TestDaemon, gameID string, on bool) {
	d.T.Helper()
	d.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{"autoSync": on}, nil)
}

func syncsByItself(d *testutil.TestDaemon, gameID string) bool {
	var games map[string]struct {
		AutoSync bool `json:"autoSync"`
	}
	d.API(http.MethodGet, "/api/games", nil, &games)
	return games[gameID].AutoSync
}

// follows waits for a device to have the switch, and to watch the save or not
// as it says.
func follows(d *testutil.TestDaemon, gameID string, on bool) {
	d.T.Helper()
	if !testutil.WaitFor(15*time.Second, func() bool {
		_, watching := d.Daemon.Watcher.Watching(gameID)
		return syncsByItself(d, gameID) == on && watching == on
	}) {
		_, watching := d.Daemon.Watcher.Watching(gameID)
		d.T.Fatalf("%s: the game syncs by itself: %v, its save is watched: %v; want both %v",
			d.Name(), syncsByItself(d, gameID), watching, on)
	}
}

// staysPut makes a change on one device, has both do their regular check, and
// expects it nowhere else.
func staysPut(t *testing.T, gameID, rel string, from, to *testutil.TestDaemon) {
	t.Helper()
	from.WriteSave(rel, "made on "+from.Name())
	time.Sleep(syncSettleWindow)
	for _, d := range []*testutil.TestDaemon{from, to} {
		d.Daemon.P2P.SyncAllGames(context.Background())
	}
	testutil.SettleSync(t, gameID, from, to)
	time.Sleep(syncSettleWindow)
	if got := to.ReadSave(rel); got != "" {
		t.Fatalf("%s went from %s to %s by itself", rel, from.Name(), to.Name())
	}
}

// settled waits for the devices to be done with each other: none is syncing,
// and what follows a sync is over too. A device that took files says so, and
// the other then asks about the game once more; turned in that moment, the
// switch goes along with the answer.
func settled(t *testing.T, gameID string, devices ...*testutil.TestDaemon) {
	t.Helper()
	testutil.SettleSync(t, gameID, devices...)
	time.Sleep(syncSettleWindow)
}

// goesOverWhenAsked presses "Sync now".
func goesOverWhenAsked(t *testing.T, gameID, rel string, by, from, to *testutil.TestDaemon) {
	t.Helper()
	other := to
	if by == to {
		other = from
	}
	syncTo(by, gameID, other.NodeID())
	if !testutil.WaitFor(45*time.Second, func() bool { return to.ReadSave(rel) == "made on "+from.Name() }) {
		t.Fatalf("asked for on %s, %s did not go from %s to %s", by.Name(), rel, from.Name(), to.Name())
	}
	testutil.SettleSync(t, gameID, from, to)
}

// turnedOffBy is the device a game's history names for turning it off, or
// "here".
func turnedOffBy(d *testutil.TestDaemon, gameID string) string {
	d.T.Helper()
	var report activityReport
	d.API(http.MethodGet, "/api/activity", nil, &report)
	for _, it := range report.Items {
		if it.Kind == store.ActivityAutoSyncOff && it.GameID == gameID {
			if it.Device == "" {
				return "here"
			}
			return it.Device
		}
	}
	return ""
}

func offOnOneIsOffOnTheOther(t *testing.T, a, b *testutil.TestDaemon, gameID string) {
	testutil.SettleSync(t, gameID, a, b)
	turnAutoSync(a, gameID, false)
	follows(b, gameID, false)

	staysPut(t, gameID, "a1.sav", a, b)
	goesOverWhenAsked(t, gameID, "a1.sav", a, a, b)
	staysPut(t, gameID, "b1.sav", b, a)
	goesOverWhenAsked(t, gameID, "b1.sav", a, b, a)
	if syncsByItself(a, gameID) || syncsByItself(b, gameID) {
		t.Fatal("asking for a sync turned automatic syncing on again")
	}

	// Both histories say who turned it off.
	if got := turnedOffBy(b, gameID); got != a.Name() {
		t.Errorf("B's history says it was turned off by %q, want %q", got, a.Name())
	}
	if got := turnedOffBy(a, gameID); got != "here" {
		t.Errorf("A's history says it was turned off by %q, want here", got)
	}

	// On again, from the other device this time.
	turnAutoSync(b, gameID, true)
	follows(a, gameID, true)
	a.WriteSave("a2.sav", "played on")
	if !testutil.WaitFor(60*time.Second, func() bool { return b.ReadSave("a2.sav") == "played on" }) {
		t.Error("on again, a change does not go over by itself")
	}
}

func TestAutoSync_OffOnOneDeviceIsOffOnTheOther(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "AutoShared", map[string]string{"slot1.sav": "one"})
	offOnOneIsOffOnTheOther(t, a, b, gameID)
}

func TestAutoSync_OffOnOneDeviceIsOffOnTheOther_OverTheRelay(t *testing.T) {
	a, b, gameID := trackBothOverRelay(t, "AutoSharedWan", map[string]string{"slot1.sav": "one"})
	offOnOneIsOffOnTheOther(t, a, b, gameID)
}

// The notice of a change can get lost. The next request for the game's files
// makes up for it, whichever device makes it: the request says how it is on
// the device that asks, and the answer how it is on the other.
func toldByARequestAndByItsAnswer(t *testing.T, a, b *testutil.TestDaemon, gameID string) {
	settled(t, gameID, a, b)
	withoutAWord := func(on bool) {
		t.Helper()
		if err := a.Daemon.Store.SetAutoSync(gameID, on); err != nil {
			t.Fatal(err)
		}
		if syncsByItself(b, gameID) == on {
			t.Fatal("setup: B was told")
		}
	}
	withoutAWord(false)
	b.Daemon.P2P.SyncAllGames(context.Background())
	if syncsByItself(b, gameID) {
		t.Fatal("B asked A, and did not learn from the answer that it is off")
	}
	withoutAWord(true)
	a.Daemon.P2P.SyncAllGames(context.Background())
	if !syncsByItself(b, gameID) {
		t.Fatal("A asked B, which did not learn from the request that it is on again")
	}
}

func TestAutoSync_ToldByARequestAndByItsAnswer(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "AutoTold", map[string]string{"slot1.sav": "one"})
	toldByARequestAndByItsAnswer(t, a, b, gameID)
}

func TestAutoSync_ToldByARequestAndByItsAnswer_OverTheRelay(t *testing.T) {
	a, b, gameID := trackBothOverRelay(t, "AutoToldWan", map[string]string{"slot1.sav": "one"})
	toldByARequestAndByItsAnswer(t, a, b, gameID)
}

// outOfReach has d find nobody where to is; the function returned undoes it.
func outOfReach(d, to *testutil.TestDaemon) (back func()) {
	d.T.Helper()
	at := func(port int) {
		d.T.Helper()
		p, err := d.Daemon.Store.GetPeer(to.NodeID())
		if err != nil {
			d.T.Fatal(err)
		}
		p.Port = port
		if err := d.Daemon.Store.UpdatePeer(p); err != nil {
			d.T.Fatal(err)
		}
	}
	at(1) // nothing listens there
	return func() { at(to.Port) }
}

// Turned off while the other device was away: it learns of it the moment the
// two talk, before a save moves — whichever of them starts.
func TestAutoSync_LearnedOnceBackTogether(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "AutoAway", map[string]string{"slot1.sav": "one"})
	settled(t, gameID, a, b)

	back := outOfReach(a, b)
	turnAutoSync(a, gameID, false)
	time.Sleep(syncSettleWindow)
	back()
	if !syncsByItself(b, gameID) {
		t.Fatal("setup: B was told")
	}
	// B plays on, and syncs by itself as far as it knows.
	b.WriteSave("b1.sav", "made on "+b.Name())
	follows(b, gameID, false)
	testutil.SettleSync(t, gameID, a, b)
	time.Sleep(syncSettleWindow)
	if got := a.ReadSave("b1.sav"); got != "" {
		t.Fatal("B's save reached A, where the game was set not to sync by itself")
	}
	goesOverWhenAsked(t, gameID, "b1.sav", b, b, a)
	settled(t, gameID, a, b)

	// On again the same way: A's own next sync brings B along.
	back = outOfReach(a, b)
	turnAutoSync(a, gameID, true)
	time.Sleep(syncSettleWindow)
	back()
	if syncsByItself(b, gameID) {
		t.Fatal("setup: B was told")
	}
	a.WriteSave("a1.sav", "played on")
	follows(b, gameID, true)
	if !testutil.WaitFor(60*time.Second, func() bool { return b.ReadSave("a1.sav") == "played on" }) {
		t.Error("on again, A's change does not go over by itself")
	}
}

// The device it was turned off on is not there to ask, but another one knows.
func TestAutoSync_LearnedFromAThirdDevice(t *testing.T) {
	a := testutil.NewTestDaemon(t, "AutoThree-A")
	b := testutil.NewTestDaemon(t, "AutoThree-B")
	c := testutil.NewTestDaemon(t, "AutoThree-C")
	a.PairWith(b)
	a.PairWith(c)
	b.PairWith(c)
	a.WriteSave("slot1.sav", "one")
	restore := suppressSyncOnTrack(a, b, c)
	gameID := a.TrackGame("AutoThree")
	b.TrackGame("AutoThree")
	c.TrackGame("AutoThree")
	restore()
	for _, d := range []*testutil.TestDaemon{b, c} {
		syncTo(a, gameID, d.NodeID())
		if !testutil.WaitFor(45*time.Second, func() bool { return d.ReadSave("slot1.sav") == "one" }) {
			t.Fatalf("setup: the save never reached %s", d.Name())
		}
	}
	settled(t, gameID, a, b, c)

	outOfReach(a, c)
	outOfReach(c, a)
	turnAutoSync(a, gameID, false)
	follows(b, gameID, false)
	if !syncsByItself(c, gameID) {
		t.Fatal("setup: C was told")
	}
	c.WriteSave("c1.sav", "made on "+c.Name())
	follows(c, gameID, false)
	testutil.SettleSync(t, gameID, b, c)
	time.Sleep(syncSettleWindow)
	if got := b.ReadSave("c1.sav"); got != "" {
		t.Error("C's save reached B, where the game was set not to sync by itself")
	}
}

// Devices that had it differently before they shared it: off on one is what
// somebody chose, on is only how every game starts.
func TestAutoSync_OffFromBeforeItWasShared(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "AutoBefore", map[string]string{"slot1.sav": "one"})
	testutil.SettleSync(t, gameID, a, b)
	if _, err := a.Daemon.Store.TakeAutoSync(gameID, store.AutoSync{On: false, At: 0}); err != nil {
		t.Fatal(err)
	}
	b.WriteSave("b1.sav", "made on "+b.Name())
	follows(b, gameID, false)
	testutil.SettleSync(t, gameID, a, b)
	time.Sleep(syncSettleWindow)
	if got := a.ReadSave("b1.sav"); got != "" {
		t.Error("B's save reached A, where the game was set not to sync by itself")
	}
}

// A game the other device does not have yet arrives there when somebody asks,
// and is as it is here.
func TestAutoSync_AGameThatArrivesHasIt(t *testing.T) {
	a := testutil.NewTestDaemon(t, "AutoArrive-A")
	b := testutil.NewTestDaemon(t, "AutoArrive-B")
	a.PairWith(b)
	a.WriteSave("slot1.sav", "one")
	restore := suppressSyncOnTrack(a, b)
	gameID := a.TrackGame("AutoArrive")
	restore()
	turnAutoSync(a, gameID, false)
	b.KnowPeersSaveFolder(a.SaveDir)
	syncTo(a, gameID, b.NodeID())
	if !testutil.WaitFor(20*time.Second, func() bool {
		_, err := b.Daemon.Store.GetGame(gameID)
		return err == nil
	}) {
		t.Fatal("setup: the game never arrived on B")
	}
	follows(b, gameID, false)
}

// Added on a second device by hand, it is as it is on the first one: nothing
// comes over until somebody asks for it.
func TestAutoSync_AddedOnASecondDevice(t *testing.T) {
	a := testutil.NewTestDaemon(t, "AutoAdded-A")
	b := testutil.NewTestDaemon(t, "AutoAdded-B")
	a.PairWith(b)
	a.WriteSave("slot1.sav", "made on "+a.Name())
	restore := suppressSyncOnTrack(a)
	gameID := a.TrackGame("AutoAdded")
	restore()
	turnAutoSync(a, gameID, false)
	b.TrackGame("AutoAdded")
	follows(b, gameID, false)
	testutil.SettleSync(t, gameID, a, b)
	time.Sleep(syncSettleWindow)
	if got := b.ReadSave("slot1.sav"); got != "" {
		t.Fatal("the save came over by itself")
	}
	goesOverWhenAsked(t, gameID, "slot1.sav", b, a, b)
}

// What nobody pressed anything for leaves the game alone too: "Sync all", and
// a sync the Steam Deck plugin or "opensave wrap" starts as a game starts.
func TestAutoSync_SyncAllAndLaunchesLeaveItAlone(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "AutoLaunch", map[string]string{"slot1.sav": "one"})
	testutil.SettleSync(t, gameID, a, b)
	skipped := func(d *testutil.TestDaemon, how string) {
		t.Helper()
		var all struct {
			Results map[string]struct {
				Status string `json:"status"`
			} `json:"results"`
		}
		var one struct {
			Skipped bool `json:"skipped"`
		}
		if how == "all" {
			d.API(http.MethodPost, "/api/games/sync-all", map[string]any{}, &all)
		} else {
			d.API(http.MethodPost, "/api/games/"+gameID+"/sync", map[string]any{"automatic": true}, &one)
		}
		if !one.Skipped && all.Results[gameID].Status != "skipped" {
			t.Errorf("%s, %s: not skipped: %+v %+v", d.Name(), how, all, one)
		}
	}
	for _, how := range []string{"all", "launch"} {
		// Not known here yet: the other device says so as it is asked.
		settled(t, gameID, a, b)
		back := outOfReach(a, b)
		turnAutoSync(a, gameID, false)
		time.Sleep(syncSettleWindow)
		back()
		if !syncsByItself(b, gameID) {
			t.Fatal("setup: B was told")
		}
		skipped(b, how)
		follows(b, gameID, false)
		// And known.
		skipped(b, how)
		skipped(a, how)
		turnAutoSync(a, gameID, true)
		follows(b, gameID, true)
	}
	b.WriteSave("b1.sav", "made on "+b.Name())
	b.API(http.MethodPost, "/api/games/"+gameID+"/sync", map[string]any{"automatic": true}, nil)
	if !testutil.WaitFor(45*time.Second, func() bool { return a.ReadSave("b1.sav") != "" }) {
		t.Error("on, a sync at a game's start brought nothing over")
	}
}

// Anything on this computer can reach the port the devices talk on, a page in
// a browser included. Only a paired device, which signs, has a say.
func TestAutoSync_OnlyAPairedDeviceHasASay(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "AutoUnsigned", map[string]string{"slot1.sav": "one"})
	testutil.SettleSync(t, gameID, a, b)
	const late = 1 << 52
	res, err := http.Get(fmt.Sprintf("http://%s/api/p2p/manifest/%s?autoSync=false&autoSyncAt=%d", a.Addr, gameID, late))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	res, err = http.Post("http://"+a.Addr+"/api/p2p/auto-sync", "application/json",
		strings.NewReader(fmt.Sprintf(`{"peerId":%q,"gameId":%q,"on":false,"at":%d}`, b.NodeID(), gameID, late)))
	if err != nil {
		t.Fatal(err)
	}
	said, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("an unsigned notice was answered %d %s, want 401", res.StatusCode, said)
	}
	if !syncsByItself(a, gameID) {
		t.Error("a request nobody signed turned automatic syncing off")
	}
}
