package syncengine

import (
	"context"
	"os"
	"path/filepath"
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
	// Nor as one being asked here already, for which the peer would drop its
	// own. Any other device that holds the peer's save need not ask, though.
	if c := env.engine.UndecidedCopies("game1", env.peer.ID); len(c) != 0 {
		t.Errorf("told the peer its save is being asked about here: %v", c)
	}
	if c := env.engine.UndecidedCopies("game1", "node_third"); c[delta.PrimaryRoot] == "" {
		t.Errorf("told a third device %v, want the save the peer asks about", c)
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

// The question had waited a while, and the other device was played on in the
// meantime. "Keep mine" is about the save it has now, not the one it had when
// the question came up: this device's next sync took that for a change to
// follow, and the save just kept was replaced.
func TestUndecided_KeepMineIsAboutThePeersSaveOfNow(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "shared")
	write(t, env.remoteDir, "save.dat", "shared")
	syncOnce(t, env, "in_sync")
	write(t, env.localDir, "save.dat", "mine")
	write(t, env.remoteDir, "save.dat", "theirs")
	syncOnce(t, env, "conflict")
	write(t, env.remoteDir, "save.dat", "theirs, played on")
	if _, err := env.engine.ResolveConflict(context.Background(), "game1", env.peer.ID, "keep-local"); err != nil {
		t.Fatal(err)
	}
	syncOnce(t, env, "triggered_peer_pull")
	if got := readSave(t, env.localDir, "save.dat"); got != "mine" {
		t.Errorf("save.dat is %q after \"keep mine\"", got)
	}
}

// twoPeers is this device and two others, all three having held "shared". The
// fake peer answers for both, so what is in its folder is on both of them.
func twoPeers(t *testing.T) (*engineEnv, Peer) {
	t.Helper()
	env := setupEngine(t)
	env.transport.undecided = []string{}
	third := Peer{ID: "node_third", Name: "Third Device", Address: "127.0.0.1", Port: 9998}
	if err := env.store.UpsertPeer(store.Peer{ID: third.ID, Name: third.Name, Address: third.Address, Port: third.Port, Status: "online"}); err != nil {
		t.Fatal(err)
	}
	write(t, env.localDir, "save.dat", "shared")
	write(t, env.remoteDir, "save.dat", "shared")
	syncOnce(t, env, "in_sync")
	syncWith(t, env, third, "in_sync")
	return env, third
}

func syncWith(t *testing.T, env *engineEnv, peer Peer, want string) {
	t.Helper()
	res, err := env.engine.SyncWithPeer(context.Background(), "game1", peer)
	if err != nil || res.Status != want {
		t.Fatalf("sync with %s: %+v %v, want %s", peer.Name, res, err, want)
	}
}

// "Keep mine" was said about a save another device holds a copy of too. It is
// the same choice, so it is not asked again for that device.
func TestUndecided_DeclinedOnceForEveryDeviceThatHoldsIt(t *testing.T) {
	env, third := twoPeers(t)
	write(t, env.localDir, "save.dat", "mine")
	write(t, env.remoteDir, "save.dat", "theirs")
	syncOnce(t, env, "conflict")
	if _, err := env.engine.ResolveConflict(context.Background(), "game1", env.peer.ID, "keep-local"); err != nil {
		t.Fatal(err)
	}
	syncWith(t, env, third, "triggered_peer_pull")
	syncWith(t, env, third, "triggered_peer_pull")
	if asksHere(env) {
		t.Error("asked again about a save that was already declined")
	}
	if got := readSave(t, env.localDir, "save.dat"); got != "mine" {
		t.Errorf("save.dat is %q, want the one that was kept", got)
	}
	// Another save on that device is another choice.
	write(t, env.localDir, "save.dat", "mine, played on")
	write(t, env.remoteDir, "save.dat", "a third save")
	env.store.ClearPeerNote("game1", third.ID, store.NoteDeclined)
	syncWith(t, env, third, "conflict")
	if !asksHere(env) {
		t.Error("nobody was asked about a save never seen before")
	}
}

// Another device holds the same save as this one and its owner is already
// asked about it: asking here as well would be the same question twice. The
// moment that question is gone and the two still differ, it is asked here.
func TestUndecided_NotAskedTwiceAboutOneSave(t *testing.T) {
	env, _ := twoPeers(t)
	write(t, env.localDir, "save.dat", "mine")
	write(t, env.remoteDir, "save.dat", "theirs")
	m, err := delta.BuildManifest(env.localDir)
	if err != nil {
		t.Fatal(err)
	}
	env.transport.undecidedCopies = map[string]string{delta.PrimaryRoot: m.ManifestHash()}
	syncOnce(t, env, "peer_asking")
	if asksHere(env) {
		t.Error("asked here about the save the other device is already asking about")
	}
	env.transport.undecidedCopies = map[string]string{delta.PrimaryRoot: "some other save"}
	syncOnce(t, env, "conflict")
	if !asksHere(env) {
		t.Error("the other device asks about another save, and nobody about these two")
	}
	if got := env.engine.UndecidedCopies("game1", env.peer.ID); len(got) != 1 || got[delta.PrimaryRoot] == "" || got[delta.PrimaryRoot] == m.ManifestHash() {
		t.Errorf("told the others it is asking about %q, want the peer's copy", got)
	}
}

// Asked here first, and then on the other device about the same save, held by
// a third one as well: the question here goes, unless it is about this device.
func TestUndecided_NoLongerAskedHereOnceItIsThere(t *testing.T) {
	env, third := twoPeers(t)
	write(t, env.localDir, "save.dat", "mine")
	write(t, env.remoteDir, "save.dat", "theirs")
	syncOnce(t, env, "conflict")
	mine, theirs := manifestIn(t, env.localDir).ManifestHash(), manifestIn(t, env.remoteDir).ManifestHash()

	// The other side of it: a device asking about the save here, when the
	// question here is about that same save on another one, looks again. One
	// that is not asking has no reason to.
	nudges := env.transport.pullTriggers
	syncWith(t, env, third, "conflict")
	if env.transport.pullTriggers != nudges {
		t.Error("a device that is not asking was told to look again")
	}
	env.transport.undecided = []string{delta.PrimaryRoot}
	env.transport.undecidedCopies = map[string]string{delta.PrimaryRoot: mine}
	syncWith(t, env, third, "conflict")
	if env.transport.pullTriggers != nudges+1 {
		t.Error("the third device was not told to look again")
	}

	syncOnce(t, env, "conflict")
	env.transport.undecided = []string{}
	env.transport.undecidedCopies = map[string]string{delta.PrimaryRoot: theirs}
	syncOnce(t, env, "conflict")
	if !asksHere(env) {
		t.Fatal("no longer asked, while the other device asks this one, or about another save")
	}
	env.transport.undecidedCopies = map[string]string{delta.PrimaryRoot: mine}
	syncOnce(t, env, "peer_asking")
	if asksHere(env) {
		t.Error("still asked here about the save the other device is asking about")
	}
}

// The question here is about another device's save. A third device this one
// had been in step with has gone on with that save: chosen there, so chosen.
// Not where this device has been played on since: then it is asked still.
func TestUndecided_AnsweredOnAnotherDevice(t *testing.T) {
	for name, playedOn := range map[string]bool{"in step": false, "played on since": true} {
		t.Run(name, func(t *testing.T) {
			env, third := twoPeers(t)
			write(t, env.localDir, "save.dat", "mine")
			write(t, env.remoteDir, "save.dat", "mine")
			syncWith(t, env, third, "in_sync")
			write(t, env.remoteDir, "save.dat", "theirs")
			syncOnce(t, env, "conflict")
			if playedOn {
				write(t, env.localDir, "save.dat", "mine, played on")
				syncWith(t, env, third, "conflict")
				if !asksHere(env) {
					t.Error("a save played on since was given up without asking")
				}
				return
			}
			syncWith(t, env, third, "updated")
			if asksHere(env) {
				t.Error("still asking after the choice was made")
			}
			if got := readSave(t, env.localDir, "save.dat"); got != "theirs" {
				t.Errorf("save.dat is %q, want the one that was chosen", got)
			}
		})
	}
}

// What is compared, and what "Keep mine" declines, is the save each has now.
func TestUndecided_AWaitingQuestionKeepsUpToDate(t *testing.T) {
	env, _ := twoPeers(t)
	write(t, env.localDir, "save.dat", "mine")
	write(t, env.remoteDir, "save.dat", "theirs")
	syncOnce(t, env, "conflict")
	changes := 0
	env.engine.Progress.OnConflict = func(string) { changes++ }
	syncOnce(t, env, "conflict")
	if changes != 0 {
		t.Errorf("told %d times of a question that has not changed", changes)
	}
	write(t, env.remoteDir, "save.dat", "theirs, played on for a while")
	syncOnce(t, env, "conflict")
	c := env.engine.ActiveConflicts()["game1"]
	if want := int64(len("theirs, played on for a while")); c.RemoteStats.TotalBytes != want || changes != 1 {
		t.Errorf("compares with a save of %d bytes, want %d (told %d times, want 1)", c.RemoteStats.TotalBytes, want, changes)
	}
}

// A file deleted here is remembered as deleted, for the next sync to pass on.
// Choosing the other device's save, which has the file, takes that back: it
// is part of the save that was chosen, here and there. In 2.5.0 the file was
// skipped here, and the next sync then deleted it on the device whose save had
// just been chosen.
func TestUndecided_TheirSaveBringsBackWhatWasDeletedHere(t *testing.T) {
	remove := func(t *testing.T, dir string) {
		t.Helper()
		if err := os.Remove(filepath.Join(dir, "extra.dat")); err != nil {
			t.Fatal(err)
		}
	}
	has := func(dir string) bool {
		_, err := os.Stat(filepath.Join(dir, "extra.dat"))
		return err == nil
	}
	for name, elsewhere := range map[string]bool{"chosen here": false, "chosen on another device": true} {
		t.Run(name, func(t *testing.T) {
			env, third := twoPeers(t)
			write(t, env.localDir, "extra.dat", "extra")
			write(t, env.remoteDir, "extra.dat", "extra")
			syncOnce(t, env, "in_sync")
			syncWith(t, env, third, "in_sync")
			m, err := delta.BuildManifest(env.localDir)
			if err != nil {
				t.Fatal(err)
			}
			remove(t, env.localDir)
			if err := env.store.RecordDeletedFiles("game1", []store.DeletedFile{{Path: "extra.dat", Hash: m.Files["extra.dat"].Hash}}); err != nil {
				t.Fatal(err)
			}
			write(t, env.localDir, "save.dat", "mine")
			if elsewhere {
				// The third device has what this one has, the deletion too.
				remove(t, env.remoteDir)
				write(t, env.remoteDir, "save.dat", "mine")
				syncWith(t, env, third, "in_sync")
				write(t, env.remoteDir, "extra.dat", "extra")
			}
			write(t, env.remoteDir, "save.dat", "theirs")
			syncOnce(t, env, "conflict")
			if elsewhere {
				syncWith(t, env, third, "updated")
			} else if _, err := env.engine.ResolveConflict(context.Background(), "game1", env.peer.ID, "keep-remote"); err != nil {
				t.Fatal(err)
			}
			if got := readSave(t, env.localDir, "save.dat"); got != "theirs" {
				t.Errorf("save.dat is %q, want theirs", got)
			}
			if !has(env.localDir) {
				t.Error("the chosen save arrived without the file that had been deleted here")
			}
			syncOnce(t, env, "in_sync")
			if !has(env.remoteDir) {
				t.Error("the file was deleted from the save that was chosen")
			}
		})
	}
}

// Answered on the other device, a question goes from here when that device
// says that the two hold the same, not at the next sync.
func TestUndecided_AnsweredThere(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "one")
	write(t, env.remoteDir, "save.dat", "one")
	syncOnce(t, env, "in_sync")
	write(t, env.localDir, "save.dat", "mine")
	write(t, env.remoteDir, "save.dat", "theirs")
	syncOnce(t, env, "conflict")

	told := 0
	env.engine.Progress.OnConflict = func(string) { told++ }
	write(t, env.remoteDir, "save.dat", "mine") // "Keep the other one's", there
	m, err := delta.BuildManifest(env.localDir)
	if err != nil {
		t.Fatal(err)
	}
	env.engine.ConfirmInSync(context.Background(), "game1", Peer{ID: "another"}, m.ManifestHash())
	if len(env.engine.ActiveConflicts()) != 1 {
		t.Error("the question went although it is about another device")
	}
	env.engine.ConfirmInSync(context.Background(), "game1", env.peer, m.ManifestHash())
	if len(env.engine.ActiveConflicts()) != 0 || told != 1 {
		t.Errorf("still asked after it was answered there (%d changes told, want 1)", told)
	}
}

