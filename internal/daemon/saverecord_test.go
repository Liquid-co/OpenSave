package daemon

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/cloud"
	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/store"
)

func (c *cloudDevice) head() store.CloudHead {
	c.t.Helper()
	rec, _, err := c.d.Store.GetCloudHead(cloudGame)
	if err != nil {
		c.t.Fatal(err)
	}
	return rec
}

// snapshotPath is where the snapshot this device's save is at is kept.
func (c *cloudDevice) snapshotPath() string {
	c.t.Helper()
	snap, err := c.d.Store.GetSnapshot(c.head().Snapshot)
	if err != nil {
		c.t.Fatal(err)
	}
	return snap.ZipPath
}

// syncedFrom puts another device's save in place the way a direct sync does:
// the files, the baseline the watcher would record for them, and the record
// the other device sent.
func (c *cloudDevice) syncedFrom(from *cloudDevice) {
	c.t.Helper()
	was := c.head().Snapshot
	c.write(from.saveIs())
	game, _ := c.d.Store.GetGame(cloudGame)
	hash, err := c.d.currentContentHash(game)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := c.d.Store.SetLastManifestHash(cloudGame, hash); err != nil {
		c.t.Fatal(err)
	}
	h := from.head()
	c.d.takeSaveRecord(cloudGame, was, syncengine.SaveRecord{
		Snapshot: h.Snapshot, Since: h.Since, Chain: h.Chain, Exact: true, PutBack: h.PutBack, Makers: h.Makers}, false)
	c.d.uploads.Wait(0)
}

// After a direct sync the save here is the other device's, and what a third
// one made from the save before it would replace that. It used to be taken
// without asking: the record still named the save from before the sync.
func TestCloudAsksAboutASaveMadeFromTheOneBeforeADirectSync(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	laptop := newCloudDevice(t, "Laptop", dir)

	desktop.play("act 1")
	deck.check() // each new here, so filled without asking
	laptop.check()
	if deck.saveIs() != "act 1" || laptop.saveIs() != "act 1" {
		t.Fatal("setup: the new devices were not filled from the cloud")
	}

	deck.play("the Deck's act 2")
	desktop.syncedFrom(deck)
	laptop.play("the laptop's act 2")

	offers := desktop.check()
	if got := desktop.saveIs(); got != "the Deck's act 2" {
		t.Fatalf("the save synced from the Deck was replaced without asking: %q", got)
	}
	if len(offers) != 1 || offers[0].DeviceName != "Laptop" || !offers[0].Diverged {
		t.Errorf("offers = %+v, want the laptop's, marked as replacing progress", offers)
	}
}

// And a save that carries on from the one synced is taken.
func TestCloudTakesASaveMadeFromTheOneSynced(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	desktop.play("act 1")
	deck.check()
	deck.play("act 2")
	desktop.syncedFrom(deck)
	deck.play("act 3")
	if offers := desktop.check(); len(offers) != 0 || desktop.saveIs() != "act 3" {
		t.Errorf("the Desktop has %q and was offered %+v, want act 3 without being asked", desktop.saveIs(), offers)
	}
}

// A save taken from the cloud says when it was made, not when it arrived: the
// device that made it may have played on in between, and that is still newer.
func TestCloudTakesTheNextSaveEvenIfMadeBeforeThisOneArrived(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	first := desktop.play("act 1")
	deck.check()

	rec := deck.head()
	if rec.Snapshot != first.ID || rec.PutBack || stampMillis(rec.Since) != snapMillis(first.ID) {
		t.Errorf("record = %+v, want %s as of when it was taken, and not as put back", rec, first.ID)
	}
	// What it carries on from comes with it.
	second := desktop.play("act 2")
	deck.check()
	if rec = deck.head(); rec.Snapshot != second.ID || !rec.CarriesOnFrom(first.ID) {
		t.Errorf("record = %+v, want %s carrying on from %s", rec, second.ID, first.ID)
	}
}

