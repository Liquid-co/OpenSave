package syncengine

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/opensave/opensave/internal/store"
)

// syncListEnv is an engine whose lists are replaced and given as the daemon
// has it, and what it did, in order. The peer's own list is the one it answers
// with; given one, it goes by that.
func syncListEnv(t *testing.T, here store.SyncList, there *store.SyncList) (env *engineEnv, did *[]string) {
	t.Helper()
	env = setupEngine(t)
	if err := env.store.SetSyncIgnoreForTest("game1", here.List, here.At); err != nil {
		t.Fatal(err)
	}
	env.transport.syncList = there
	did = &[]string{}
	env.transport.onFetchManifest = func() { *did = append(*did, "asked") }
	env.engine.ReplaceSyncList = func(gameID, peerID string, theirs store.SyncList) error {
		if gameID != "game1" || peerID != env.peer.ID {
			t.Errorf("took the list of %q as on %q", gameID, peerID)
		}
		*did = append(*did, "took "+theirs.List)
		return env.store.SetSyncIgnoreForTest(gameID, theirs.List, theirs.At)
	}
	env.engine.GiveSyncList = func(_ context.Context, peer Peer, gameID string, list store.SyncList) error {
		if gameID != "game1" || peer.ID != env.peer.ID {
			t.Errorf("gave the list of %q to %q", gameID, peer.ID)
		}
		*did = append(*did, "gave "+list.List)
		env.transport.syncList = &list
		return nil
	}
	return env, did
}

// The two go by the later list before anything is compared, whichever has it.
func TestSync_SettlesTheListFirst(t *testing.T) {
	for _, tc := range []struct {
		name  string
		here  store.SyncList
		there *store.SyncList
		did   []string
		cfg   bool // whether the peer's settings file comes over
	}{
		{"changed there later", store.SyncList{List: "", At: 100}, &store.SyncList{List: "*.cfg", At: 200}, []string{"asked", "took *.cfg"}, false},
		{"changed here later", store.SyncList{List: "*.cfg", At: 200}, &store.SyncList{List: "", At: 100}, []string{"asked", "gave *.cfg", "asked"}, false},
		{"taken off the list there", store.SyncList{List: "*.cfg", At: 100}, &store.SyncList{List: "", At: 200}, []string{"asked", "took "}, true},
		{"the same", store.SyncList{List: "*.cfg", At: 100}, &store.SyncList{List: "*.cfg", At: 100}, []string{"asked"}, false},
		{"none here, from before", store.SyncList{}, &store.SyncList{List: "*.cfg"}, []string{"asked", "took *.cfg"}, false},
		{"two that differ, from before", store.SyncList{List: "*.cfg"}, &store.SyncList{List: "*.log"}, []string{"asked"}, false},
		{"a version that keeps it to itself", store.SyncList{List: "*.cfg", At: 200}, nil, []string{"asked"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, did := syncListEnv(t, tc.here, tc.there)
			write(t, env.remoteDir, "slot1.sav", "played there")
			write(t, env.remoteDir, "pc.cfg", "that screen")
			if _, err := env.engine.SyncGame(context.Background(), "game1", []Peer{env.peer}); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(*did, tc.did) {
				t.Errorf("did %q, want %q", *did, tc.did)
			}
			if !env.has("slot1.sav") || env.has("pc.cfg") != tc.cfg {
				t.Errorf("came over: the save %v, the settings %v; want true, %v", env.has("slot1.sav"), env.has("pc.cfg"), tc.cfg)
			}
		})
	}
}

// A device that does not take the list does not hold up the sync.
func TestSync_GoesOnWhereTheListWasNotTaken(t *testing.T) {
	env, did := syncListEnv(t, store.SyncList{List: "*.cfg", At: 200}, &store.SyncList{})
	env.engine.GiveSyncList = func(context.Context, Peer, string, store.SyncList) error { return errors.New("not now") }
	write(t, env.remoteDir, "slot1.sav", "played there")
	if _, err := env.engine.SyncGame(context.Background(), "game1", []Peer{env.peer}); err != nil {
		t.Fatal(err)
	}
	if !env.has("slot1.sav") {
		t.Errorf("the save did not come over; did %q", *did)
	}
}

// Nobody proved to be a paired device's says nothing.
func TestTakeSyncList_OnlyFromAPairedDevice(t *testing.T) {
	env, did := syncListEnv(t, store.SyncList{}, nil)
	env.engine.TakeSyncList("game1", "", &store.SyncList{List: "*", At: 100})
	env.engine.TakeSyncList("game1", env.peer.ID, nil)
	env.engine.TakeSyncList("celeste", env.peer.ID, &store.SyncList{List: "*", At: 100})
	if len(*did) != 0 {
		t.Errorf("did %q", *did)
	}
}

// The list is changed here, the game saves straight away, and the peer comes back
// with another version of a file that no longer syncs: only this device changed
// the save, so nobody is asked.
func TestSyncList_AGameSavingRightAfterAChangeIsNoQuestion(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "slot1.sav", "one")
	write(t, env.localDir, "mine.opt", "both")
	write(t, env.remoteDir, "slot1.sav", "one")
	write(t, env.remoteDir, "mine.opt", "both")
	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if err := env.store.NoteFormerRules("game1", ""); err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetSyncIgnoreForTest("game1", "*.opt", 100); err != nil {
		t.Fatal(err)
	}
	env.engine.NoteHeldNow(context.Background(), "game1")
	write(t, env.localDir, "slot1.sav", "two")
	write(t, env.remoteDir, "mine.opt", "its own")

	res, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer)
	if err != nil || res.Status == "conflict" {
		t.Fatalf("%+v, %v, want the save sent", res, err)
	}
}
