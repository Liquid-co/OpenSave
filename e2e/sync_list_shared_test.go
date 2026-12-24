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

// The files that shouldn't sync are one list for all the devices that sync a
// game. It was each device's own: a file excluded on one was still taken from
// there by the others, which then asked about it once a minute.

func listOf(d *testutil.TestDaemon, gameID string) string {
	var games map[string]struct {
		SyncIgnore string `json:"syncIgnore"`
	}
	d.API(http.MethodGet, "/api/games", nil, &games)
	return games[gameID].SyncIgnore
}

func hasList(d *testutil.TestDaemon, gameID, list string) {
	d.T.Helper()
	if !testutil.WaitFor(15*time.Second, func() bool { return listOf(d, gameID) == list }) {
		d.T.Fatalf("%s goes by the list %q, want %q", d.Name(), listOf(d, gameID), list)
	}
}

// listChangedBy is the device a game's history names for the latest change of
// the list, or "here".
func listChangedBy(d *testutil.TestDaemon, gameID string) string {
	d.T.Helper()
	var report activityReport
	d.API(http.MethodGet, "/api/activity", nil, &report)
	for _, it := range report.Items {
		if it.Kind == store.ActivitySyncList && it.GameID == gameID {
			if it.Device == "" {
				return "here"
			}
			return it.Device
		}
	}
	return ""
}

func keepsItsOwn(t *testing.T, gameID string, all ...*testutil.TestDaemon) {
	t.Helper()
	for _, d := range all {
		if got := d.ReadSave("pc.cfg"); got != "for "+d.Name() || hasConflict(d, gameID) {
			t.Errorf("%s: its settings file is %q, asked about: %v; want its own, and no question", d.Name(), got, hasConflict(d, gameID))
		}
	}
}

func oneListForBoth(t *testing.T, a, b *testutil.TestDaemon, gameID string) {
	testutil.SettleSync(t, gameID, a, b)
	setIgnore(t, a, gameID, "*.cfg")
	hasList(b, gameID, "*.cfg")
	for _, d := range []*testutil.TestDaemon{a, b} {
		d.WriteSave("pc.cfg", "for "+d.Name())
	}
	playedTo(t, b, gameID, "day 2")
	if !testutil.WaitFor(45*time.Second, func() bool { return a.ReadSave("slot1.sav") == "day 2" }) {
		t.Fatal("the save itself does not sync any more")
	}
	settled(t, gameID, a, b)
	keepsItsOwn(t, gameID, a, b)
	if x, y := listChangedBy(a, gameID), listChangedBy(b, gameID); x != "here" || y != a.Name() {
		t.Errorf("the histories say it was changed by %q and %q, want here and %s", x, y, a.Name())
	}

	// Taken off again, on the other device this time. The two versions were
	// never compared, so somebody is asked, and neither goes.
	setIgnore(t, b, gameID, "")
	hasList(a, gameID, "")
	if !testutil.WaitFor(30*time.Second, func() bool { return hasConflict(a, gameID) || hasConflict(b, gameID) }) {
		t.Error("nobody is asked which of the two settings files to keep")
	}
	for _, d := range []*testutil.TestDaemon{a, b} {
		if got := d.ReadSave("pc.cfg"); got != "for "+d.Name() {
			t.Errorf("%s: its settings file became %q unasked", d.Name(), got)
		}
	}
}

func TestSyncList_IsOneForBothDevices(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "ListShared", map[string]string{"slot1.sav": "one"})
	oneListForBoth(t, a, b, gameID)
}

func TestSyncList_IsOneForBothDevices_OverTheRelay(t *testing.T) {
	a, b, gameID := trackBothOverRelay(t, "ListSharedWan", map[string]string{"slot1.sav": "one"})
	oneListForBoth(t, a, b, gameID)
}

