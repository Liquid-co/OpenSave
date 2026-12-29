package daemon

import (
	"archive/zip"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/webdav"

	"github.com/opensave/opensave/internal/cloud"
	"github.com/opensave/opensave/internal/owntouch"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// Two devices sharing one cloud folder, the way two machines signed in to the
// same Google Drive share one. The daemons are built, not started: no watcher,
// no peers, and every snapshot is taken by the test, so what each check sees
// is exactly what the test arranged.

const cloudGame = "hollow-knight"

type cloudDevice struct {
	t    *testing.T
	d    *Daemon
	save string
}

func newCloudDevice(t *testing.T, name, cloudDir string) *cloudDevice {
	t.Helper()
	d := newTestDaemon(t)
	settings, err := d.Store.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.DeviceName = name
	if err := d.Store.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	cfg, err := d.Store.GetCloudConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Enabled = true
	cfg.Provider = "local"
	cfg.URL = cloudDir
	// Chosen as the backup folder, as Cloud Backup's settings do — unless the
	// test starts with the cloud out of reach (a file where the folder goes).
	if info, err := os.Stat(cloudDir); err != nil || info.IsDir() {
		if err := cloud.MarkLocalFolder(cloudDir); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Store.UpdateCloudConfig(cfg); err != nil {
		t.Fatal(err)
	}
	save := t.TempDir()
	if err := d.Store.CreateGame(store.Game{
		ID: cloudGame, Name: "Hollow Knight", SavePath: save,
		ActiveBranch: "main", AutoSync: true, MaxSnapshots: 50,
	}); err != nil {
		t.Fatal(err)
	}
	return &cloudDevice{t: t, d: d, save: save}
}

// play writes the save and snapshots it the way the watcher does — the
// snapshot, then the content hash recorded against it — and waits for the
// upload and the announcement that follows it.
func (c *cloudDevice) play(content string) store.Snapshot {
	c.t.Helper()
	snap := c.keep(content)
	c.d.uploads.Wait(0)
	time.Sleep(5 * time.Millisecond)
	return snap
}

// keep is play without the wait for the upload.
func (c *cloudDevice) keep(content string) store.Snapshot {
	c.t.Helper()
	// Snapshot ids are milliseconds, and two devices must not share one.
	time.Sleep(5 * time.Millisecond)
	c.write(content)
	snap, err := c.d.Snapshots.Create(cloudGame, "", true)
	if err != nil {
		c.t.Fatal(err)
	}
	game, _ := c.d.Store.GetGame(cloudGame)
	hash, err := c.d.currentContentHash(game)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := c.d.Store.SetLastManifestHash(cloudGame, hash); err != nil {
		c.t.Fatal(err)
	}
	return snap
}

func (c *cloudDevice) write(content string) {
	c.t.Helper()
	if err := os.WriteFile(filepath.Join(c.save, "user1.dat"), []byte(content), 0o666); err != nil {
		c.t.Fatal(err)
	}
}

func (c *cloudDevice) saveIs() string {
	c.t.Helper()
	b, err := os.ReadFile(filepath.Join(c.save, "user1.dat"))
	if err != nil {
		c.t.Fatal(err)
	}
	return string(b)
}

func (c *cloudDevice) check() []CloudOffer {
	c.t.Helper()
	c.d.CheckCloud()
	c.d.uploads.Wait(0)
	return c.d.CloudOffers()
}

// The request in issue #12: the other device has a newer save, and this one
// is told. Asked, not taken — this device has a save of its own that the
// other does not carry on from.
func TestCloudOffersANewerSaveFromAnotherDevice(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)

	deck.play("deck's own start")
	a1 := desktop.play("act 1")

	offers := deck.check()
	if len(offers) != 1 {
		t.Fatalf("offers = %+v, want the Desktop's save", offers)
	}
	o := offers[0]
	if o.DeviceName != "Desktop" || o.SnapshotID != a1.ID || !o.Diverged {
		t.Errorf("offer = %+v, want Desktop's %s, marked as replacing progress made here", o, a1.ID)
	}
	if got := deck.saveIs(); got != "deck's own start" {
		t.Fatalf("the Deck's save changed to %q without being asked", got)
	}

	if err := deck.d.AcceptCloudOffer(cloudGame, a1.ID); err != nil {
		t.Fatal(err)
	}
	if got := deck.saveIs(); got != "act 1" {
		t.Errorf("after bringing it here the Deck's save is %q, want %q", got, "act 1")
	}
	if left := deck.d.CloudOffers(); len(left) != 0 {
		t.Errorf("the offer stayed open after it was taken: %+v", left)
	}
}

// A save that carries on from the one this device has — the other device took
// ours, then played on — is put in place without asking, the way sync
// between two devices that are both on would do it.
func TestCloudTakesASaveThatContinuesFromThisOne(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	var pulled []CloudPulled
	deck.d.OnCloudPulled = func(p CloudPulled) { pulled = append(pulled, p) }

	deck.play("deck's own start")
	a1 := desktop.play("act 1")
	deck.check()
	if err := deck.d.AcceptCloudOffer(cloudGame, a1.ID); err != nil {
		t.Fatal(err)
	}
	deck.d.uploads.Wait(0)

	// The Desktop sees the Deck is on its own save: nothing to offer back.
	if offers := desktop.check(); len(offers) != 0 {
		t.Fatalf("the Desktop was offered its own save back: %+v", offers)
	}

	a2 := desktop.play("act 2")
	if offers := deck.check(); len(offers) != 0 {
		t.Errorf("a save that continues from the Deck's own was asked about instead of taken: %+v", offers)
	}
	if got := deck.saveIs(); got != "act 2" {
		t.Fatalf("the Deck's save is %q, want the Desktop's %q", got, "act 2")
	}
	if len(pulled) != 1 || pulled[0].SnapshotID != a2.ID || pulled[0].DeviceName != "Desktop" {
		t.Errorf("pulled = %+v, want one notice for Desktop's %s", pulled, a2.ID)
	}

	// Taking it must not bounce back: the Desktop now sees the Deck on the
	// Desktop's own save.
	deck.d.uploads.Wait(0)
	if offers := desktop.check(); len(offers) != 0 {
		t.Errorf("the Desktop was offered its own save back after the Deck took it: %+v", offers)
	}
}

// Both devices played since they last matched. Neither save is taken on its
// own; the one that is asked is told it would replace progress.
func TestCloudAsksWhenBothDevicesPlayed(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)

	deck.play("start")
	a1 := desktop.play("act 1")
	deck.check()
	if err := deck.d.AcceptCloudOffer(cloudGame, a1.ID); err != nil {
		t.Fatal(err)
	}
	deck.d.uploads.Wait(0)

	desktop.play("desktop went left")
	b := deck.play("deck went right")

	offers := desktop.check()
	if len(offers) != 1 || offers[0].SnapshotID != b.ID || !offers[0].Diverged {
		t.Fatalf("offers = %+v, want the Deck's %s, marked as replacing progress", offers, b.ID)
	}
	if got := desktop.saveIs(); got != "desktop went left" {
		t.Errorf("the Desktop's save was replaced without asking: %q", got)
	}
}