// A snapshot taken while the sync was finding the two alike is of a newer save
// than the one it found, and its record stands.
func TestTakeSaveRecord_ASnapshotTakenMeanwhileStands(t *testing.T) {
	c := newCloudDevice(t, "Desktop", t.TempDir())
	was := c.play("act 1").ID
	now := c.play("act 2").ID
	c.d.takeSaveRecord(cloudGame, was, syncengine.SaveRecord{Snapshot: "snap_5", Chain: []string{"snap_5"}}, false)
	if got := c.head().Snapshot; got != now {
		t.Errorf("the record moved to %q, over the snapshot %q taken since", got, now)
	}
	c.d.forgetSaveRecord(cloudGame, was)
	if got := c.head().Snapshot; got != now {
		t.Errorf("the record of %q was forgotten for a save already replaced", now)
	}
}

// Which device made each snapshot is known on every device the save went to.
func TestSaveRecord_SaysWhoMadeEachSnapshot(t *testing.T) {
	desktop, deck, laptop := newCloudDevice(t, "Desktop", t.TempDir()), newCloudDevice(t, "Steam Deck", t.TempDir()), newCloudDevice(t, "Laptop", t.TempDir())
	tag := func(c *cloudDevice) string {
		settings, err := c.d.Store.GetSettings()
		if err != nil {
			t.Fatal(err)
		}
		return store.MakerTag(settings.NodeID)
	}
	first := desktop.play("act 1").ID
	deck.syncedFrom(desktop)
	time.Sleep(2 * time.Millisecond) // an id of its own
	second := deck.play("act 2").ID
	laptop.syncedFrom(deck)
	want := map[string]string{first: tag(desktop), second: tag(deck)}
	if got := laptop.head().Makers; !reflect.DeepEqual(got, want) || tag(desktop) == tag(deck) {
		t.Errorf("made by %v, want %v", got, want)
	}
	// The same files under a name of its own too.
	third := desktop.play("act 2").ID
	was := laptop.head()
	desktop.d.takeSaveRecord(cloudGame, third, syncengine.SaveRecord{Snapshot: was.Snapshot, Chain: was.Chain, Makers: was.Makers}, true)
	want[third] = tag(desktop)
	if got := desktop.head().Makers; !reflect.DeepEqual(got, want) {
		t.Errorf("made by %v, want %v", got, want)
	}
}

// The same save kept here and there: it keeps the name of the copy here, which
// is the one the Backups page finds, and carries on from both.
func TestTakeSaveRecord_TheSameSaveUnderTwoNames(t *testing.T) {
	c := newCloudDevice(t, "Desktop", t.TempDir())
	mine := c.play("act 1").ID
	c.d.takeSaveRecord(cloudGame, mine, syncengine.SaveRecord{Snapshot: "snap_5", Chain: []string{"snap_4", "snap_5"}}, true)
	rec := c.head()
	if rec.Snapshot != mine || !reflect.DeepEqual(rec.Chain, []string{"snap_4", "snap_5", mine}) {
		t.Errorf("record = %+v, want %s carrying on from snap_4 and snap_5", rec, mine)
	}
	// Gone back to over there: it carries on from what that one does, and not
	// from what was played here before it arrived.
	next := c.play("act 2").ID
	c.d.takeSaveRecord(cloudGame, next, syncengine.SaveRecord{Snapshot: "snap_4", Chain: []string{"snap_4"}, PutBack: true}, true)
	if rec = c.head(); !rec.PutBack || !reflect.DeepEqual(rec.Chain, []string{"snap_4", next}) {
		t.Errorf("record = %+v, want %s carrying on from snap_4 alone, put back", rec, next)
	}
}

