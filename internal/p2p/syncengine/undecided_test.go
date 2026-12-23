package syncengine

import (
	"context"
	"testing"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// A question waiting on the other device (undecided.go).

func syncOnce(t *testing.T, env *engineEnv, want string) {
	t.Helper()
	res, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer)
	if err != nil || res.Status != want {
		t.Fatalf("sync: %+v %v, want %s", res, err, want)
	}
}

// aheadOfPeer is this device having played on since the two last agreed. As
// far as it can tell the peer only has to take its save.
func aheadOfPeer(t *testing.T) *engineEnv {
	t.Helper()
	env := setupEngine(t)
	env.transport.undecided = []string{}
	write(t, env.localDir, "save.dat", "shared")
	write(t, env.remoteDir, "save.dat", "shared")
	syncOnce(t, env, "in_sync")
	write(t, env.localDir, "save.dat", "played on here")
	return env
}

func asksHere(env *engineEnv) bool {
	_, ok := env.engine.ActiveConflicts()["game1"]
	return ok
}

// The peer is asking its user which save to keep; this device only saw itself
// as newer, and went on saying that everything was backed up.
func TestUndecided_AskedHereTooWhileThePeerAsks(t *testing.T) {
	env := aheadOfPeer(t)
	syncOnce(t, env, "triggered_peer_pull")
	if asksHere(env) {
		t.Fatal("setup: asked with nobody asking")
	}
	env.transport.undecided = []string{delta.PrimaryRoot}
	syncOnce(t, env, "conflict")
	if !asksHere(env) {
		t.Fatal("the peer is waiting for an answer, and this device says nothing of it")
	}
	// Not handed back as a question of this device's own: each would then go
	// on asking because the other does.
	if u := env.engine.UndecidedAbout("game1", env.peer.ID); u == nil || len(u) != 0 {
		t.Errorf("told the peer that this device is asking too: %#v", u)
	}
	// Answered there: it goes here as well, and the two sync as before.
	env.transport.undecided = []string{}
	syncOnce(t, env, "triggered_peer_pull")
	if asksHere(env) {
		t.Error("still asking after the peer stopped")
	}
}

// Taking the peer's save here settles it on both.
func TestUndecided_TakingThePeersSaveHereSettlesIt(t *testing.T) {
	env := aheadOfPeer(t)
	env.transport.undecided = []string{delta.PrimaryRoot}
	syncOnce(t, env, "conflict")
	if _, err := env.engine.ResolveConflict(context.Background(), "game1", env.peer.ID, "keep-remote"); err != nil {
		t.Fatal(err)
	}
	if got := readSave(t, env.localDir, "save.dat"); got != "shared" {
		t.Errorf("save.dat is %q, want the peer's", got)
	}
	env.transport.undecided = []string{}
	syncOnce(t, env, "in_sync")
	if asksHere(env) || len(env.engine.WaitingThere()) != 0 {
		t.Error("something is still said to wait")
	}
}

// Only the peer has changed: this device takes its save, the two are the same
// and the peer's question goes by itself. Asking here would be one too many.
func TestUndecided_NotAskedHereWhenTakingThePeersSaveSettlesIt(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "shared")
	write(t, env.remoteDir, "save.dat", "shared")
	syncOnce(t, env, "in_sync")
	write(t, env.remoteDir, "save.dat", "played on there")
	env.transport.undecided = []string{delta.PrimaryRoot}
	syncOnce(t, env, "updated")
	if asksHere(env) {
		t.Error("asked about a save this device had only to take")
	}
}

