package e2e

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/cloud"
	"github.com/opensave/opensave/internal/daemon"
	"github.com/opensave/opensave/testutil"
)

// Two devices that never meet, sharing one cloud folder — the case the cloud
// mirror is for, and the one it could not serve while nothing read it back
// (GitHub issue #12). Real daemons: watchers snapshot the saves, uploads and
// announcements run in the background, and the answers go through the API the
// app and the CLI use.
func TestCloudReadback_OfferedThenFollowedAcrossDevices(t *testing.T) {
	desk := testutil.NewTestDaemon(t, "ReadbackDesk")
	deck := testutil.NewTestDaemon(t, "ReadbackDeck")
	dir := useLocalCloud(t, desk)
	deck.API(http.MethodPost, "/api/settings", map[string]any{
		"cloudSync": map[string]any{"enabled": true, "provider": "local", "url": dir},
	}, nil)

	deck.WriteSave("slot1.sav", "the deck's own start")
	game := deck.TrackGame("Readback Game")
	waitForHeads(t, dir, 1)

	desk.WriteSave("slot1.sav", "act 1")
	if id := desk.TrackGame("Readback Game"); id != game {
		t.Fatalf("the two devices track the game as %q and %q", game, id)
	}
	waitForHeads(t, dir, 2)

	var offers []daemon.CloudOffer
	deck.API(http.MethodPost, "/api/cloud/check", nil, &offers)
	if len(offers) != 1 || !offers[0].Diverged {
		t.Fatalf("offers = %+v, want the desktop's save, marked as replacing progress", offers)
	}
	if got := deck.ReadSave("slot1.sav"); got != "the deck's own start" {
		t.Fatalf("the deck's save changed before anyone said yes: %q", got)
	}

	deck.API(http.MethodPost, "/api/cloud/offers/accept",
		map[string]string{"gameId": game, "snapshotId": offers[0].SnapshotID}, nil)
	if got := deck.ReadSave("slot1.sav"); got != "act 1" {
		t.Fatalf("after bringing it here the deck's save is %q", got)
	}

	// The desktop plays on. Its watcher snapshots the change, uploads it and
	// announces it; the deck, whose save is the desktop's act 1, takes it
	// without being asked.
	desk.WriteSave("slot1.sav", "act 2")
	ok := testutil.WaitFor(60*time.Second, func() bool {
		deck.API(http.MethodPost, "/api/cloud/check", nil, &offers)
		return deck.ReadSave("slot1.sav") == "act 2"
	})
	if !ok {
		t.Fatalf("the deck never took the desktop's act 2; it has %q and was offered %+v",
			deck.ReadSave("slot1.sav"), offers)
	}
	if len(offers) != 0 {
		t.Errorf("a save that was taken is still offered: %+v", offers)
	}

	// And nothing bounces back to the desktop.
	var back []daemon.CloudOffer
	desk.API(http.MethodPost, "/api/cloud/check", nil, &back)
	if len(back) != 0 {
		t.Errorf("the desktop was offered its own save back: %+v", back)
	}
	if got := desk.ReadSave("slot1.sav"); got != "act 2" {
		t.Errorf("the desktop's save changed to %q", got)
	}
}

// Take snapshot is how somebody sends a save to a cloud they have just switched
// on, or to another one they have changed to. Nothing in the save has changed,
// so it goes by the snapshot taken before that, which that cloud never got: the
// copy went up and no other device was told of it.
func TestCloudReadback_ASaveSentUnchangedIsOffered(t *testing.T) {
	deck := testutil.NewTestDaemon(t, "UnchangedDeck")
	desk := testutil.NewTestDaemon(t, "UnchangedDesk")
	deck.WriteSave("slot1.sav", "the deck's own start")
	game := deck.TrackGame("Unchanged Game")
	testutil.WaitFor(20*time.Second, func() bool { return snapshotCount(t, deck, game) == 1 })
	desk.WriteSave("slot1.sav", "act 1")
	desk.TrackGame("Unchanged Game")
	testutil.WaitFor(20*time.Second, func() bool { return snapshotCount(t, desk, game) == 1 })

	for _, cloudFolder := range []string{"the first", "another"} {
		dir := useLocalCloud(t, desk)
		desk.API(http.MethodPost, "/api/games/"+game+"/snapshot", map[string]string{"comment": "send it"}, nil)
		waitForHeads(t, dir, 1)

		deck.API(http.MethodPost, "/api/settings", map[string]any{
			"cloudSync": map[string]any{"enabled": true, "provider": "local", "url": dir},
		}, nil)
		var offers []daemon.CloudOffer
		deck.API(http.MethodPost, "/api/cloud/check", nil, &offers)
		if len(offers) != 1 || offers[0].DeviceName == "" {
			t.Errorf("%s cloud: offers = %+v, want the desktop's save", cloudFolder, offers)
		}
	}
}