// And the other device's copy of it, taken a moment later, is not news here.
func TestCloudDoesNotOfferTheSameSaveUnderItsOtherName(t *testing.T) {
	dir := t.TempDir()
	deck := newCloudDevice(t, "Steam Deck", dir)
	desktop := newCloudDevice(t, "Desktop", dir)
	mine := deck.play("act 1").ID
	desktop.play("act 1")
	theirs := desktop.head()
	deck.d.takeSaveRecord(cloudGame, mine, syncengine.SaveRecord{Snapshot: theirs.Snapshot, Since: theirs.Since, Chain: theirs.Chain}, true)
	if offers := deck.check(); len(offers) != 0 {
		t.Errorf("offered the save it has: %+v", offers)
	}
}

// Given up for a save that came with no record, the old one is not carried on
// from — and an old save somewhere does not become news.
func TestForgetSaveRecord(t *testing.T) {
	c := newCloudDevice(t, "Desktop", t.TempDir())
	was := c.play("act 1").ID
	before := time.Now().Add(-time.Second)
	c.d.forgetSaveRecord(cloudGame, was)
	if rec := c.head(); rec.Snapshot != "" || stampMillis(rec.Since) < before.UnixMilli() {
		t.Errorf("record = %+v, want no snapshot as of now", rec)
	}
	next := c.play("act 2").ID
	if rec := c.head(); rec.CarriesOnFrom(was) || rec.Snapshot != next {
		t.Errorf("record = %+v, want %s carrying on from nothing", rec, next)
	}
}

// Going back to an old save is a decision, and the record says so until the
// save is played on.
func TestRestoreIsRecordedAsPutBack(t *testing.T) {
	c := newCloudDevice(t, "Desktop", t.TempDir())
	first := c.play("act 1")
	c.play("act 2")
	if _, err := c.d.Snapshots.Restore(cloudGame, first.ID); err != nil {
		t.Fatal(err)
	}
	if rec := c.head(); rec.Snapshot != first.ID || !rec.PutBack {
		t.Errorf("record = %+v, want %s, put back", rec, first.ID)
	}
	c.play("another act 2")
	if rec := c.head(); rec.PutBack {
		t.Errorf("record = %+v, still put back after playing on", rec)
	}
}

func TestJoinChains(t *testing.T) {
	got := joinChains("snap_4", []string{"snap_1", "snap_2"}, []string{"snap_2", "snap_3"}, []string{"snap_1"})
	if want := []string{"snap_2", "snap_3", "snap_1", "snap_4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("chain = %v, want %v", got, want)
	}
	var long []string
	for i := range cloud.MaxHeadChain * 2 {
		long = append(long, "snap_"+strconv.Itoa(i))
	}
	got = joinChains("snap_x", long)
	if len(got) != cloud.MaxHeadChain || got[len(got)-1] != "snap_x" || got[len(got)-2] != long[len(long)-1] {
		t.Errorf("a long chain keeps %d, ending %v; want the newest %d", len(got), got[len(got)-2:], cloud.MaxHeadChain)
	}
}

// A device waking up syncs and reads the cloud at once. The save a peer sends
// while the older one is still coming down from the cloud is what stays.
func TestCloudPullGivesWayToASyncThatFinishedFirst(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	desktop.play("act 1")
	deck.check()
	act2 := desktop.play("act 2")

	game, _ := deck.d.Store.GetGame(cloudGame)
	file := cloudSnapshotName(cloudGame, "main", act2.ID)
	err := deck.d.pullFromCloud(game, file, "Desktop", nil, func() error { return errSaveMoved })
	if !errors.Is(err, errSaveMoved) {
		t.Errorf("pull = %v, want it to give way", err)
	}
	if got := deck.saveIs(); got != "act 1" {
		t.Errorf("the save became %q though it was not to be replaced", got)
	}
	if _, err := deck.d.Store.GetSnapshot(act2.ID); err == nil {
		t.Error("the save not taken was kept as one this device has, and would never be offered again")
	}
	// Nothing of it left lying about, and the next check takes it.
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(deck.snapshotPath()), ".import-*"))
	if len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if offers := deck.check(); len(offers) != 0 || deck.saveIs() != "act 2" {
		t.Errorf("the next check left %q and offered %+v", deck.saveIs(), offers)
	}
}