// Its own question is one the peer is told about; one about another device, or
// in a location that agrees, is not.
func TestUndecided_OwnQuestionsAreToldToThatPeerOnly(t *testing.T) {
	env := keptMine(t)
	if u := env.engine.UndecidedAbout("game1", env.peer.ID); u == nil || len(u) != 0 {
		t.Fatalf("an answered question is still told: %#v", u)
	}
	write(t, env.localDir, "save.dat", "local, played on")
	write(t, env.remoteDir, "save.dat", "remote, played on")
	syncOnce(t, env, "conflict")
	if u := env.engine.UndecidedAbout("game1", env.peer.ID); len(u) != 1 || u[0] != delta.PrimaryRoot {
		t.Errorf("told %q, want the main location", u)
	}
	for _, other := range []string{"node_other", ""} {
		if u := env.engine.UndecidedAbout("game1", other); u == nil || len(u) != 0 {
			t.Errorf("a question about another device was told to %q: %#v", other, u)
		}
	}
}

// "Keep mine" was answered here and the peer still asks: this device says
// where the answer is wanted, until the peer has taken the save.
func TestUndecided_KeptHereAndStillAskedThere(t *testing.T) {
	env := keptMine(t) // a peer of a version that does not say
	waits := func() int { return len(env.engine.WaitingThere()) }
	changes := 0
	env.engine.Progress.OnConflict = func(string) { changes++ }
	if waits() != 1 {
		t.Fatalf("a peer that doesn't say whether it asks still holds the save declined here: %d waiting, want 1", waits())
	}
	w := env.engine.WaitingThere()[0]
	if w.GameID != "game1" || w.Root != "" || w.Peer.ID != env.peer.ID || w.Peer.Name != "Remote Device" {
		t.Errorf("waiting there: %+v", w)
	}

	// It says it is not asking: it may just not have looked yet.
	env.transport.undecided = []string{}
	syncOnce(t, env, "triggered_peer_pull")
	if waits() != 0 || changes != 1 {
		t.Errorf("said to wait on a device that asks nothing (%d, %d changes told)", waits(), changes)
	}
	env.transport.undecided = []string{delta.PrimaryRoot}
	syncOnce(t, env, "triggered_peer_pull")
	syncOnce(t, env, "triggered_peer_pull")
	if waits() != 1 || changes != 2 {
		t.Errorf("%d waiting after the peer said it asks, want 1 (%d changes told, want 2)", waits(), changes)
	}
	// Kept across a restart.
	restarted := New(env.store, keepingNothing(env.store), env.transport)
	if n := len(restarted.WaitingThere()); n != 1 {
		t.Errorf("%d waiting after a restart, want 1", n)
	}
	// Taken there: its report is enough, before the next sync.
	write(t, env.remoteDir, "save.dat", "local version")
	env.transport.undecided = []string{}
	m, err := delta.BuildManifest(env.localDir)
	if err != nil {
		t.Fatal(err)
	}
	env.engine.ConfirmInSync(context.Background(), "game1", env.peer, m.ManifestHash())
	if waits() != 0 || changes < 3 {
		t.Errorf("%d still waiting after the peer took the save (%d changes told)", waits(), changes)
	}
}

// What was declined of a game goes with a branch switch, untracking and
// unpairing, in its extra locations too.
func TestUndecided_NothingWaitsOnceTheGameHasMovedOn(t *testing.T) {
	for name, move := range map[string]func(env *engineEnv) error{
		"branch switch": func(env *engineEnv) error { env.engine.NoteBranchSwitch("game1", "main"); return nil },
		"untrack":       func(env *engineEnv) error { return env.store.ForgetGameSyncState("game1") },
		"unpair":        func(env *engineEnv) error { return env.store.UnpairPeer(env.peer.ID) },
	} {
		t.Run(name, func(t *testing.T) {
			env := keptMine(t)
			if err := env.store.SetPeerNote("game1", env.peer.ID, store.DeclinedNote("config"), "x"); err != nil {
				t.Fatal(err)
			}
			got := env.engine.WaitingThere()
			if len(got) != 2 || got[0].Root != "" || got[1].Root != "config" {
				t.Fatalf("setup: waiting %+v, want the main location and config", got)
			}
			if err := move(env); err != nil {
				t.Fatal(err)
			}
			if got := env.engine.WaitingThere(); len(got) != 0 {
				t.Errorf("still waiting: %+v", got)
			}
		})
	}
}
