package e2e

import (
	"net/http"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/daemon"
	"github.com/opensave/opensave/testutil"
)

// A game's restore list changes what a restore on this device leaves alone.
// A line there keeps a file that syncs out of every rollback; editing the list
// is no save change, so it takes no snapshot; and the window gets the list
// back with the game.
func TestRestoreList_ARollbackLeavesAListedSyncedFileAlone(t *testing.T) {
	d := testutil.NewTestDaemon(t, "RestoreList")
	d.WriteSave("slot1.sav", "act 1")
	d.WriteSave("config.ini", "chosen keys")
	game := d.TrackGame("Restore List Game")
	waitForWatch(t, d, game)
	if !testutil.WaitFor(30*time.Second, func() bool { return countSnapshots(d, game) == 1 }) {
		t.Fatalf("the initial snapshot was not taken: %d snapshots", countSnapshots(d, game))
	}

	d.API(http.MethodPatch, "/api/games/"+game, map[string]any{"restoreIgnore": "config.ini"}, nil)
	time.Sleep(8 * time.Second) // well past the watcher's debounce
	if n := countSnapshots(d, game); n != 1 {
		t.Errorf("%d snapshots after editing the restore list, want the initial one alone", n)
	}
	var games map[string]struct {
		RestoreIgnore string `json:"restoreIgnore"`
	}
	d.API(http.MethodGet, "/api/games", nil, &games)
	if got := games[game].RestoreIgnore; got != "config.ini" {
		t.Errorf("the game payload's restoreIgnore is %q", got)
	}

	var snap struct {
		ID string `json:"id"`
	}
	d.API(http.MethodPost, "/api/games/"+game+"/snapshot", map[string]string{"comment": "before"}, &snap)
	d.WriteSave("slot1.sav", "act 2")
	d.WriteSave("config.ini", "rebound keys")
	d.API(http.MethodPost, "/api/games/"+game+"/rollback", map[string]string{"snapshotId": snap.ID}, nil)

	if got := d.ReadSave("slot1.sav"); got != "act 1" {
		t.Errorf("slot1.sav after the rollback = %q, want act 1", got)
	}
	if got := d.ReadSave("config.ini"); got != "rebound keys" {
		t.Errorf("the rollback changed config.ini to %q; the restore list leaves it alone", got)
	}
}

// A "!" line makes restores write back a file that does not sync — every
// restore, a save taken from the cloud included, which writes the other
// device's copy. A file the line does not name stays this device's own.
func TestRestoreList_ANegatedFileComesWithASaveFromTheCloud(t *testing.T) {
	desk := testutil.NewTestDaemon(t, "RestoreListDesk")
	deck := testutil.NewTestDaemon(t, "RestoreListDeck")
	dir := useLocalCloud(t, desk)
	deck.API(http.MethodPost, "/api/settings", map[string]any{
		"cloudSync": map[string]any{"enabled": true, "provider": "local", "url": dir},
	}, nil)

	deck.WriteSave("settings.ini", "the deck's graphics")
	deck.WriteSave("local.cfg", "the deck's local")
	deck.WriteSave("slot1.sav", "the deck's own start")
	game := deck.TrackGame("Restore List Cloud Game")
	deck.API(http.MethodPatch, "/api/games/"+game, map[string]any{
		"syncIgnore":    "settings.ini\nlocal.cfg",
		"restoreIgnore": "!local.cfg",
	}, nil)
	waitForHeads(t, dir, 1)

	desk.WriteSave("settings.ini", "the desktop's graphics")
	desk.WriteSave("local.cfg", "the desktop's local")
	desk.WriteSave("slot1.sav", "act 1")
	if id := desk.TrackGame("Restore List Cloud Game"); id != game {
		t.Fatalf("the two devices track the game as %q and %q", game, id)
	}
	waitForHeads(t, dir, 2)

	var offers []daemon.CloudOffer
	deck.API(http.MethodPost, "/api/cloud/check", nil, &offers)
	if len(offers) != 1 {
		t.Fatalf("offers = %+v, want the desktop's save", offers)
	}
	deck.API(http.MethodPost, "/api/cloud/offers/accept",
		map[string]string{"gameId": game, "snapshotId": offers[0].SnapshotID}, nil)

	if got := deck.ReadSave("slot1.sav"); got != "act 1" {
		t.Fatalf("the desktop's save did not arrive: slot1.sav is %q", got)
	}
	if got := deck.ReadSave("local.cfg"); got != "the desktop's local" {
		t.Errorf("local.cfg is %q; the restore list's ! line has restores write it back", got)
	}
	if got := deck.ReadSave("settings.ini"); got != "the deck's graphics" {
		t.Errorf("settings.ini, which the restore list does not name, became %q", got)
	}
}
