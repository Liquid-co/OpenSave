package daemon

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/cloud"
	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
	"golang.org/x/net/webdav"
)

// keeping sets how many automatic snapshots the device keeps here and, as
// store.Settings.CloudKeep has it, in the cloud.
func (c *cloudDevice) keeping(here, inCloud int) {
	c.t.Helper()
	game, err := c.d.Store.GetGame(cloudGame)
	if err != nil {
		c.t.Fatal(err)
	}
	game.MaxSnapshots = here
	if err := c.d.Store.UpdateGame(game); err != nil {
		c.t.Fatal(err)
	}
	settings, err := c.d.Store.GetSettings()
	if err != nil {
		c.t.Fatal(err)
	}
	settings.CloudKeep = inCloud
	if err := c.d.Store.UpdateSettings(settings); err != nil {
		c.t.Fatal(err)
	}
}

// byHand takes a snapshot the way the button does.
func (c *cloudDevice) byHand(comment string) store.Snapshot {
	c.t.Helper()
	time.Sleep(5 * time.Millisecond)
	c.write(comment)
	snap, err := c.d.Snapshots.Create(cloudGame, comment, false)
	if err != nil {
		c.t.Fatal(err)
	}
	c.d.uploads.Wait(0)
	return snap
}

func (c *cloudDevice) plays(n int, what string) []store.Snapshot {
	c.t.Helper()
	var snaps []store.Snapshot
	for i := 1; i <= n; i++ {
		snaps = append(snaps, c.play(fmt.Sprintf("%s %d", what, i)))
	}
	return snaps
}