// The hazard the heads exist for. A restore keeps a copy of the save it
// replaces, and that copy is uploaded like any snapshot — newest in date,
// older in content than what it was replaced with. Offering "the newest file"
// would hand it to the other device as if it were progress.
func TestCloudNeverOffersTheCopyKeptBeforeARestore(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)

	deck.play("start")
	a1 := desktop.play("act 1")
	deck.check()
	if err := deck.d.AcceptCloudOffer(cloudGame, a1.ID); err != nil {
		t.Fatal(err)
	}
	deck.d.uploads.Wait(0)
	desktop.play("act 2")
	deck.check()
	if got := deck.saveIs(); got != "act 2" {
		t.Fatalf("setup: the Deck's save is %q, want %q", got, "act 2")
	}

	// The Desktop rolls back to act 1. Its act-2 save is kept and uploaded.
	time.Sleep(5 * time.Millisecond)
	if _, err := desktop.d.Snapshots.Restore(cloudGame, a1.ID); err != nil {
		t.Fatal(err)
	}
	desktop.d.uploads.Wait(0)
	if n := countSnapshotsNewerThan(t, dir, a1.ID); n < 2 {
		t.Fatalf("setup: expected the kept copy in the cloud beside act 2, found %d newer snapshots", n)
	}

	if offers := deck.check(); len(offers) != 0 {
		t.Errorf("the copy kept before a restore was offered as a newer save: %+v", offers)
	}
	if got := deck.saveIs(); got != "act 2" {
		t.Errorf("the Deck's save changed to %q", got)
	}
}