// The notice of a change can get lost, or find nobody. The next sync settles
// the list before it compares anything, whichever device starts it. The game
// does not sync by itself here, or the other device would soon start one too.
func listLearnedWithTheNextSync(t *testing.T, a, b *testutil.TestDaemon, gameID string, byA bool) {
	settled(t, gameID, a, b)
	turnAutoSync(a, gameID, false)
	follows(a, gameID, false)
	follows(b, gameID, false)
	if _, err := a.Daemon.ChangeSyncList(gameID, "*.cfg"); err != nil { // without a word
		t.Fatal(err)
	}
	for _, d := range []*testutil.TestDaemon{a, b} {
		d.WriteSave("pc.cfg", "for "+d.Name())
	}
	if got := listOf(b, gameID); got != "" {
		t.Fatalf("setup: B was told: %q", got)
	}
	by, other := b, a
	if byA {
		by, other = a, b
	}
	other.WriteSave("slot1.sav", "day 2") // so that by fetches it, and other has nothing to ask
	syncTo(by, gameID, other.NodeID())
	hasList(b, gameID, "*.cfg")
	if !testutil.WaitFor(15*time.Second, func() bool { return by.ReadSave("slot1.sav") == "day 2" }) {
		t.Errorf("the save did not come over: %q", by.ReadSave("slot1.sav"))
	}
	keepsItsOwn(t, gameID, a, b)
}

func TestSyncList_LearnedWithTheNextSync(t *testing.T) {
	for _, byA := range []bool{true, false} {
		t.Run(fmt.Sprintf("LAN, by the device that changed it: %v", byA), func(t *testing.T) {
			a, b, gameID := pairAndTrack(t, "ListLearned", map[string]string{"slot1.sav": "one"})
			listLearnedWithTheNextSync(t, a, b, gameID, byA)
		})
		t.Run(fmt.Sprintf("relay, by the device that changed it: %v", byA), func(t *testing.T) {
			a, b, gameID := trackBothOverRelay(t, "ListLearnedWan", map[string]string{"slot1.sav": "one"})
			listLearnedWithTheNextSync(t, a, b, gameID, byA)
		})
	}
}

// The device it was changed on is not there to ask, but another one knows.
func TestSyncList_LearnedFromAThirdDevice(t *testing.T) {
	all, gameID := manyDevices(t, "ListThree", 3)
	a, b, c := all[0], all[1], all[2]
	settled(t, gameID, all...)
	outOfReach(a, c)
	outOfReach(c, a)
	setIgnore(t, a, gameID, "*.cfg")
	hasList(b, gameID, "*.cfg")
	c.WriteSave("pc.cfg", "for "+c.Name())
	c.WriteSave("slot1.sav", "day 2")
	hasList(c, gameID, "*.cfg")
	if !testutil.WaitFor(45*time.Second, func() bool { return b.ReadSave("slot1.sav") == "day 2" }) {
		t.Errorf("C's save did not reach B: %q", b.ReadSave("slot1.sav"))
	}
	if got := b.ReadSave("pc.cfg"); got != "" {
		t.Errorf("C's settings file reached B: %q", got)
	}
}

// Lists from before they were shared: a device without one takes the other's,
// and two that differ both stay until somebody changes either.
func TestSyncList_FromBeforeItWasShared(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "ListBefore", map[string]string{"slot1.sav": "one"})
	settled(t, gameID, a, b)
	had := func(d *testutil.TestDaemon, list string) {
		t.Helper()
		if err := d.Daemon.Store.SetSyncIgnoreForTest(gameID, list, 0); err != nil {
			t.Fatal(err)
		}
	}
	had(a, "*.cfg")
	syncTo(b, gameID, a.NodeID())
	hasList(b, gameID, "*.cfg")
	had(b, "")
	syncTo(a, gameID, b.NodeID())
	hasList(b, gameID, "*.cfg")

	had(b, "*.log")
	syncTo(a, gameID, b.NodeID())
	syncTo(b, gameID, a.NodeID())
	settled(t, gameID, a, b)
	if x, y := listOf(a, gameID), listOf(b, gameID); x != "*.cfg" || y != "*.log" {
		t.Errorf("two lists from before became %q and %q", x, y)
	}
	setIgnore(t, b, gameID, "*.log\n*.cfg")
	hasList(a, gameID, "*.log\n*.cfg")
}

