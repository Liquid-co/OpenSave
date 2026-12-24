package syncengine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// deletedEverywhere is this device and two others that held extra.dat, which
// was deleted here and, after a sync, on the first of them.
func deletedEverywhere(t *testing.T) (env *engineEnv, third Peer, extra string) {
	t.Helper()
	env, third = twoPeers(t)
	extra = filepath.Join(env.remoteDir, "extra.dat")
	write(t, env.localDir, "extra.dat", "extra")
	write(t, env.remoteDir, "extra.dat", "extra")
	syncOnce(t, env, "in_sync")
	syncWith(t, env, third, "in_sync")
	m, err := delta.BuildManifest(env.localDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(env.localDir, "extra.dat")); err != nil {
		t.Fatal(err)
	}
	if err := env.store.RecordDeletedFiles("game1", []store.DeletedFile{{Path: "extra.dat", Hash: m.Files["extra.dat"].Hash}}); err != nil {
		t.Fatal(err)
	}
	return env, third, extra
}

// A deletion is passed on to each device once. A file the peer holds after it
// was told, or was seen without it, was brought back there, and is fetched.
func TestDeletionsKnown_AFileBroughtBackOnThePeerIsFetched(t *testing.T) {
	for name, seen := range map[string]bool{"told by this device": false, "seen without it": true} {
		t.Run(name, func(t *testing.T) {
			env, _, extra := deletedEverywhere(t)
			if seen {
				if err := os.Remove(extra); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(extra); err == nil {
				t.Fatal("setup: the deletion was not passed on")
			}
			// This device's next snapshot sees the same deletion.
			owed, err := env.store.DeletionsOwed("game1", "", env.peer.ID)
			if err != nil || len(owed) != 0 {
				t.Errorf("still owes the peer %d deletions (%v)", len(owed), err)
			}
			write(t, env.remoteDir, "extra.dat", "extra")
			if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
				t.Fatal(err)
			}
			if got := readSave(t, env.localDir, "extra.dat"); got != "extra" {
				t.Errorf("extra.dat here is %q, want it fetched", got)
			}
			if _, err := os.Stat(extra); err != nil {
				t.Error("deleted again where it was brought back")
			}
			if left, _ := env.store.DeletedFiles("game1", ""); len(left) != 0 {
				t.Errorf("a file that is here is still recorded as deleted: %v", left)
			}
		})
	}
}

// A deletion recorded by 2.5.0, which kept no note of who knows of it. The two
// have agreed on the save without the file since, so the peer had none of it
// either, and one it holds now was brought back: also on the first sync after
// updating. Not where the save there was declined here: that device agreed to
// nothing.
func TestDeletionsKnown_RecordedBeforeAnyNote(t *testing.T) {
	for name, declined := range map[string]bool{"agreed since": false, "declined there": true} {
		t.Run(name, func(t *testing.T) {
			env, _, extra := deletedEverywhere(t)
			if err := os.Remove(extra); err != nil {
				t.Fatal(err)
			}
			syncOnce(t, env, "in_sync")
			env.store.ClearPeerNote("game1", env.peer.ID, "deletions_known:")
			if owed, _ := env.store.DeletionsOwed("game1", "", env.peer.ID); len(owed) != 1 {
				t.Fatalf("setup: %d owed, want 1", len(owed))
			}
			write(t, env.remoteDir, "extra.dat", "extra")
			if declined {
				theirs, err := delta.BuildManifest(env.remoteDir)
				if err != nil {
					t.Fatal(err)
				}
				if err := env.store.SetPeerNote("game1", env.peer.ID, store.NoteDeclined, theirs.ManifestHash()); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
				t.Fatal(err)
			}
			_, notHere := os.Stat(filepath.Join(env.localDir, "extra.dat"))
			_, notThere := os.Stat(extra)
			if declined && notHere == nil {
				t.Error("a file of the save that was declined here was fetched from it")
			}
			if !declined && (notHere != nil || notThere != nil) {
				t.Errorf("brought back there: here %v, there %v, want it on both", notHere, notThere)
			}
		})
	}
}

// One device knowing says nothing about another, which may have been off: it
// is still told, and the file does not come back from it.
func TestDeletionsKnown_AnotherDeviceIsStillTold(t *testing.T) {
	env, third, extra := deletedEverywhere(t)
	if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	// The third was off, and lost what the two had agreed on besides.
	write(t, env.remoteDir, "extra.dat", "extra")
	if err := env.store.SetSyncState("game1", third.ID, []string{"save.dat"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := env.engine.SyncWithPeer(t.Context(), "game1", third); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(extra); err == nil {
		t.Error("the other device was never told of the deletion")
	}
	if _, err := os.Stat(filepath.Join(env.localDir, "extra.dat")); err == nil {
		t.Error("the deleted file came back from it")
	}
}

// Deletions the peer asked for are known to it. Others made here meanwhile,
// which it has not been told of, stay owed.
func TestDeletionsKnown_AskedForByThePeer(t *testing.T) {
	env, _ := twoPeers(t)
	owed := func() int {
		t.Helper()
		m, err := env.store.DeletionsOwed("game1", "", env.peer.ID)
		if err != nil {
			t.Fatal(err)
		}
		return len(m)
	}
	env.engine.DeletionsShared("game1", "", env.peer, map[string]string{"a.dat": "h1"})
	// A snapshot after it observes the same deletion, and says nothing new.
	if err := env.store.RecordDeletedFiles("game1", []store.DeletedFile{{Path: "a.dat", Hash: "h1"}}); err != nil {
		t.Fatal(err)
	}
	if n := owed(); n != 0 {
		t.Errorf("%d owed after the peer itself asked for it", n)
	}
	later := store.DeletedFile{Path: "mine.dat", Hash: "h2", DeletedAtMs: 1 << 52}
	if err := env.store.RecordDeletedFiles("game1", []store.DeletedFile{later}); err != nil {
		t.Fatal(err)
	}
	env.engine.DeletionsShared("game1", "", env.peer, map[string]string{"b.dat": "h3"})
	m, _ := env.store.DeletionsOwed("game1", "", env.peer.ID)
	if _, mine := m["mine.dat"]; !mine {
		t.Error("a deletion made here is taken as known to a peer that was never told")
	}
	// Other content under the same name is another deletion.
	if err := env.store.RecordDeletedFiles("game1", []store.DeletedFile{{Path: "a.dat", Hash: "other", DeletedAtMs: 1 << 52}}); err != nil {
		t.Fatal(err)
	}
	if m, _ := env.store.DeletionsOwed("game1", "", env.peer.ID); len(m) < 2 {
		t.Errorf("owes %v, want the new deletion of a.dat as well", m)
	}
}
