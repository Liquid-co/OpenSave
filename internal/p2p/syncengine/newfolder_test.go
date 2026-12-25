package syncengine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// anotherFolder points the test game at a folder of its own.
func anotherFolder(t *testing.T, env *engineEnv) string {
	t.Helper()
	game, err := env.store.GetGame("game1")
	if err != nil {
		t.Fatal(err)
	}
	game.SavePath = t.TempDir()
	if err := env.store.UpdateGame(game); err != nil {
		t.Fatal(err)
	}
	return game.SavePath
}

// A report compares the save with the peer's while the folder is changed: what
// it found was about the folder before. Written down all the same, the new
// folder began with an agreement about the old one.
func TestNewFolder_AComparisonOfTheOldFolderIsNotWrittenDown(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "same")
	write(t, env.remoteDir, "save.dat", "same")
	env.transport.onFetchManifest = func() { anotherFolder(t, env) }
	env.engine.RefreshLineage(context.Background(), "game1", env.peer)

	if got := env.store.GetAgreedHash("game1", env.peer.ID); got != "" {
		t.Errorf("agreed on %q, in a folder nobody has compared", got)
	}
	if files, _, _ := env.store.GetSyncState("game1", env.peer.ID); len(files) != 0 {
		t.Errorf("shared files = %v, want none", files)
	}
	if !env.store.NewFolder("game1", env.peer.ID, "") {
		t.Error("the new folder counts as settled with the peer")
	}
}

// A save read just before the game was given another folder, or switched to
// another branch, is not one this device has held where it is now. Noted all the
// same, the old copy in the new folder had gone on from the save that the other
// device has, and replaced it. Nor is the one before a restore noted after the
// one restored, which was then not the last one here.
func TestNewFolder_ASaveReadBeforeIsNotOneHeldThere(t *testing.T) {
	ctx := context.Background()
	readers := map[string]func(env *engineEnv, m delta.Manifest){
		"the peer holds the same": func(env *engineEnv, m delta.Manifest) {
			env.engine.ConfirmInSync(ctx, "game1", env.peer, m.ManifestHash())
		},
		"the peer took files": func(env *engineEnv, _ delta.Manifest) { env.engine.RefreshLineage(ctx, "game1", env.peer) },
		"in another location": func(env *engineEnv, m delta.Manifest) {
			at := env.engine.whereSaveIs("game1")
			since, _ := env.store.GameRootsMappedSince("game1")
			env.engine.refreshRootLineage(ctx, "game1", at, remoteWithRoots(ProtoMultiRoot, map[string]delta.RootManifest{"config": {Files: m.Files}}), env.peer, since)
		},
		"a change of what shouldn't be synced": func(env *engineEnv, _ delta.Manifest) { env.engine.NoteHeldNow(ctx, "game1") },
	}
	moves := map[string]func(env *engineEnv){
		"another folder": func(env *engineEnv) { anotherFolder(t, env) },
		"another branch": func(env *engineEnv) {
			if _, err := env.engine.SwitchBranch("game1", "fresh"); err != nil {
				t.Error(err)
			}
		},
		"another folder of the other location": func(env *engineEnv) {
			if err := env.store.AddGameRoot("game1", "config", t.TempDir()); err != nil {
				t.Error(err)
			}
		},
	}
	moves["a save restored"] = func(env *engineEnv) {
		defer env.engine.Writing("game1")()
		config, err := env.engine.folderOf("game1", "config")
		if err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{env.localDir, config} {
			write(t, dir, "save.dat", "the one restored")
		}
		env.engine.NoteSave("game1", true)
	}
	for move, moved := range moves {
		for name, read := range readers {
			t.Run(move+", "+name, func(t *testing.T) {
				env := setupEngine(t)
				config := t.TempDir()
				for _, dir := range []string{env.localDir, env.remoteDir, config} {
					write(t, dir, "save.dat", "the save")
				}
				if err := env.store.AddGameRoot("game1", "config", config); err != nil {
					t.Fatal(err)
				}
				if _, err := env.engine.Snapshots.CreateBranch("game1", "fresh", false); err != nil {
					t.Fatal(err)
				}
				m, err := delta.BuildManifest(env.localDir)
				if err != nil {
					t.Fatal(err)
				}
				done := false
				env.engine.DeviceSettingsFor = func(store.Game) []string { // asked for as the save is read
					if !done {
						done = true
						moved(env)
					}
					return nil
				}
				read(env, m)
				hash := m.RootHash(delta.PrimaryRoot)
				if move != "another folder of the other location" && env.store.HasHeld("game1", "", hash) {
					t.Error("counts as held in the main folder")
				}
				if move != "another folder" && env.store.HasHeld("game1", "config", hash) {
					t.Error("counts as held in the other location")
				}
			})
		}
	}
}