// The sharp form of the same hazard. The Desktop takes the Deck's newer save,
// and keeps its own older one first — as every restore does — so the cloud
// now holds a copy of the Desktop's act 1 dated after the Deck's act 2. The
// Deck must not be offered that copy as the Desktop's newer save.
func TestCloudNeverOffersTheCopyKeptBeforeAPull(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)

	deck.play("start")
	a1 := desktop.play("act 1")
	deck.check()
	if err := deck.d.AcceptCloudOffer(cloudGame, a1.ID); err != nil {
		t.Fatal(err)
	}
	deck.d.uploads.Wait(0)
	deck.play("act 2, on the Deck")

	desktop.check()
	desktop.d.uploads.Wait(0)
	if got := desktop.saveIs(); got != "act 2, on the Deck" {
		t.Fatalf("setup: the Desktop did not take the Deck's save; it has %q", got)
	}

	if offers := deck.check(); len(offers) != 0 {
		t.Errorf("the Desktop's copy of its old save was offered to the Deck as newer: %+v", offers)
	}
	if got := deck.saveIs(); got != "act 2, on the Deck" {
		t.Errorf("the Deck's save changed to %q", got)
	}
}

// "Not now" means not this one. A newer save is offered again.
func TestCloudDismissedSaveIsNotOfferedAgain(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)

	deck.play("start")
	a1 := desktop.play("act 1")
	deck.check()
	if err := deck.d.DismissCloudOffer(cloudGame, a1.ID); err != nil {
		t.Fatal(err)
	}
	if offers := deck.check(); len(offers) != 0 {
		t.Fatalf("a save the person said no to was offered again: %+v", offers)
	}

	a2 := desktop.play("act 2")
	if offers := deck.check(); len(offers) != 1 || offers[0].SnapshotID != a2.ID {
		t.Errorf("offers = %+v, want the newer %s", offers, a2.ID)
	}
}

// A save changed here since its last snapshot is not replaced without asking,
// even by one that continues from that snapshot: the change would be lost.
func TestCloudLeavesAChangedSaveAlone(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)

	deck.play("start")
	a1 := desktop.play("act 1")
	deck.check()
	if err := deck.d.AcceptCloudOffer(cloudGame, a1.ID); err != nil {
		t.Fatal(err)
	}
	deck.d.uploads.Wait(0)

	deck.write("played on the Deck, not snapshotted yet")
	desktop.play("act 2")

	offers := deck.check()
	if got := deck.saveIs(); got != "played on the Deck, not snapshotted yet" {
		t.Fatalf("an unsnapshotted change was overwritten: the save is now %q", got)
	}
	if len(offers) != 1 || !offers[0].Diverged {
		t.Errorf("offers = %+v, want the Desktop's save, marked as replacing progress", offers)
	}
}