// Going back to an older save is newer than anything played before it, on
// whichever device. One that shares only the cloud goes by dates, and has to be
// asked about the save put back, although the snapshot itself is older than its
// own. From there the two carry on as with any other save.
func TestCloudReadback_ASavePutBackIsOffered(t *testing.T) {
	deck := testutil.NewTestDaemon(t, "PutBackDeck")
	desk := testutil.NewTestDaemon(t, "PutBackDesk")
	dir := useLocalCloud(t, desk)
	deck.API(http.MethodPost, "/api/settings", map[string]any{
		"cloudSync": map[string]any{"enabled": true, "provider": "local", "url": dir},
	}, nil)
	deck.WriteSave("slot1.sav", "the deck's own start")
	game := deck.TrackGame("Put Back Game")
	waitForHeads(t, dir, 1)
	desk.WriteSave("slot1.sav", "act 1")
	desk.TrackGame("Put Back Game")
	waitForHeads(t, dir, 2)
	var offers []daemon.CloudOffer
	takes := func(d *testutil.TestDaemon, want string) {
		t.Helper()
		if !testutil.WaitFor(60*time.Second, func() bool {
			d.API(http.MethodPost, "/api/cloud/check", nil, &offers)
			return d.ReadSave("slot1.sav") == want
		}) {
			t.Fatalf("%s has %q and was offered %+v, want %q taken without asking", d.Name(), d.ReadSave("slot1.sav"), offers, want)
		}
	}
	deck.API(http.MethodPost, "/api/cloud/check", nil, &offers)
	if len(offers) != 1 {
		t.Fatalf("setup: the deck is offered %+v", offers)
	}
	deck.API(http.MethodPost, "/api/cloud/offers/accept",
		map[string]string{"gameId": game, "snapshotId": offers[0].SnapshotID}, nil)
	time.Sleep(3 * time.Second)
	deck.WriteSave("slot1.sav", "act 2")
	takes(desk, "act 2")

	first, _, err := desk.Daemon.Store.GetCloudHead(game)
	if err != nil || len(first.Chain) < 2 {
		t.Fatalf("setup: the desktop's record is %+v (%v)", first, err)
	}
	act1 := first.Chain[0]
	desk.API(http.MethodPost, "/api/games/"+game+"/rollback", map[string]string{"snapshotId": act1}, nil)
	if got := desk.ReadSave("slot1.sav"); got != "act 1" {
		t.Fatalf("setup: the desktop went back to %q", got)
	}
	if !testutil.WaitFor(30*time.Second, func() bool {
		deck.API(http.MethodPost, "/api/cloud/check", nil, &offers)
		return len(offers) == 1
	}) {
		t.Fatal("the deck was never offered the save the desktop went back to")
	}
	if !offers[0].Diverged || deck.ReadSave("slot1.sav") != "act 2" {
		t.Errorf("offered %+v with %q on the deck, want to be asked before act 2 goes", offers[0], deck.ReadSave("slot1.sav"))
	}
	if rec, _, _ := desk.Daemon.Store.GetCloudHead(game); rec.Snapshot != act1 {
		t.Errorf("the save in use on the desktop is %s, want %s", rec.Snapshot, act1)
	}
	type copyThere struct {
		SnapshotID string
		Known      bool
	}
	var overview []struct {
		Current         string
		CurrentUploaded bool
		Copies          []copyThere
	}
	desk.API(http.MethodGet, "/api/cloud/overview", nil, &overview)
	if len(overview) != 1 || !overview[0].CurrentUploaded || overview[0].Current != act1 {
		t.Errorf("the desktop's list of what is in the cloud does not show its own save there: %+v", overview)
	} else if i := slices.IndexFunc(overview[0].Copies, func(c copyThere) bool {
		return c.SnapshotID == offers[0].SnapshotID
	}); i < 0 || !overview[0].Copies[i].Known {
		t.Errorf("the desktop does not know the copy it sent itself: %+v", overview[0].Copies)
	}

	deck.API(http.MethodPost, "/api/cloud/offers/accept",
		map[string]string{"gameId": game, "snapshotId": offers[0].SnapshotID}, nil)
	if got := deck.ReadSave("slot1.sav"); got != "act 1" {
		t.Fatalf("after bringing it here the deck's save is %q", got)
	}
	time.Sleep(3 * time.Second)
	desk.WriteSave("slot1.sav", "act 2 again")
	takes(deck, "act 2 again")
	time.Sleep(3 * time.Second)
	deck.WriteSave("slot1.sav", "act 3")
	takes(desk, "act 3")
}

