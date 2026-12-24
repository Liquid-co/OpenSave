package syncengine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/opensave/opensave/internal/store"
)

// since is what a peer says of when it was switched to its branch.
func since(ms int64) *int64 { return &ms }

func hasFile(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

// A device that has followed another onto a new branch meets a third that has
// not heard of it yet: that one is to follow, not to be followed back.
func TestBranch_TheLaterChoiceIsFollowed(t *testing.T) {
	for name, c := range map[string]struct {
		here, there  int64  // when each was switched
		thirdOn      string // the peer's branch
		want         string
		asksToFollow bool
	}{
		"the peer has not heard of the switch": {here: 2000, there: 0, thirdOn: "main", want: "fresh", asksToFollow: true},
		"the peer was switched later":          {here: 2000, there: 3000, thirdOn: "speedrun", want: "speedrun"},
		"the peer was switched earlier":        {here: 3000, there: 2000, thirdOn: "speedrun", want: "fresh", asksToFollow: true},
		"at once: the same one on both":        {here: 2000, there: 2000, thirdOn: "speedrun", want: "speedrun"},
	} {
		t.Run(name, func(t *testing.T) {
			env := setupEngine(t)
			write(t, env.localDir, "slot1.sav", "old-save")
			if _, err := env.engine.Snapshots.CreateBranch("game1", "fresh", false); err != nil {
				t.Fatal(err)
			}
			// Followed here in a sync with another device.
			game, _ := env.store.GetGame("game1")
			done := env.engine.Writing("game1")
			if ok, err := env.engine.followBranch(game, Peer{ID: "another"}, ManifestResponse{ActiveBranch: "fresh", BranchSince: since(c.here)}); err != nil || !ok {
				t.Fatalf("followed %v, %v", ok, err)
			}
			done()

			write(t, env.remoteDir, "slot1.sav", "old-save")
			env.transport.remoteBranch, env.transport.branchSince = c.thirdOn, since(c.there)
			asked := env.transport.pullTriggers
			if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
				t.Fatal(err)
			}
			if got := activeBranch(t, env); got != c.want {
				t.Errorf("on branch %q, want %q", got, c.want)
			}
			if c.want == "fresh" && hasFile(env.localDir, "slot1.sav") {
				t.Error("the new branch was filled with the save of the old one")
			}
			if got := env.transport.pullTriggers > asked; got != c.asksToFollow {
				t.Errorf("asked the peer to follow: %v, want %v", got, c.asksToFollow)
			}
			if c.want == "speedrun" && env.store.BranchSince("game1", "speedrun") != c.there {
				t.Errorf("followed to a switch of %d, noted as %d", c.there, env.store.BranchSince("game1", "speedrun"))
			}
		})
	}
}

// A switch by hand comes after every switch this device knows of, a clock that
// is behind included.
func TestBranch_ASwitchByHandIsTheLatest(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "slot1.sav", "old-save")
	write(t, env.remoteDir, "slot1.sav", "old-save")
	const ahead = int64(1) << 50
	env.transport.remoteBranch, env.transport.branchSince = "main", since(ahead)
	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if _, err := env.engine.Snapshots.CreateBranch("game1", "fresh", false); err != nil {
		t.Fatal(err)
	}
	if switched, err := env.engine.SwitchBranch("game1", "fresh"); err != nil || !switched {
		t.Fatalf("switched %v, %v", switched, err)
	}
	if got := env.store.BranchSince("game1", "fresh"); got <= ahead {
		t.Errorf("switched at %d, which the peer takes for older than its %d", got, ahead)
	}
}

// Somebody switches the branch while a sync has read the save of the other
// one: none of its files is put into the new branch, and what it records as
// shared does not make the empty folder read as every file deleted.
func TestBranch_SwitchedWhileASyncRuns(t *testing.T) {
	for name, c := range map[string]struct {
		change func(t *testing.T, env *engineEnv) // since the two agreed
		at     func(env *engineEnv, do func())
	}{
		"a changed file arrives": {
			change: func(t *testing.T, env *engineEnv) { write(t, env.remoteDir, "slot1.sav", "two") },
			at:     func(env *engineEnv, do func()) { env.transport.onFetchBlocks = do },
		},
		"a new file arrives": {
			change: func(t *testing.T, env *engineEnv) { write(t, env.remoteDir, "slot2.sav", "new") },
			at:     func(env *engineEnv, do func()) { env.transport.onFetchBlocks = do },
		},
		"the save is handed over": {
			change: func(t *testing.T, env *engineEnv) { write(t, env.localDir, "slot1.sav", "two") },
			at:     func(env *engineEnv, do func()) { env.transport.onTriggerPull = do },
		},
		"the other device is asked": {
			change: func(t *testing.T, env *engineEnv) { write(t, env.remoteDir, "slot1.sav", "two") },
			at:     func(env *engineEnv, do func()) { env.transport.onFetchManifest = do },
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := setupEngine(t)
			env.transport.branchSince = since(0)
			write(t, env.localDir, "slot1.sav", "one")
			write(t, env.remoteDir, "slot1.sav", "one")
			if _, err := env.engine.SyncGame(context.Background(), "game1", []Peer{env.peer}); err != nil {
				t.Fatal(err)
			}
			if _, err := env.engine.Snapshots.CreateBranch("game1", "fresh", false); err != nil {
				t.Fatal(err)
			}
			c.change(t, env)
			switched := false
			c.at(env, func() {
				if switched {
					return
				}
				switched = true
				if _, err := env.engine.SwitchBranch("game1", "fresh"); err != nil {
					t.Error(err)
				}
			})
			if _, err := env.engine.SyncGame(context.Background(), "game1", []Peer{env.peer}); err != nil {
				t.Fatal(err)
			}
			left, err := os.ReadDir(env.localDir)
			if err != nil {
				t.Fatal(err)
			}
			if b := activeBranch(t, env); !switched || b != "fresh" || len(left) > 0 {
				t.Fatalf("switched %v, on %q with %v in it", switched, b, left)
			}
			files, _, err := env.store.GetSyncState("game1", env.peer.ID)
			if err != nil || len(files) > 0 || env.store.GetAgreedHash("game1", env.peer.ID) != "" {
				t.Errorf("still said to share files of the other branch: %v (%v)", files, err)
			}
			if n := env.store.PeerNote("game1", env.peer.ID, store.NoteLeftBranch); n != "main" {
				t.Errorf("noted as left %q, want main", n)
			}
		})
	}
}