// With the setting off, even a save that continues from this one is asked.
func TestCloudAutoPullOffAsksInstead(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	settings, _ := deck.d.Store.GetSettings()
	settings.CloudAutoPull = false
	if err := deck.d.Store.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}

	deck.play("start")
	a1 := desktop.play("act 1")
	deck.check()
	if err := deck.d.AcceptCloudOffer(cloudGame, a1.ID); err != nil {
		t.Fatal(err)
	}
	deck.d.uploads.Wait(0)
	a2 := desktop.play("act 2")

	offers := deck.check()
	if got := deck.saveIs(); got != "act 1" {
		t.Fatalf("the save was replaced with the setting off: %q", got)
	}
	if len(offers) != 1 || offers[0].SnapshotID != a2.ID || offers[0].Diverged {
		t.Errorf("offers = %+v, want %s, not marked as replacing progress", offers, a2.ID)
	}
}

// Versions without heads share the same folder. Head files must not parse as
// snapshots, or those versions would list them as backups.
func TestHeadFilesAreNotSnapshots(t *testing.T) {
	name := cloud.HeadFileName(cloudGame, "node_3f9a", time.Now())
	if _, _, _, ok := snapshot.ParseExportEntryName(name); ok {
		t.Errorf("%s parses as a snapshot name; older versions would list it as a backup", name)
	}
	if g, dev, _, ok := cloud.ParseHeadFileName(name); !ok || g != cloudGame || dev != "node3f9a" {
		t.Errorf("ParseHeadFileName(%s) = %q, %q, %v", name, g, dev, ok)
	}
	if _, _, _, ok := cloud.ParseHeadFileName(cloudGame + "__main__snap_1.zip"); ok {
		t.Error("a snapshot name parsed as a head")
	}
}

// While what a sync wrote is not recorded yet, nothing is decided about the
// save: no new question is asked, and one already asked is not taken back and
// put again half a minute later.
func TestCloudWaitsForTheWatcher(t *testing.T) {
	lookingOnce(t)
	for name, asked := range map[string]bool{"nothing asked yet": false, "already asked": true} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			desktop := newCloudDevice(t, "Desktop", dir)
			deck := newCloudDevice(t, "Steam Deck", dir)
			deck.play("deck's own start")
			desktop.play("act 1")
			want := 0
			if asked {
				want = len(deck.check())
				if want != 1 {
					t.Fatalf("setup: %d questions, want one", want)
				}
			}
			told := 0
			deck.d.OnCloudOffers = func([]CloudOffer) { told++ }

			// With nothing to compare with, the check made as a watch starts
			// does not record the change before the watch has noticed it.
			if err := deck.d.Store.SetLastManifestHash(cloudGame, ""); err != nil {
				t.Fatal(err)
			}
			if err := deck.d.Watcher.Watch(cloudGame, deck.save); err != nil {
				t.Fatal(err)
			}
			owntouch.Mark(filepath.Join(deck.save, "user1.dat"))
			deck.write("just synced")
			for end := time.Now().Add(5 * time.Second); !deck.d.Watcher.Settling(cloudGame); {
				if time.Now().After(end) {
					t.Fatal("setup: the change was not noticed")
				}
				time.Sleep(5 * time.Millisecond)
			}
			if offers := deck.check(); len(offers) != want || told != 0 {
				t.Errorf("%d question(s) open and %d notice(s), want %d and none", len(offers), told, want)
			}
		})
	}
}

// lookingOnce keeps a check from being made again by itself. Before the devices
// are made, so that they have stopped by the time it is put back.
func lookingOnce(t *testing.T) {
	again := cloudRecheckDelay
	cloudRecheckDelay = time.Hour
	t.Cleanup(func() { cloudRecheckDelay = again })
}

