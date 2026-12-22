package syncengine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// The same save location added on two devices, with a file in one and nothing
// in the other yet, and each device's snapshot of that taken in the same
// millisecond. Snapshot ids are that millisecond. The empty device took the
// other's save for one its own carried on from, so the file it had never seen
// was one it had deleted, and it had the other device delete it
// (TestJourney_AdoptingTheFeaturesMidLife, on a busy computer).
func TestNewLocation_SnapshotsOfTheSameMillisecond(t *testing.T) {
	env := setupEngine(t)
	here, there := t.TempDir(), t.TempDir()
	env.engine.Transport = &rootsTransport{fakeTransport: env.transport, roots: map[string]string{"config": there}}
	write(t, env.localDir, "save.dat", "v3")
	write(t, env.remoteDir, "save.dat", "v3")
	write(t, there, "settings.ini", "theirs")
	syncGame(t, env, "in_sync")

	if err := env.store.AddGameRoot("game1", "config", here); err != nil {
		t.Fatal(err)
	}
	snap, err := env.engine.Snapshots.Create("game1", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetCloudHead(store.CloudHead{GameID: "game1", Snapshot: snap.ID, Chain: []string{snap.ID}}); err != nil {
		t.Fatal(err)
	}
	env.transport.record = &SaveRecord{Snapshot: snap.ID, Chain: []string{snap.ID}, Exact: true}

	syncGame(t, env, "in_sync")
	if _, err := os.Stat(filepath.Join(there, "settings.ini")); err != nil {
		t.Errorf("the other device was made to delete a file this one never had: %v", err)
	}
	if got := readFile(t, here, "settings.ini"); got != "theirs" {
		t.Errorf("settings.ini here is %q, want the other device's", got)
	}
	if h, held, _ := env.store.GetDeletionHold("game1"); held {
		t.Errorf("the game is held as emptied here, over %v", h.Files())
	}
}

// The main save folder, by the same accident: two saves nobody has compared
// are asked about, not taken for one behind the other.
func TestSaves_SnapshotsOfTheSameMillisecondAreAskedAbout(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "slot1.sav", "both had this")
	write(t, env.remoteDir, "slot1.sav", "both had this")
	syncGame(t, env, "in_sync")

	write(t, env.localDir, "slot1.sav", "played on here")
	write(t, env.remoteDir, "slot1.sav", "played on there")
	write(t, env.remoteDir, "slot2.sav", "made there")
	snap, err := env.engine.Snapshots.Create("game1", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetCloudHead(store.CloudHead{GameID: "game1", Snapshot: snap.ID, Chain: []string{snap.ID}}); err != nil {
		t.Fatal(err)
	}
	env.transport.record = &SaveRecord{Snapshot: snap.ID, Chain: []string{snap.ID}, Exact: true}

	syncGame(t, env, "conflict")
	if got := readFile(t, env.localDir, "slot1.sav"); got != "played on here" {
		t.Errorf("slot1.sav here is %q", got)
	}
	if got := readFile(t, env.remoteDir, "slot1.sav"); got != "played on there" {
		t.Errorf("slot1.sav there is %q", got)
	}
	if _, err := os.Stat(filepath.Join(env.remoteDir, "slot2.sav")); err != nil {
		t.Errorf("slot2.sav there: %v", err)
	}
	files, _, err := env.store.GetSyncStateForRoot("game1", env.peer.ID, delta.PrimaryRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f == "slot2.sav" {
			t.Error("slot2.sav is recorded as shared, and this device never had it")
		}
	}
}