// "Keep mine" was said about one device's save, and then about another's. If
// the first of them takes the other's, what it holds is still a save declined
// here, and not a newer one to take: it replaced the one that was kept.
func TestUndecided_DeclinedOnOneDeviceAndTakenByAnother(t *testing.T) {
	env, third := twoPeers(t)
	write(t, env.localDir, "save.dat", "mine")
	for _, d := range []struct {
		peer Peer
		save string
	}{{env.peer, "theirs"}, {third, "the third's"}} {
		write(t, env.remoteDir, "save.dat", d.save)
		syncWith(t, env, d.peer, "conflict")
		if _, err := env.engine.ResolveConflict(context.Background(), "game1", d.peer.ID, "keep-local"); err != nil {
			t.Fatal(err)
		}
	}
	// The first device now holds the third's.
	syncOnce(t, env, "triggered_peer_pull")
	syncOnce(t, env, "triggered_peer_pull")
	if got := readSave(t, env.localDir, "save.dat"); got != "mine" {
		t.Errorf("save.dat is %q, want the one that was kept", got)
	}
	// A save never declined is taken as before.
	write(t, env.remoteDir, "save.dat", "theirs, played on")
	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if got := readSave(t, env.localDir, "save.dat"); got != "theirs, played on" {
		t.Errorf("save.dat is %q, want the newer one of the other device", got)
	}
}