// Bringing the newest copy here from the list of what is in the cloud is not
// going back: nothing goes up again, and nobody is offered what they have.
func TestCloudReadback_TheNewestCopyBroughtHereIsNotSentAgain(t *testing.T) {
	desk := testutil.NewTestDaemon(t, "NewestDesk")
	deck := testutil.NewTestDaemon(t, "NewestDeck")
	dir := useLocalCloud(t, desk)
	deck.WriteSave("slot1.sav", "the deck's own start")
	game := deck.TrackGame("Newest Game")
	testutil.WaitFor(20*time.Second, func() bool { return snapshotCount(t, deck, game) == 1 })
	desk.WriteSave("slot1.sav", "act 1")
	desk.TrackGame("Newest Game")
	waitForHeads(t, dir, 1)
	deck.API(http.MethodPost, "/api/settings", map[string]any{
		"cloudSync": map[string]any{"enabled": true, "provider": "local", "url": dir},
	}, nil)

	newest := cloudSnapshots(t, dir)[0]
	deck.API(http.MethodPost, "/api/cloud/restore/"+game, map[string]string{"fileName": newest}, nil)
	if got := deck.ReadSave("slot1.sav"); got != "act 1" {
		t.Fatalf("the deck's save is %q", got)
	}
	waitForHeads(t, dir, 2)
	time.Sleep(4 * time.Second)
	var offers []daemon.CloudOffer
	desk.API(http.MethodPost, "/api/cloud/check", nil, &offers)
	if n := snapshotCount(t, desk, game); n != 1 || len(offers) != 0 {
		t.Errorf("the desktop has %d snapshots and is offered %+v, want its own one and nothing", n, offers)
	}
}

// waitForHeads waits until the cloud folder holds announcements from n
// devices.
func waitForHeads(t *testing.T, dir string, n int) {
	t.Helper()
	ok := testutil.WaitFor(30*time.Second, func() bool {
		devices := map[string]bool{}
		for _, name := range cloudFiles(t, dir) {
			if _, dev, _, ok := cloud.ParseHeadFileName(name); ok {
				devices[dev] = true
			}
		}
		return len(devices) >= n
	})
	if !ok {
		t.Fatalf("the cloud folder never held heads from %d devices: %s", n, strings.Join(cloudFiles(t, dir), ", "))
	}
}

// Removing a game's cloud copies removes this device's announcement for it
// too. Left behind, it would describe for good a game this device no longer
// follows.
func TestCloudReadback_RemovingAGamesCloudCopiesRemovesItsHead(t *testing.T) {
	a := testutil.NewTestDaemon(t, "ReadbackUntrack")
	dir := useLocalCloud(t, a)
	a.WriteSave("slot1.sav", "progress")
	game := a.TrackGame("Untrack Game")
	waitForHeads(t, dir, 1)

	a.API(http.MethodPost, "/api/cloud/delete-game/"+game, map[string]any{}, nil)
	for _, name := range cloudFiles(t, dir) {
		if g, _, _, ok := cloud.ParseHeadFileName(name); ok && g == game {
			t.Errorf("%s is still in the cloud after the game's copies were removed", name)
		}
	}
}
