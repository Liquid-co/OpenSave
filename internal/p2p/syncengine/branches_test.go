package syncengine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/opensave/opensave/internal/delta"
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

// What there was to say about a save says nothing about the one on the branch
// switched to, also where that is the same save: a branch made from it.
func TestBranch_NothingIsKeptOfTheOneLeft(t *testing.T) {
	const theirs = "the peer's save"
	for name, before := range map[string]func(t *testing.T, env *engineEnv, theirs delta.Manifest){
		"served on that branch before": func(t *testing.T, env *engineEnv, theirs delta.Manifest) {
			write(t, env.localDir, "slot1.sav", "the peer's save")
			env.follow(t, "copy", 10)
			env.engine.NoteServed("game1", env.peer.ID, theirs)
			env.follow(t, "main", 20)
		},
		"a question is open": func(t *testing.T, env *engineEnv, theirs delta.Manifest) {
			write(t, env.localDir, "slot1.sav", "this device's save")
			env.engine.registerConflict("game1", env.peer, mustManifest(t, env.localDir), ManifestResponse{Manifest: theirs})
		},
		"declined": func(t *testing.T, env *engineEnv, theirs delta.Manifest) {
			write(t, env.localDir, "slot1.sav", "this device's save")
			if err := env.store.SetPeerNote("game1", env.peer.ID, store.NoteDeclined, theirs.ManifestHash()); err != nil {
				t.Fatal(err)
			}
		},
		"handed over to be deleted": func(t *testing.T, env *engineEnv, theirs delta.Manifest) {
			write(t, env.localDir, "slot1.sav", "this device's save")
			d := Decision{FilesToDeleteOnPeer: []string{"slot1.sav"}}
			env.engine.handOver("game1", "", env.peer, theirs, ManifestResponse{TakesDeletions: true}, &d)
			env.follow(t, "another", 10)
			if told := env.engine.ToDeleteBy("game1", env.peer.ID, theirs); len(told) > 0 {
				t.Errorf("the peer is told to delete %v", told)
			}
		},
		"emptied and not answered": func(t *testing.T, env *engineEnv, theirs delta.Manifest) {
			if err := env.store.SetDeletionHold("game1", store.HoldAsking, 1, map[string][]string{"": {"slot1.sav", "slot2.sav"}}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := setupEngine(t)
			write(t, env.remoteDir, "slot1.sav", theirs)
			there := mustManifest(t, env.remoteDir)
			before(t, env, there)
			env.transport.remoteBranch, env.transport.branchSince = "copy", since(1000)
			if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(filepath.Join(env.localDir, "slot1.sav")); activeBranch(t, env) != "copy" || string(got) != theirs {
				t.Errorf("on %q with %q", activeBranch(t, env), got)
			}
			if !hasFile(env.remoteDir, "slot1.sav") {
				t.Error("deleted on the peer")
			}
			if len(env.engine.ActiveConflicts()) > 0 {
				t.Error("still asked which save to keep")
			}
			if held, err := env.engine.CheckHold("game1", true); held || err != nil {
				t.Errorf("held back: %v, %v", held, err)
			}
		})
	}
}

// follow puts the game on a branch as a sync does that follows another device.
func (env *engineEnv) follow(t *testing.T, branch string, sinceMs int64) {
	t.Helper()
	if _, err := env.engine.Snapshots.CreateBranch("game1", branch, false); err != nil && !strings.Contains(err.Error(), "already exists") {
		t.Fatal(err)
	}
	game, _ := env.store.GetGame("game1")
	defer env.engine.Writing("game1")()
	if ok, err := env.engine.followBranch(game, Peer{ID: "another"}, ManifestResponse{ActiveBranch: branch, BranchSince: since(sinceMs)}); err != nil || !ok {
		t.Fatalf("followed %v, %v", ok, err)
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

// What a peer reports of a sync can arrive while this device follows another one
// onto a new branch. Written down for that branch, the files of the old one read
// as deleted there, and the branch just started was held back as an emptied save.
func TestBranch_ALateReportIsNotWrittenDownForTheNextBranch(t *testing.T) {
	for name, report := range map[string]func(env *engineEnv, follow func()){
		"holding the same": func(env *engineEnv, follow func()) {
			m, err := delta.BuildManifest(env.localDir)
			if err != nil {
				t.Fatal(err)
			}
			var once sync.Once
			env.engine.DeviceSettingsFor = func(store.Game) []string { // asked for once the save was read
				once.Do(follow)
				return nil
			}
			env.engine.ConfirmInSync(context.Background(), "game1", env.peer, m.ManifestHash())
		},
		"having taken files": func(env *engineEnv, follow func()) {
			follow()
			env.engine.AddConfirmedLineageForRoot("game1", env.peer.ID, delta.PrimaryRoot, "main", []string{"slot1.sav"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := setupEngine(t)
			write(t, env.localDir, "slot1.sav", "save")
			write(t, env.remoteDir, "slot1.sav", "save")
			if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
				t.Fatal(err)
			}
			if _, err := env.engine.Snapshots.CreateBranch("game1", "fresh", false); err != nil {
				t.Fatal(err)
			}
			report(env, func() {
				game, _ := env.store.GetGame("game1")
				defer env.engine.Writing("game1")()
				if ok, err := env.engine.followBranch(game, Peer{ID: "another"}, ManifestResponse{ActiveBranch: "fresh", BranchSince: since(2000)}); err != nil || !ok {
					t.Errorf("followed %v, %v", ok, err)
				}
			})
			if shared, err := env.store.SharedFiles("game1"); err != nil || len(shared[delta.PrimaryRoot]) > 0 {
				t.Errorf("shared on the new branch: %v, %v, want nothing", shared, err)
			}
			if held, err := env.engine.CheckHold("game1", false); err != nil || held {
				t.Errorf("held back as emptied: %v, %v", held, err)
			}
		})
	}
}