// The same for another save location of the game.
func TestUndecided_ALocationDeclinedOnOneDeviceAndTakenByAnother(t *testing.T) {
	env, third := twoPeers(t)
	here, there := t.TempDir(), t.TempDir()
	env.engine.Transport = &rootsTransport{fakeTransport: env.transport, roots: map[string]string{"config": there}}
	if err := env.store.AddGameRoot("game1", "config", here); err != nil {
		t.Fatal(err)
	}
	write(t, here, "config.ini", "shared")
	write(t, there, "config.ini", "shared")
	syncOnce(t, env, "in_sync")
	syncWith(t, env, third, "in_sync")
	write(t, here, "config.ini", "mine")
	for _, d := range []struct {
		peer Peer
		save string
	}{{env.peer, "theirs"}, {third, "the third's"}} {
		write(t, there, "config.ini", d.save)
		syncWith(t, env, d.peer, "in_sync")
		if err := env.engine.ResolveRootConflict(context.Background(), "game1", d.peer.ID, "config", "keep-local"); err != nil {
			t.Fatal(err)
		}
	}
	syncOnce(t, env, "in_sync") // the save itself is the same on both
	if got := readSave(t, here, "config.ini"); got != "mine" {
		t.Errorf("config.ini is %q, want the one that was kept", got)
	}
}