// copiesIn lists the snapshots in a cloud folder, oldest first.
func copiesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range entries {
		if _, _, id, ok := snapshot.ParseExportEntryName(e.Name()); ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func idsOf(snaps ...store.Snapshot) []string {
	var ids []string
	for _, s := range snaps {
		ids = append(ids, s.ID)
	}
	sort.Strings(ids)
	return ids
}

func wantCopies(t *testing.T, dir, when string, want ...store.Snapshot) {
	t.Helper()
	got := copiesIn(t, dir)
	if strings.Join(got, " ") != strings.Join(idsOf(want...), " ") {
		t.Fatalf("%s the cloud has\n  %v\nwant\n  %v", when, got, idsOf(want...))
	}
}

// Two devices share one cloud folder. A device's clean-up there took every copy
// it had no snapshot of for an old automatic one of its own, so once it had sent
// enough newer ones it deleted the other device's: the ones somebody took by
// hand, and the save the other was at.
func TestCloudCleanUpLeavesOtherDevicesCopies(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	desktop.keeping(3, store.CloudKeepLikeHere)

	decks := deck.plays(2, "on the deck")
	decks = append(decks, deck.byHand("before the boss"))
	own := desktop.plays(6, "on the desktop")

	wantCopies(t, dir, "after the Desktop's clean-up", append(decks, own[3:]...)...)
}

// A new PC, given the folder the old one backed up to with a version that said
// nothing about itself there. What is in it is the old PC's, all of it, and all
// there is left of it.
func TestCloudCleanUpLeavesAnOldPCsCopies(t *testing.T) {
	dir := t.TempDir()
	old := []string{"snap_1700000000001", "snap_1700000000002", "snap_1700000000003"}
	for _, id := range old {
		writeZip(t, filepath.Join(dir, cloudSnapshotName(cloudGame, "main", id)), "user1.dat", "years of play")
	}
	pc := newCloudDevice(t, "New PC", dir)
	pc.keeping(1, store.CloudKeepLikeHere)

	own := pc.plays(3, "starting over")

	wantCopies(t, dir, "after the new PC's clean-up", append([]store.Snapshot{{ID: old[0]}, {ID: old[1]}, {ID: old[2]}}, own[2])...)
}

// A device goes on looking after the copies it sent once the snapshots they are
// of are pruned here, and after the game was untracked and tracked again.
func TestCloudCleanUpGoesOnAfterTheSnapshotsAreGoneHere(t *testing.T) {
	dir := t.TempDir()
	pc := newCloudDevice(t, "Desktop", dir)
	pc.keeping(2, store.CloudKeepAll)
	first := pc.plays(5, "before")
	wantCopies(t, dir, "keeping them all,", first...)

	game, err := pc.d.Store.GetGame(cloudGame)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.d.UntrackGame(cloudGame); err != nil {
		t.Fatal(err)
	}
	if err := pc.d.Store.CreateGame(game); err != nil {
		t.Fatal(err)
	}
	pc.keeping(2, store.CloudKeepLikeHere)
	again := pc.plays(2, "after")

	wantCopies(t, dir, "once two are kept,", again...)
}

// Pinned here, a snapshot stays for good and costs the others no place. The
// cloud counted it, and deleted it, like any other.
func TestCloudCleanUpKeepsPinnedSnapshots(t *testing.T) {
	dir := t.TempDir()
	pc := newCloudDevice(t, "Desktop", dir)
	pc.keeping(2, store.CloudKeepLikeHere)

	pinned := pc.play("the good ending")
	if err := pc.d.Store.SetSnapshotPinned(pinned.ID, true); err != nil {
		t.Fatal(err)
	}
	own := pc.plays(4, "later")

	wantCopies(t, dir, "after the clean-up", pinned, own[2], own[3])
}

// The newest are the ones taken last. Going by when each file arrived, a
// snapshot that could not be sent for a while and then was counted as the
// newest, and a newer one was deleted in its place.
func TestCloudCleanUpGoesByWhenTheSnapshotWasTaken(t *testing.T) {
	dir := t.TempDir()
	pc := newCloudDevice(t, "Desktop", dir)
	pc.keeping(50, 2)

	own := pc.plays(2, "day")
	late := filepath.Join(dir, cloudSnapshotName(cloudGame, "main", own[0].ID))
	if err := os.Chtimes(late, time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	own = append(own, pc.play("day 3"))

	wantCopies(t, dir, "after the clean-up", own[1], own[2])
}

// The copy another device's save is at stays, however old: it is what a third
// one, or that one after a reinstall, is brought up to date from.
func TestCloudCleanUpNeverTakesTheSaveADeviceIsAt(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	desktop.keeping(50, 2)

	first := desktop.play("act 1")
	deck.check() // an empty device: taken without asking
	if got := deck.saveIs(); got != "act 1" {
		t.Fatalf("the Deck has %q, want the Desktop's save", got)
	}
	later := desktop.plays(4, "act")
	wantCopies(t, dir, "with the Deck still at the first save,", first, later[2], later[3])

	// The Deck moves on, and the first one goes like any other.
	deck.check()
	if got := deck.saveIs(); got != "act 4" {
		t.Fatalf("the Deck has %q, want the Desktop's newest", got)
	}
	last := desktop.play("the end")
	here, err := deck.d.Store.ListSnapshots(cloudGame, "main")
	if err != nil {
		t.Fatal(err)
	}
	want := []store.Snapshot{later[3], last}
	for _, s := range here {
		if s.Safety {
			want = append(want, s) // the Deck's own, kept of what it replaced
		}
	}
	wantCopies(t, dir, "with the Deck past it,", want...)
}

// Where an announcement cannot be read, nothing is deleted: it may be of the
// very copy about to go.
func TestCloudCleanUpWaitsWhenItCannotTellWhatIsInUse(t *testing.T) {
	dir := t.TempDir()
	pc := newCloudDevice(t, "Desktop", dir)
	pc.keeping(50, 1)
	if err := os.WriteFile(filepath.Join(dir, cloud.HeadFileName(cloudGame, "node_deck", time.Now())), []byte("not a zip"), 0o666); err != nil {
		t.Fatal(err)
	}

	own := pc.plays(3, "act")

	wantCopies(t, dir, "with another device's announcement unreadable,", own...)
	told := make(chan bool, 1)
	pc.d.TidyCloudSoon(func(_ int, all bool) { told <- all })
	if <-told {
		t.Error("told that every older copy went, with none deleted")
	}
}

// Fewer in the cloud than here. The snapshots somebody took stay, and so does
// everything on this device.
func TestCloudKeepsFewerThanThisDevice(t *testing.T) {
	dir := t.TempDir()
	pc := newCloudDevice(t, "Desktop", dir)
	pc.keeping(50, 1)

	hand := pc.byHand("before the boss")
	own := pc.plays(4, "act")

	wantCopies(t, dir, "keeping one automatic snapshot,", hand, own[3])
	here, err := pc.d.Store.ListSnapshots(cloudGame, "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(here) != 5 {
		t.Errorf("this device has %d snapshots, want all 5: the limit is the cloud's", len(here))
	}
}

// The number asked for stands in for each game's own: asking for as many as are
// kept here, or for more, deletes nothing the setting left alone.
func TestCloudKeepingAsManyAsHereDeletesNothing(t *testing.T) {
	dir := t.TempDir()
	pc := newCloudDevice(t, "Desktop", dir)
	pc.keeping(3, store.CloudKeepLikeHere)
	for i := 1; i <= 4; i++ {
		pc.play(fmt.Sprintf("act %d", i))
		pc.write(fmt.Sprintf("about to be replaced %d", i))
		if _, err := pc.d.Snapshots.CreateBeforeReplacing(cloudGame, "before"); err != nil {
			t.Fatal(err)
		}
		pc.d.uploads.Wait(0)
	}
	if got := len(copiesIn(t, dir)); got != 6 {
		t.Fatalf("the cloud has %d copies, want three of each kind", got)
	}
	for keep, want := range map[int]int{3: 0, 60: 0, 2: 2, 1: 4} {
		if copies, _, err := pc.d.CloudTidyPlan(keep); err != nil || copies != want {
			t.Errorf("keeping %d would delete %d copies (%v), want %d", keep, copies, err, want)
		}
	}
}

// Before the limit is lowered, the number of copies it would delete is said, and
// it is the number that then goes.
func TestCloudTidyPlanIsWhatThenGoes(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	decks := append(deck.plays(3, "on the deck"), deck.byHand("before the boss"))
	hand := desktop.byHand("start")
	own := desktop.plays(6, "act")

	for keep, want := range map[int]int{store.CloudKeepAll: 0, store.CloudKeepLikeHere: 0, 10: 0, 5: 1, 2: 4} {
		copies, bytes, err := desktop.d.CloudTidyPlan(keep)
		if err != nil {
			t.Fatal(err)
		}
		if copies != want || (bytes > 0) != (want > 0) {
			t.Errorf("keeping %d would delete %d copies of %d bytes, want %d copies", keep, copies, bytes, want)
		}
	}
	wantCopies(t, dir, "after only asking,", append(append(decks, hand), own...)...)

	desktop.keeping(50, 2)
	told := make(chan int, 1)
	desktop.d.TidyCloudSoon(func(deleted int, all bool) {
		if !all {
			t.Error("told that some could not be deleted")
		}
		told <- deleted
	})
	desktop.d.uploads.Wait(0)
	if got := <-told; got != 4 {
		t.Errorf("told that %d went, want 4", got)
	}
	wantCopies(t, dir, "after the limit was lowered,", append(decks, hand, own[4], own[5])...)
}

// With fewer kept in the cloud than here, an older snapshot put back has no copy
// there any more. It goes up again: it is the save now.
func TestCloudGetsASaveThatWasPutBackAgain(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	desktop.keeping(50, 1)
	own := desktop.plays(4, "act")
	wantCopies(t, dir, "before,", own[3])

	if _, err := desktop.d.Snapshots.Restore(cloudGame, own[0].ID); err != nil {
		t.Fatal(err)
	}
	desktop.d.uploads.Wait(0)
	if got := copiesIn(t, dir); !strings.Contains(strings.Join(got, " "), own[0].ID) {
		t.Fatalf("the save put back is not in the cloud: %v", got)
	}
	deck.check()
	if got := deck.saveIs(); got != "act 1" {
		t.Errorf("a new device was given %q, want the save that was put back", got)
	}
}

// After an outage only what the cloud is to keep is sent, not every snapshot
// taken meanwhile for the clean-up to delete again.
func TestCloudSendsOnlyWhatItKeepsAfterAnOutage(t *testing.T) {
	cloudDir := filepath.Join(t.TempDir(), "cloud")
	if err := os.WriteFile(cloudDir, []byte("not a folder yet"), 0o666); err != nil {
		t.Fatal(err)
	}
	pc := newCloudDevice(t, "Desktop", cloudDir)
	pc.keeping(50, 2)
	hand := pc.byHand("before the boss")
	own := pc.plays(6, "offline")

	if err := os.Remove(cloudDir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cloudDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := cloud.MarkLocalFolder(cloudDir); err != nil {
		t.Fatal(err)
	}
	pc.check()

	wantCopies(t, cloudDir, "back within reach,", hand, own[4], own[5])
	for _, line := range pc.d.Log.History() {
		if strings.Contains(line.Message, "deleted") {
			t.Errorf("something was sent only to be deleted: %s", line.Message)
		}
	}
	if owed, _ := pc.d.Store.CloudRetries(); len(owed) != 0 {
		t.Errorf("still owed: %+v", owed)
	}
}

// synced puts a paired device's snapshot in this one's history, as a sync does,
// and hands it on to the cloud.
func (c *cloudDevice) synced(from *cloudDevice, snap store.Snapshot) {
	c.t.Helper()
	settings, err := from.d.Store.GetSettings()
	if err != nil {
		c.t.Fatal(err)
	}
	src, err := from.d.Store.GetSnapshot(snap.ID)
	if err != nil {
		c.t.Fatal(err)
	}
	body, err := os.ReadFile(src.ZipPath)
	if err != nil {
		c.t.Fatal(err)
	}
	zipPath := filepath.Join(c.t.TempDir(), snap.ID+".zip")
	if err := os.WriteFile(zipPath, body, 0o666); err != nil {
		c.t.Fatal(err)
	}
	mine := src
	mine.Comment = syncengine.MirrorCommentPrefix + settings.DeviceName
	mine.IsSystemAuto = true
	mine.ZipPath = zipPath
	mine.MadeBy = settings.NodeID
	if err := c.d.Store.CreateSnapshot(mine); err != nil {
		c.t.Fatal(err)
	}
	c.d.queueUpload(zipPath, cloudSnapshotName(cloudGame, "main", snap.ID))
	c.d.uploads.Wait(0)
}

func (c *cloudDevice) claims(snap store.Snapshot) bool {
	c.t.Helper()
	sent, err := c.d.Store.CloudCopies(cloudGame)
	if err != nil {
		c.t.Fatal(err)
	}
	_, ok := sent[cloudSnapshotName(cloudGame, "main", snap.ID)]
	return ok
}

// A sync leaves the other device's snapshot on this one too, under the same
// name. Both back up to one place, so it is in the cloud once, sent by the one
// that took it, and that one's to clean up.
func TestCloudLeavesASyncedSnapshotToTheDeviceThatTookIt(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	deck.keeping(50, 1)

	first := desktop.play("act 1")
	name := filepath.Join(dir, cloudSnapshotName(cloudGame, "main", first.ID))
	then := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(name, then, then); err != nil {
		t.Fatal(err)
	}
	deck.synced(desktop, first)
	if info, err := os.Stat(name); err != nil || !info.ModTime().Equal(then) {
		t.Errorf("the Desktop's snapshot was sent a second time (%v, %v)", info, err)
	}
	if deck.claims(first) {
		t.Error("the Deck counts the Desktop's copy as its own")
	}
	if owed, _ := deck.d.Store.CloudRetries(); len(owed) != 0 {
		t.Errorf("the Deck still owes what is there: %+v", owed)
	}

	// Not there yet: the Desktop is sending it.
	second := desktop.play("act 2")
	name = filepath.Join(dir, cloudSnapshotName(cloudGame, "main", second.ID))
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	deck.synced(desktop, second)
	deck.check()
	if _, err := os.Stat(name); err == nil {
		t.Error("the Deck sent the Desktop's snapshot while the Desktop was still at it")
	}

	// It never came: better from here than not at all.
	wait := mirrorWait
	mirrorWait = 0
	defer func() { mirrorWait = wait }()
	deck.check()
	if _, err := os.Stat(name); err != nil {
		t.Errorf("a snapshot its own device never sent was never sent at all: %v", err)
	}
	if owed, _ := deck.d.Store.CloudRetries(); len(owed) != 0 {
		t.Errorf("the Deck still owes what it has sent: %+v", owed)
	}
}

// The Desktop puts up a new announcement and deletes the old one while the Deck
// asks for the list. A server that reads the names first and looks at each file
// after shows neither, as if the Desktop did not back up here at all.
func TestCloudLooksTwiceBeforeSendingForAnotherDevice(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	snap := desktop.play("act 1")
	name := filepath.Join(dir, cloudSnapshotName(cloudGame, "main", snap.ID))
	if err := os.Remove(name); err != nil { // still on its way up
		t.Fatal(err)
	}

	server := &webdav.Handler{FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()}
	var lists atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PROPFIND" && lists.Add(1) == 1 {
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = fmt.Fprint(w, `<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"></D:multistatus>`)
			return
		}
		server.ServeHTTP(w, r)
	}))
	defer srv.Close()
	cfg, err := deck.d.Store.GetCloudConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Provider, cfg.URL = "webdav", srv.URL+"/"
	if err := deck.d.Store.UpdateCloudConfig(cfg); err != nil {
		t.Fatal(err)
	}

	deck.synced(desktop, snap)
	if _, err := os.Stat(name); err == nil {
		t.Error("the Deck sent the Desktop's snapshot after one look at a list with nothing in it")
	}
	if lists.Load() < 2 {
		t.Fatal("the test proves nothing: the Deck never asked twice")
	}
}