// Added on a second device, a game goes by the list it has on the first one
// before its files are compared.
func TestSyncList_AddedOnASecondDevice(t *testing.T) {
	a := testutil.NewTestDaemon(t, "ListAdded-A")
	b := testutil.NewTestDaemon(t, "ListAdded-B")
	a.PairWith(b)
	a.WriteSave("slot1.sav", "one")
	restore := suppressSyncOnTrack(a)
	gameID := a.TrackGame("ListAdded")
	restore()
	setIgnore(t, a, gameID, "*.cfg")
	for _, d := range []*testutil.TestDaemon{a, b} {
		d.WriteSave("pc.cfg", "for "+d.Name())
	}
	b.WriteSave("slot1.sav", "one")
	b.TrackGame("ListAdded")
	hasList(b, gameID, "*.cfg")
	settled(t, gameID, a, b)
	keepsItsOwn(t, gameID, a, b)
	if got := listOf(a, gameID); got != "*.cfg" {
		t.Errorf("the first device's list became %q", got)
	}
}

// Changed on all of them at once: they end with the same one.
func TestSyncList_ChangedOnSeveralAtOnce(t *testing.T) {
	all, gameID := manyDevices(t, "ListAtOnce", 3)
	for round := range 3 {
		done := make(chan struct{})
		for i, d := range all {
			go func() {
				defer func() { done <- struct{}{} }()
				d.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{"syncIgnore": fmt.Sprintf("*.r%d-%d", round, i)}, nil)
			}()
		}
		for range all {
			<-done
		}
		same := func() bool {
			return listOf(all[0], gameID) == listOf(all[1], gameID) && listOf(all[1], gameID) == listOf(all[2], gameID)
		}
		if !testutil.WaitFor(20*time.Second, same) {
			t.Fatalf("they go by %q, %q and %q", listOf(all[0], gameID), listOf(all[1], gameID), listOf(all[2], gameID))
		}
		if !strings.HasPrefix(listOf(all[0], gameID), fmt.Sprintf("*.r%d-", round)) {
			t.Errorf("round %d: they go by %q", round, listOf(all[0], gameID))
		}
	}
}

// A game that does not sync by itself has the same list on all devices too.
func TestSyncList_WithAutoSyncOff(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "ListAutoOff", map[string]string{"slot1.sav": "one"})
	settled(t, gameID, a, b)
	turnAutoSync(a, gameID, false)
	follows(b, gameID, false)
	a.WriteSave("slot1.sav", "day 2")
	setIgnore(t, a, gameID, "*.cfg")
	hasList(b, gameID, "*.cfg")
	b.Daemon.P2P.SyncAllGames(context.Background())
	time.Sleep(syncSettleWindow)
	if got := b.ReadSave("slot1.sav"); got != "one" {
		t.Errorf("a new list had the save sync by itself: %q", got)
	}
}

// Anything on this computer can reach the port the devices talk on. Only a
// paired device, which signs, has a say.
func TestSyncList_OnlyAPairedDeviceHasASay(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "ListUnsigned", map[string]string{"slot1.sav": "one"})
	settled(t, gameID, a, b)
	res, err := http.Post("http://"+a.Addr+"/api/p2p/sync-list", "application/json",
		strings.NewReader(fmt.Sprintf(`{"peerId":%q,"gameId":%q,"list":"*","at":%d}`, b.NodeID(), gameID, int64(1)<<52)))
	if err != nil {
		t.Fatal(err)
	}
	said, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized || listOf(a, gameID) != "" {
		t.Errorf("an unsigned notice was answered %d %s, and the list is %q", res.StatusCode, said, listOf(a, gameID))
	}
}