// whileReading has the device reach the shared folder over WebDAV from here on,
// and does something the first time it downloads another device's announcement.
func (c *cloudDevice) whileReading(dir string, do func()) {
	c.t.Helper()
	server := &webdav.Handler{FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()}
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, _, _, ok := cloud.ParseHeadFileName(path.Base(r.URL.Path)); ok && r.Method == http.MethodGet {
			once.Do(do)
		}
		server.ServeHTTP(w, r)
	}))
	c.t.Cleanup(srv.Close)
	cfg, err := c.d.Store.GetCloudConfig()
	if err != nil {
		c.t.Fatal(err)
	}
	cfg.Provider, cfg.URL = "webdav", srv.URL+"/"
	if err := c.d.Store.UpdateCloudConfig(cfg); err != nil {
		c.t.Fatal(err)
	}
}

// A check reads what is recorded of the games, and then downloads what the
// other devices say. What a sync wrote just before can be recorded meanwhile:
// held against the record from before, it read as changed here, and a save that
// carries on from it was asked about.
func TestCloudTakesASaveWhenTheOneHereIsRecordedDuringTheCheck(t *testing.T) {
	lookingOnce(t)
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	desktop.play("act 1")
	if offers := deck.check(); len(offers) != 0 || deck.saveIs() != "act 1" {
		t.Fatalf("setup: the Deck has %q and is asked %+v", deck.saveIs(), offers)
	}
	desktop.play("act 2")

	// As a sync leaves it for a moment: its save in place, the one before
	// still recorded.
	game, err := deck.d.Store.GetGame(cloudGame)
	if err != nil {
		t.Fatal(err)
	}
	if err := deck.d.Store.SetLastManifestHash(cloudGame, "of the save before"); err != nil {
		t.Fatal(err)
	}
	recorded := false
	deck.whileReading(dir, func() {
		recorded = deck.d.Store.SetLastManifestHash(cloudGame, game.LastManifestHash) == nil
	})
	if offers := deck.check(); len(offers) != 0 || deck.saveIs() != "act 2" {
		t.Errorf("the Deck has %q and is asked %+v, want act 2 and nothing", deck.saveIs(), offers)
	}
	if !recorded {
		t.Fatal("the test proves nothing: it was not recorded during the check")
	}
}

// The other way round: played here meanwhile, it is progress the other save
// does not have, and never offered as if there were none.
func TestCloudSaysSoWhenTheSaveHereMovesOnDuringTheCheck(t *testing.T) {
	lookingOnce(t)
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	desktop.play("act 1")
	if deck.check(); deck.saveIs() != "act 1" {
		t.Fatalf("setup: the Deck has %q", deck.saveIs())
	}
	settings, err := deck.d.Store.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.CloudAutoPull = false
	if err := deck.d.Store.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	played := false
	deck.whileReading(dir, func() {
		deck.keep("act 2, the Deck's")
		played = true
	})
	desktop.play("act 2")

	for _, o := range deck.check() {
		if !o.Diverged {
			t.Errorf("offered as replacing nothing: %+v", o)
		}
	}
	if !played {
		t.Fatal("the test proves nothing: nothing was played during the check")
	}
	desktop.play("act 3")
	if offers := deck.check(); len(offers) != 1 || !offers[0].Diverged || deck.saveIs() != "act 2, the Deck's" {
		t.Errorf("the Deck has %q and is asked %+v, want its own and one question about replacing it", deck.saveIs(), offers)
	}
}

func countSnapshotsNewerThan(t *testing.T, dir, snapID string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if _, _, id, ok := snapshot.ParseExportEntryName(e.Name()); ok && strings.HasPrefix(id, "snap_") && snapMillis(id) > snapMillis(snapID) {
			n++
		}
	}
	return n
}