// Of a paired device that does not back up here, a snapshot is sent straight
// away, and it is this device's to clean up. Of one that does, it is that one's,
// whoever sent it.
func TestCloudCleansUpSyncedSnapshotsNobodyElseDoes(t *testing.T) {
	dir := t.TempDir()
	deck := newCloudDevice(t, "Steam Deck", dir)
	deck.keeping(50, 1)
	laptop := newCloudDevice(t, "Laptop", t.TempDir()) // backs up somewhere else
	laptops := laptop.plays(3, "on the laptop")
	for _, s := range laptops {
		deck.synced(laptop, s)
	}
	wantCopies(t, dir, "with the Laptop backing up elsewhere,", laptops[2])

	// The Desktop backs up here too, only later: the Deck sent these for it.
	dir = t.TempDir()
	deck = newCloudDevice(t, "Steam Deck", dir)
	deck.keeping(50, 1)
	desktop := newCloudDevice(t, "Desktop", t.TempDir())
	desktops := desktop.plays(2, "on the desktop")
	deck.keeping(50, store.CloudKeepAll)
	for _, s := range desktops {
		deck.synced(desktop, s)
	}
	cfg, err := desktop.d.Store.GetCloudConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.URL = dir
	if err := desktop.d.Store.UpdateCloudConfig(cfg); err != nil {
		t.Fatal(err)
	}
	desktops = append(desktops, desktop.play("on the desktop, backed up here"))
	deck.keeping(50, 1)
	own := deck.plays(3, "on the deck")
	wantCopies(t, dir, "with the Desktop backing up here,", append(desktops, own[2])...)
}

