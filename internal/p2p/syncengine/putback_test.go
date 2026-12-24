package syncengine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// emptied writes a save of the given files, notes them as shared with the peer
// and deletes them, and returns what the question that follows is about.
func emptied(t *testing.T, env *engineEnv, shared ...string) []string {
	t.Helper()
	if err := env.store.SetSyncState("game1", env.peer.ID, shared, nil); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(env.localDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if err := os.Remove(filepath.Join(env.localDir, f.Name())); err != nil {
			t.Fatal(err)
		}
	}
	delta.InvalidateRoot(env.localDir)
	if held, err := env.engine.CheckHold("game1", false); err != nil || !held {
		t.Fatalf("setup: held = %v, %v", held, err)
	}
	h, _, _ := env.store.GetDeletionHold("game1")
	return h.Files()[""]
}

// The copy kept of the save a sync replaced is dated after the one that came
// in its place, and is not what the emptied save held.
func TestHold_IsNotAboutTheSaveASyncReplaced(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "slot1.sav", "the last save")
	if _, err := env.engine.Snapshots.Create("game1", "", true); err != nil {
		t.Fatal(err)
	}
	write(t, env.localDir, "auto.sav", "only in the one before")
	if _, err := env.engine.Snapshots.CreateBeforeReplacing("game1", "before sync replaced local files"); err != nil {
		t.Fatal(err)
	}
	if got := emptied(t, env, "slot1.sav"); !slices.Equal(got, []string{"slot1.sav"}) {
		t.Errorf("asked about %v; want slot1.sav alone", got)
	}
}

// A save was emptied and put back, and one of its files is on no device any
// more. The others are given the save again as soon as each has been synced
// with. The file was waited for, and none of them got a change made here again.
func TestPutBack_AFileNobodyHasIsNotWaitedFor(t *testing.T) {
	env := setupEngine(t)
	away := store.Peer{ID: "node_away", Name: "Away", Address: "127.0.0.2", Port: 9999}
	if err := env.store.UpsertPeer(away); err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetSyncState("game1", away.ID, []string{"slot1.sav", "gone.sav"}, nil); err != nil {
		t.Fatal(err)
	}
	write(t, env.remoteDir, "slot1.sav", "the save")
	write(t, env.localDir, "slot1.sav", "the save")
	emptied(t, env, "slot1.sav", "gone.sav")

	write(t, env.localDir, "slot1.sav", "the save") // as from a snapshot
	delta.InvalidateRoot(env.localDir)
	if n, err := env.engine.PutBack("game1"); n != 1 || err != nil {
		t.Fatalf("PutBack = %d, %v; want one file still to come", n, err)
	}
	if held, _ := env.engine.CheckHold("game1", true); !held {
		t.Error("given to the others before any of them was asked for the file")
	}
	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if held, _ := env.engine.CheckHold("game1", true); held {
		t.Error("still held back after a sync")
	}
	if _, has, _ := env.store.GetDeletionHold("game1"); has {
		t.Error("the files are still said to be on their way")
	}
	if why := env.engine.WithholdFrom("game1", env.peer.ID, nil); why != "" {
		t.Errorf("not given to the device it was synced with: %s", why)
	}
	if env.engine.WithholdFrom("game1", away.ID, nil) != HeldMessage {
		t.Error("given to a device that can have the file and would delete it")
	}
	if n := len(env.transport.deletedOnPeer); n > 0 {
		t.Errorf("%d files were deleted on the other device", n)
	}
}