// The check itself notices: a save that changed while the cloud's was on its
// way down is not replaced.
func TestCloudCheckLeavesASaveThatMovedMeanwhile(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	desktop.play("act 1")
	deck.check()
	desktop.play("act 2")
	for name, meanwhile := range map[string]func(){
		"played on": func() { deck.write("played on") },
		"synced": func() {
			deck.write("synced from a peer")
			game, _ := deck.d.Store.GetGame(cloudGame)
			hash, _ := deck.d.currentContentHash(game)
			_ = deck.d.Store.SetLastManifestHash(cloudGame, hash)
			deck.d.takeSaveRecord(cloudGame, deck.head().Snapshot, syncengine.SaveRecord{
				Snapshot: "snap_7", Since: nowStamp(), Chain: []string{"snap_7"}}, false)
		},
	} {
		rec, game := deck.head(), func() store.Game { g, _ := deck.d.Store.GetGame(cloudGame); return g }()
		was := deck.saveIs()
		meanwhile()
		if err := deck.d.stillAsDecided(game, rec, true); !errors.Is(err, errSaveMoved) {
			t.Errorf("%s: a save that moved was still to be replaced (%v)", name, err)
		}
		// Back as it was, for the next.
		deck.write(was)
		hash, _ := deck.d.currentContentHash(game)
		_ = deck.d.Store.SetLastManifestHash(cloudGame, hash)
		if err := deck.d.Store.SetCloudHead(rec); err != nil {
			t.Fatal(err)
		}
		if err := deck.d.stillAsDecided(game, rec, true); err != nil {
			t.Errorf("%s: a save as it was counts as moved (%v)", name, err)
		}
	}
}

// An offer is over once the save offered has come by a direct sync.
func TestCloudOfferGoesWhenTheSaveArrivesBySync(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	deck.play("the deck's own")
	offered := desktop.play("act 1")
	if offers := deck.check(); len(offers) != 1 {
		t.Fatalf("setup: offers = %+v", offers)
	}
	desktop.play("act 2")
	deck.syncedFrom(desktop)
	if offers := deck.d.CloudOffers(); len(offers) != 0 {
		t.Errorf("still offered: %+v", offers)
	}
	if err := deck.d.AcceptCloudOffer(cloudGame, offered.ID); !errors.Is(err, ErrCloudOfferGone) {
		t.Errorf("accepting it after that = %v, want it gone", err)
	}
	if got := deck.saveIs(); got != "act 2" {
		t.Errorf("the save became %q", got)
	}
}

// While a sync of the game is running nothing is restored over it, whatever
// the cloud holds: what the sync brings is not known yet.
func TestCloudCheckGivesWayToARunningSync(t *testing.T) {
	wait, again := cloudPullWait, cloudRecheckDelay
	cloudPullWait, cloudRecheckDelay = 10*time.Millisecond, time.Hour
	t.Cleanup(func() { cloudPullWait, cloudRecheckDelay = wait, again })

	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	desktop.play("act 1")
	deck.check()
	desktop.play("act 2")

	// A peer that is asked for the save and takes its time.
	asked, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		once.Do(func() { close(asked) })
		<-release
		w.WriteHeader(http.StatusNotFound)
	}))
	defer peer.Close()
	host, port, _ := net.SplitHostPort(peer.Listener.Addr().String())
	portNum, _ := strconv.Atoi(port)
	synced := make(chan struct{})
	go func() {
		defer close(synced)
		_, _ = deck.d.P2P.Sync.SyncGame(context.Background(), cloudGame,
			[]syncengine.Peer{{ID: "node_slow", Name: "Slow", Address: host, Port: portNum}})
	}()
	<-asked

	offers := deck.check()
	if got := deck.saveIs(); got != "act 1" || len(offers) != 0 {
		t.Errorf("under a running sync the save became %q and %+v was offered", got, offers)
	}
	close(release)
	<-synced
	if offers := deck.check(); deck.saveIs() != "act 2" || len(offers) != 0 {
		t.Errorf("after the sync the check left %q and offered %+v, want act 2", deck.saveIs(), offers)
	}
}

