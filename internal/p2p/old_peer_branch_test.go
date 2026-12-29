package p2p

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A device on 2.5.0 that follows this one to a new branch empties its folder
// to take the save of that branch, and can take that for its own deletion of
// every file: it then asked for them to be deleted here, and the save was gone
// from the folder on both.

// switched is device B just switched to a new branch holding the same save,
// with A having followed: on that branch, its folder emptied.
func switched(t *testing.T, since *int64) (*raceFixture, *WanClient) {
	t.Helper()
	f := newRaceFixture(t, false)
	f.a.since = since
	if _, err := f.e.Sync.SyncWithPeer(context.Background(), f.gameID, f.peer); err != nil { // B reads A's answer once more
		t.Fatal(err)
	}
	if _, err := f.e.Sync.Snapshots.CreateBranch(f.gameID, "copy", true); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.e.Sync.SwitchBranch(f.gameID, "copy"); err != nil || !ok {
		t.Fatalf("switch: %v, %v", ok, err)
	}
	f.a.branch = "copy"
	return f, &WanClient{engine: f.e}
}

func (f *raceFixture) relayedDelete(t *testing.T, w *WanClient, rel string) int {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"relPath": rel})
	code, _ := w.serveDeleteFile("/delete-file/"+f.gameID, body, f.peer.ID)
	return code
}

func TestAnOlderDeviceFollowingToABranchDeletesNothingHere(t *testing.T) {
	f, w := switched(t, nil)
	for _, rel := range []string{"slot1.sav", "slot2.sav", "slot3.sav"} {
		if code := f.relayedDelete(t, w, rel); code != 409 {
			t.Errorf("deleting %s: %d, want 409", rel, code)
		}
		if !f.has(f.bDir, rel) {
			t.Errorf("%s was deleted here because the other device had followed to the branch", rel)
		}
	}
}

// Once the two have shared the save of the branch, a file deleted there is
// deleted here, as before.
func TestAnOlderDevicesDeletionIsTakenOnceTheBranchIsShared(t *testing.T) {
	f, w := switched(t, nil)
	if res, err := f.e.Sync.SyncWithPeer(context.Background(), f.gameID, f.peer); err != nil || res.Status != "in_sync" {
		t.Fatalf("setup: %+v, %v", res, err)
	}
	os.Remove(filepath.Join(f.a.dir, "slot1.sav"))
	if code := f.relayedDelete(t, w, "slot1.sav"); code != 200 || f.has(f.bDir, "slot1.sav") {
		t.Errorf("a file deleted on the other device stayed here (%d)", code)
	}
}

// Nor is a game that was never switched any different.
func TestAnOlderDevicesDeletionIsTakenWithoutASwitch(t *testing.T) {
	f := newRaceFixture(t, false)
	os.Remove(filepath.Join(f.a.dir, "slot1.sav"))
	if code := f.relayedDelete(t, &WanClient{engine: f.e}, "slot1.sav"); code != 200 || f.has(f.bDir, "slot1.sav") {
		t.Errorf("a file deleted on the other device stayed here (%d)", code)
	}
}

// A device that says when it switched forgets what it had shown as it follows,
// so it means what it asks.
func TestADeviceThatDatesItsSwitchesIsNotDoubted(t *testing.T) {
	since := int64(5)
	f, w := switched(t, &since)
	if code := f.relayedDelete(t, w, "slot1.sav"); code != 200 || f.has(f.bDir, "slot1.sav") {
		t.Errorf("its deletion was refused (%d)", code)
	}
}