// What was deleted from a save long before it was emptied is no part of it,
// also where a device that has been away since still has it on record.
func TestHold_IsNotAboutAFileDeletedLongBefore(t *testing.T) {
	const hour = 60 * 60 * 1000
	for name, tc := range map[string]struct {
		agoMs int64
		told  bool
		want  []string
	}{
		"days ago":                            {48 * hour, false, []string{"slot1.sav"}},
		"while it was being emptied":          {hour / 60, false, []string{"old.sav", "slot1.sav"}},
		"and there again, the device knowing": {48 * hour, true, []string{"old.sav", "slot1.sav"}},
	} {
		t.Run(name, func(t *testing.T) {
			env := setupEngine(t)
			write(t, env.localDir, "slot1.sav", "the save")
			if _, err := env.engine.Snapshots.Create("game1", "", true); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UnixMilli()
			if err := env.store.RecordDeletedFiles("game1", []store.DeletedFile{{Path: "old.sav", Hash: "h", DeletedAtMs: now - tc.agoMs}}); err != nil {
				t.Fatal(err)
			}
			if tc.told {
				if err := env.store.SetDeletionsKnown("game1", "", env.peer.ID, now-tc.agoMs+1); err != nil {
					t.Fatal(err)
				}
			}
			if got := emptied(t, env, "slot1.sav", "old.sav"); !slices.Equal(got, tc.want) {
				t.Errorf("asked about %v; want %v", got, tc.want)
			}
		})
	}
}

// The save put back is older than the one handed to the other device, whose
// report of having taken it was lost. Seeing it there says that both held it,
// and not that the older one goes on from it: the later one is taken. A sync
// cut off while it does so leaves the older one withheld.
func TestPutBack_OlderThanOneHandedOver(t *testing.T) {
	env := setupEngine(t)
	at := func(content string) string {
		write(t, env.localDir, "slot1.sav", content)
		delta.InvalidateRoot(env.localDir)
		m, err := delta.BuildManifest(env.localDir)
		if err != nil {
			t.Fatal(err)
		}
		env.engine.NoteSave("game1", false)
		return m.ManifestHash()
	}
	older := at("the older one")
	if err := env.store.SetAgreedHash("game1", env.peer.ID, older); err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetSyncState("game1", env.peer.ID, []string{"slot1.sav"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetPushedHash("game1", env.peer.ID, at("the last one")); err != nil {
		t.Fatal(err)
	}
	write(t, env.remoteDir, "slot1.sav", "the last one")
	done := env.engine.PuttingBack("game1")
	at("the older one")
	done()

	remote := filepath.Join(env.remoteDir, "slot1.sav")
	env.transport.onFetchBlocks = func() { _ = os.Remove(remote) }
	if res, _ := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); res.Status == "updated" {
		t.Fatal("setup: the first sync was not cut off")
	}
	if env.engine.WithholdFrom("game1", env.peer.ID, nil) == "" {
		t.Error("the older save is given to the other device after a sync that took nothing")
	}
	env.transport.onFetchBlocks = nil
	write(t, env.remoteDir, "slot1.sav", "the last one")
	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(env.localDir, "slot1.sav")); string(b) != "the last one" {
		t.Errorf("this device has %q", b)
	}
	if env.transport.pullTriggers > 0 {
		t.Error("the other device was asked to take the older save")
	}
}

// An extra save location that the other device does not have, or that the relay
// does not carry, is not synced with it, and nor is the game kept from it over
// one put back there.
func TestPutBack_ALocationTheOtherDeviceDoesNotHave(t *testing.T) {
	env := setupEngine(t)
	config := t.TempDir()
	write(t, config, "settings.ini", "x")
	if err := env.store.AddGameRoot("game1", "config", config); err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetSyncStateForRoot("game1", env.peer.ID, "config", []string{"settings.ini", "gone.ini"}, nil); err != nil {
		t.Fatal(err)
	}
	write(t, env.localDir, "slot1.sav", "the save")
	write(t, env.remoteDir, "slot1.sav", "the save")
	if err := env.store.AwaitPutBack("game1", "config"); err != nil {
		t.Fatal(err)
	}
	if env.engine.WithholdFrom("game1", env.peer.ID, nil) == "" {
		t.Fatal("setup: not withheld before the two have synced")
	}
	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if why := env.engine.WithholdFrom("game1", env.peer.ID, nil); why != "" {
		t.Errorf("still withheld from it: %s", why)
	}
}