// A device that had this one's save and then went over to one declined here
// made the later choice, and is followed.
func TestUndecided_DeclinedHereAndChosenThereLater(t *testing.T) {
	env, third := twoPeers(t)
	write(t, env.localDir, "save.dat", "mine")
	write(t, env.remoteDir, "save.dat", "the third's")
	syncWith(t, env, third, "conflict")
	if _, err := env.engine.ResolveConflict(context.Background(), "game1", third.ID, "keep-local"); err != nil {
		t.Fatal(err)
	}
	write(t, env.remoteDir, "save.dat", "mine")
	syncOnce(t, env, "in_sync")
	mine := env.store.GetAgreedHash("game1", env.peer.ID)
	write(t, env.remoteDir, "save.dat", "the third's")
	m, err := delta.BuildManifest(env.remoteDir)
	if err != nil {
		t.Fatal(err)
	}
	env.transport.agreed = map[string]Agreed{delta.PrimaryRoot: {Agreement: store.Agreement{
		Hash: mine, Count: env.store.AgreementWith("game1", env.peer.ID, delta.PrimaryRoot).Count, Since: []string{mine, m.ManifestHash()}}}}
	syncOnce(t, env, "updated")
	if got := readSave(t, env.localDir, "save.dat"); got != "the third's" {
		t.Errorf("save.dat is %q, want what the other device went on with", got)
	}
}

// And once the device it was declined on has moved on, to this one's save, the
// other that took it before still holds a save declined here.
func TestUndecided_DeclinedOnADeviceThatHasMovedOn(t *testing.T) {
	env, third := twoPeers(t)
	write(t, env.localDir, "save.dat", "mine")
	for _, d := range []struct {
		peer Peer
		save string
	}{{env.peer, "theirs"}, {third, "the third's"}} {
		write(t, env.remoteDir, "save.dat", d.save)
		syncWith(t, env, d.peer, "conflict")
		if _, err := env.engine.ResolveConflict(context.Background(), "game1", d.peer.ID, "keep-local"); err != nil {
			t.Fatal(err)
		}
	}
	write(t, env.remoteDir, "save.dat", "mine")
	syncWith(t, env, third, "in_sync")
	write(t, env.remoteDir, "save.dat", "the third's")
	syncOnce(t, env, "triggered_peer_pull")
	if got := readSave(t, env.localDir, "save.dat"); got != "mine" {
		t.Errorf("save.dat is %q, want the one that was kept", got)
	}
}