// Snapshot ids are milliseconds. Another game's archive can carry the same id
// as the save being taken, and the restore must use this game's archive, not
// whichever of the two a lookup by id alone happened to keep.
func TestCloudNeverRestoresAnotherGamesArchiveWithTheSameID(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)

	deck.play("start")
	a1 := desktop.play("act 1")

	// A different game's snapshot, same id, named to sort after this game's
	// so a map keyed by id alone ends up holding it.
	writeZip(t, filepath.Join(dir, "zelda__main__"+a1.ID+".zip"), "user1.dat", "ANOTHER GAME'S SAVE")

	offers := deck.check()
	if len(offers) != 1 || !strings.HasPrefix(offers[0].FileName, cloudGame+"__") {
		t.Fatalf("offers = %+v, want the Desktop's own archive", offers)
	}
	if err := deck.d.AcceptCloudOffer(cloudGame, a1.ID); err != nil {
		t.Fatal(err)
	}
	if got := deck.saveIs(); got != "act 1" {
		t.Errorf("the Deck restored %q — another game's archive with the same id", got)
	}
}

// A new device: the game is tracked on an empty folder. There is nothing to
// lose, so the save is brought in without asking.
func TestCloudFillsAnEmptyNewDeviceWithoutAsking(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)
	if _, err := deck.d.Snapshots.Create(cloudGame, "", true); err != nil { // tracked on an empty folder
		t.Fatal(err)
	}

	desktop.play("act 1")
	if offers := deck.check(); len(offers) != 0 {
		t.Errorf("an empty new device was asked instead of filled: %+v", offers)
	}
	if got := deck.saveIs(); got != "act 1" {
		t.Errorf("the new device's save is %q, want the Desktop's", got)
	}
}

// A save somebody deleted is empty too, but it is not a save that never was:
// bringing one back over a deletion is asked about.
func TestCloudAsksBeforeFillingASaveSomebodyDeleted(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)

	deck.play("deck's run")
	if err := os.Remove(filepath.Join(deck.save, "user1.dat")); err != nil {
		t.Fatal(err)
	}
	if _, err := deck.d.Snapshots.Create(cloudGame, "", true); err != nil {
		t.Fatal(err)
	}
	deck.d.uploads.Wait(0)
	time.Sleep(5 * time.Millisecond)

	desktop.play("act 1")
	offers := deck.check()
	if len(offers) != 1 || !offers[0].Diverged {
		t.Errorf("offers = %+v, want the Desktop's save, asked about", offers)
	}
	if _, err := os.Stat(filepath.Join(deck.save, "user1.dat")); err == nil {
		t.Error("a deleted save was filled back in without asking")
	}
}

// This device's save is in the other's line, but nothing recorded says
// whether it has changed since — a game tracked and never changed. Asked,
// and not told it has progress of its own, which would be untrue.
func TestCloudAsksWithoutClaimingProgressWhenItCannotTell(t *testing.T) {
	dir := t.TempDir()
	desktop := newCloudDevice(t, "Desktop", dir)
	deck := newCloudDevice(t, "Steam Deck", dir)

	desktop.write("desktop start")
	if _, err := desktop.d.Snapshots.Create(cloudGame, "", true); err != nil {
		t.Fatal(err)
	}
	desktop.d.uploads.Wait(0)
	time.Sleep(5 * time.Millisecond)

	deck.write("deck start")
	d0, err := deck.d.Snapshots.Create(cloudGame, "", true) // no baseline recorded
	if err != nil {
		t.Fatal(err)
	}
	deck.d.uploads.Wait(0)
	time.Sleep(5 * time.Millisecond)

	desktop.check()
	if err := desktop.d.AcceptCloudOffer(cloudGame, d0.ID); err != nil {
		t.Fatalf("setup: the Desktop could not take the Deck's save: %v", err)
	}
	desktop.d.uploads.Wait(0)
	desktop.play("act 1")

	offers := deck.check()
	if len(offers) != 1 {
		t.Fatalf("offers = %+v, want the Desktop's act 1", offers)
	}
	if offers[0].Diverged {
		t.Error("the card says this device has changes of its own; nothing recorded says so")
	}
	if got := deck.saveIs(); got != "deck start" {
		t.Errorf("the save was replaced without a baseline to prove nothing would be lost: %q", got)
	}
}

func writeZip(t *testing.T, path, name, body string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(body))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