// A snapshot of a save and a restore at the same moment: the save restored is
// the last one here, and not the one the snapshot was of.
func TestNoteSave_IsNotLateForARestore(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "at first")
	env.engine.NoteSave("game1", false)
	first, err := delta.BuildManifest(env.localDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetAgreedHash("game1", env.peer.ID, first.RootHash(delta.PrimaryRoot)); err != nil {
		t.Fatal(err)
	}
	write(t, env.localDir, "save.dat", "played on")

	restored := make(chan string, 1)
	var asked atomic.Bool
	env.engine.DeviceSettingsFor = func(store.Game) []string { // asked for once the save was read
		if asked.Swap(true) {
			return nil
		}
		go func() {
			defer env.engine.Writing("game1")()
			write(t, env.localDir, "save.dat", "the one restored")
			env.engine.NoteSave("game1", true)
			m, _ := delta.BuildManifest(env.localDir)
			restored <- m.RootHash(delta.PrimaryRoot)
		}()
		time.Sleep(300 * time.Millisecond) // long enough for all of it, unless it is kept waiting
		return nil
	}
	env.engine.NoteSave("game1", false)
	want := <-restored
	if since := env.store.AgreementWith("game1", env.peer.ID, delta.PrimaryRoot).Since; len(since) != 2 || since[1] != want {
		t.Errorf("held since: %v; want the save played on, and then the one restored, %s", since, want)
	}
}

// The peer says what it pulled, after the folder it pulled from was replaced.
func TestNewFolder_WhatThePeerTookWasInTheOldFolder(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "v1")
	anotherFolder(t, env)
	env.engine.AddConfirmedLineage("game1", env.peer.ID, []string{"save.dat"})
	if files, _, _ := env.store.GetSyncState("game1", env.peer.ID); len(files) != 0 {
		t.Errorf("shared files = %v, though none is in this folder: the next sync reads it as deleted here", files)
	}
}

// A snapshot of the old folder does not show that the new one ever held a save.
func TestNewFolder_WhatTheOldFolderHeldIsNotHistory(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "v1")
	if _, err := env.engine.Snapshots.Create("game1", "", true); err != nil {
		t.Fatal(err)
	}
	m, err := delta.BuildManifest(env.localDir)
	if err != nil {
		t.Fatal(err)
	}
	if !env.engine.HeldState("game1", manifestHeldKey(m)) {
		t.Fatal("setup: the save was held, and is not known to have been")
	}
	anotherFolder(t, env)
	if env.engine.HeldState("game1", manifestHeldKey(m)) {
		t.Error("a save of the old folder counts as held in the new one")
	}
}

// Files of one name on both devices are not files they share until the two
// have synced. Recorded as shared, the game read as one synced before.
func TestRefreshLineage_SharesNothingOfAGameNeverSynced(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "mine")
	write(t, env.remoteDir, "save.dat", "theirs")
	env.engine.RefreshLineage(context.Background(), "game1", env.peer)
	if env.store.HasSynced("game1", env.peer.ID, "") {
		t.Error("two saves nobody has compared count as synced")
	}
}

// Over the LAN and the relay alike, a location is left out of what a peer is
// served until it is settled, and no other is.
func TestNewFolder_OnlyTheNewOneIsWithheld(t *testing.T) {
	env := setupEngine(t)
	for _, name := range []string{"config", "mods"} {
		if err := env.store.AddGameRoot("game1", name, t.TempDir()); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.store.AddGameRoot("game1", "config", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	m := delta.Manifest{Extra: map[string]delta.RootManifest{"config": {}, "mods": {}}}
	id := env.peer.ID
	if env.engine.WithholdFrom("game1", id, nil) != "" {
		t.Error("the main save is withheld for another location's folder")
	}
	out, whole := env.engine.WithoutNewFolders("game1", id, nil, m)
	if _, has := out.Extra["config"]; has || whole || len(out.Extra) != 1 {
		t.Errorf("served %v (whole %v), want mods alone", out.Extra, whole)
	}
	if len(m.Extra) != 2 {
		t.Error("the manifest passed in was changed")
	}
	// The peer has a new folder too, but for something else.
	if _, whole := env.engine.WithoutNewFolders("game1", id, []string{"", "mods"}, m); whole {
		t.Error("served to a peer that still has its side of the agreement on it")
	}
	if _, whole := env.engine.WithoutNewFolders("game1", id, []string{"config"}, m); !whole {
		t.Error("withheld from a peer with nothing left to misread it against")
	}
	anotherFolder(t, env)
	if env.engine.WithholdFrom("game1", id, []string{"config"}) == "" || env.engine.WithholdFrom("game1", id, []string{""}) != "" {
		t.Error("the main save goes by the main folder alone")
	}
}

// "Keep mine" turned the peer's save down for the one in the old folder. Kept
// for the new one, the peer was asked over and over to take a save it is not
// served, and nobody was asked.
func TestNewFolder_AnAnswerAboutTheOldOneIsNotAboutThis(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "mine")
	write(t, env.remoteDir, "save.dat", "theirs")
	ctx := context.Background()
	if res, err := env.engine.SyncWithPeer(ctx, "game1", env.peer); err != nil || res.Status != "conflict" {
		t.Fatalf("setup: %+v, %v", res, err)
	}
	if _, err := env.engine.ResolveConflict(ctx, "game1", env.peer.ID, "keep-local"); err != nil {
		t.Fatal(err)
	}
	write(t, anotherFolder(t, env), "save.dat", "another save")
	res, err := env.engine.SyncWithPeer(ctx, "game1", env.peer)
	if err != nil || res.Status != "conflict" {
		t.Errorf("the new folder's save: %+v, %v, want a question", res, err)
	}
}