// Google Drive lets several files have one name. They are one snapshot: counted
// once, and deleted together.
func TestCloudCountsFilesOfOneNameAsOneCopy(t *testing.T) {
	pc := newCloudDevice(t, "Desktop", t.TempDir())
	pc.keeping(50, 2)
	own := pc.plays(3, "act")
	game, err := pc.d.Store.GetGame(cloudGame)
	if err != nil {
		t.Fatal(err)
	}
	var files []cloud.CloudFile
	for i, s := range own {
		name := cloudSnapshotName(cloudGame, "main", s.ID)
		files = append(files,
			cloud.CloudFile{ID: fmt.Sprintf("a%d", i), Name: name, CreatedTime: s.Timestamp},
			cloud.CloudFile{ID: fmt.Sprintf("b%d", i), Name: name, CreatedTime: s.Timestamp})
	}

	past, err := pc.d.copiesPast(game, files, copyLimits{auto: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(past) != 1 || past[0].snapID != own[0].ID || len(past[0].files) != 2 {
		t.Fatalf("to delete %+v, want both files of the oldest snapshot", past)
	}
	if past, _ = pc.d.copiesPast(game, files, copyLimits{auto: 3}); len(past) != 0 {
		t.Errorf("three snapshots in six files are past a limit of three: %+v", past)
	}
}

// The copies kept before a save was replaced have a limit of their own, so a run
// of restores does not push the played saves out.
func TestCloudCleanUpCountsSafetyCopiesApart(t *testing.T) {
	dir := t.TempDir()
	pc := newCloudDevice(t, "Desktop", dir)
	pc.keeping(50, 3)
	own := pc.plays(3, "act")
	var kept []store.Snapshot
	for i := 0; i < 5; i++ {
		time.Sleep(5 * time.Millisecond)
		pc.write(fmt.Sprintf("about to be replaced %d", i))
		snap, err := pc.d.Snapshots.CreateBeforeReplacing(cloudGame, "before")
		if err != nil {
			t.Fatal(err)
		}
		pc.d.uploads.Wait(0)
		kept = append(kept, snap)
	}
	wantCopies(t, dir, "after five saves were replaced,", append(own, kept[2:]...)...)
}