// A game being played keeps the save it was started with, whether or not its
// files are open: what it writes next comes from that one. Taken afterwards.
func TestCloudLeavesAGameBeingPlayedAlone(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	desktop.play("act 1")
	deck.check()
	desktop.play("act 2")
	rec := deck.head()
	game, _ := deck.d.Store.GetGame(cloudGame)

	playing := true
	deck.d.P2P.Sync.Playing = func(string) bool { return playing }
	if offers := deck.check(); deck.saveIs() != "act 1" || len(offers) != 0 {
		t.Errorf("under a running game the save became %q and %+v was offered", deck.saveIs(), offers)
	}
	// Started while the save was on its way down.
	if err := deck.d.stillAsDecided(game, rec, true); !errors.Is(err, errSaveMoved) {
		t.Errorf("a game started meanwhile did not stop it: %v", err)
	}
	playing = false
	if offers := deck.check(); deck.saveIs() != "act 2" || len(offers) != 0 {
		t.Errorf("after the session the check left %q and offered %+v, want act 2", deck.saveIs(), offers)
	}
}

// An offer accepted under a running game waits, and is still there after.
func TestCloudOfferIsNotTakenUnderARunningGame(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	deck.play("the deck's own")
	offered := desktop.play("act 1")
	deck.check()

	playing := true
	deck.d.P2P.Sync.Playing = func(string) bool { return playing }
	err := deck.d.AcceptCloudOffer(cloudGame, offered.ID)
	if err == nil || !strings.Contains(err.Error(), "close the game") || deck.saveIs() != "the deck's own" {
		t.Errorf("accepting = %v, and the save is %q; want to be told to close the game", err, deck.saveIs())
	}
	// Nor is it asked in the middle of a game.
	if offers := deck.check(); len(offers) != 0 {
		t.Errorf("asked during the game: %+v", offers)
	}
	playing = false
	if offers := deck.check(); len(offers) != 1 {
		t.Errorf("not asked again after it: %+v", offers)
	}
	if err := deck.d.AcceptCloudOffer(cloudGame, offered.ID); err != nil || deck.saveIs() != "act 1" {
		t.Errorf("accepting after the game closed = %v, and the save is %q", err, deck.saveIs())
	}
}

// Another snapshot of a save that has not changed is not a new save: taken by
// hand, or by the watcher over the files a sync had just written. The device
// the save came from carries on from it all the same.
func TestASnapshotOfAnUnchangedSaveIsNotANewOne(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	desktop.play("act 1")
	deck.check()
	at := deck.head()

	time.Sleep(5 * time.Millisecond)
	if _, err := deck.d.Snapshots.Create(cloudGame, "just in case", false); err != nil {
		t.Fatal(err)
	}
	deck.d.uploads.Wait(0)
	if rec := deck.head(); rec.Snapshot != at.Snapshot {
		t.Errorf("the record moved from %s to %s, over a save that did not change", at.Snapshot, rec.Snapshot)
	}
	desktop.play("act 2")
	if offers := deck.check(); len(offers) != 0 || deck.saveIs() != "act 2" {
		t.Errorf("the Deck has %q and was offered %+v, want act 2 without being asked", deck.saveIs(), offers)
	}
	// And a save that did change is one.
	if now := deck.play("act 3").ID; deck.head().Snapshot != now {
		t.Errorf("the record stayed at %s over a new save, want %s", deck.head().Snapshot, now)
	}
}
