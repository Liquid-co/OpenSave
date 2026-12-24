package syncengine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// The per-game time says when this device and a peer were seen to hold the
// same save. Asking the peer to take one is not that: a peer still asking its
// own user, asleep, or busy, takes it later or never, and the app went on
// saying "synced just now" over two different saves, renewed every minute.

// rootsTransport is a fakeTransport whose peer has other locations too: a
// folder each, by name.
type rootsTransport struct {
	*fakeTransport
	roots map[string]string
}

func (r *rootsTransport) FetchManifest(ctx context.Context, peer Peer, gameID string, q ManifestQuery) (ManifestResponse, error) {
	res, err := r.fakeTransport.FetchManifest(ctx, peer, gameID, q)
	if err != nil {
		return res, err
	}
	res.Proto = ProtoMultiRoot
	res.Manifest.Extra = map[string]delta.RootManifest{}
	for name, dir := range r.roots {
		m, err := delta.BuildManifest(dir)
		if err != nil {
			return res, err
		}
		res.Manifest.Extra[name] = delta.RootManifest{Files: m.Files, Dirs: m.Dirs}
	}
	return res, nil
}

func (r *rootsTransport) FetchBlocks(ctx context.Context, peer Peer, ref FileRef, blockIndices []int, blockSize int) ([]BlockData, error) {
	if dir, ok := r.roots[ref.Root]; ok {
		return (&fakeTransport{remoteDir: dir}).FetchBlocks(ctx, peer, ref, blockIndices, blockSize)
	}
	return r.fakeTransport.FetchBlocks(ctx, peer, ref, blockIndices, blockSize)
}

func (r *rootsTransport) DeleteRemote(ctx context.Context, peer Peer, ref FileRef) error {
	if dir, ok := r.roots[ref.Root]; ok {
		return os.Remove(filepath.Join(dir, filepath.FromSlash(ref.RelPath)))
	}
	return r.fakeTransport.DeleteRemote(ctx, peer, ref)
}

// stamps is the game's time with the peer, and the device's.
func stamps(t *testing.T, env *engineEnv) (game, device string) {
	t.Helper()
	all, err := env.store.GameLastSynced("game1")
	if err != nil {
		t.Fatal(err)
	}
	p, err := env.store.GetPeer(env.peer.ID)
	if err != nil {
		t.Fatal(err)
	}
	return all[env.peer.ID], p.LastSynced.String
}

func syncGame(t *testing.T, env *engineEnv, want string) {
	t.Helper()
	res, err := env.engine.SyncGame(context.Background(), "game1", []Peer{env.peer})
	if err != nil {
		t.Fatal(err)
	}
	if got := res[env.peer.ID].Status; got != want {
		t.Fatalf("the sync came to %q, want %q", got, want)
	}
}

// Nothing says the peer took the save until it does.
func TestSyncedStamp_ASaveOnlyOfferedIsNotSynced(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "mine")

	syncGame(t, env, "triggered_peer_pull")
	game, device := stamps(t, env)
	if game != "" {
		t.Errorf("the peer was only asked to take the save, and the game reads as synced with it at %s", game)
	}
	if device == "" {
		t.Error("the two devices did talk, and the device has no time for it")
	}

	// It takes it, and says so.
	write(t, env.remoteDir, "save.dat", "mine")
	env.engine.RefreshLineage(context.Background(), "game1", env.peer)
	if game, _ := stamps(t, env); game == "" {
		t.Error("the peer took the save and reported it, and the game still reads as never synced")
	}
}

// Taking part of a save and offering the rest leaves the two different.
func TestSyncedStamp_HalfOfItOfferedIsNotSynced(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "mine.dat", "mine")
	write(t, env.remoteDir, "theirs.dat", "theirs")
	if err := env.store.UpdatePeerLastSynced(env.peer.ID, "2099-01-01T00:00:00.000Z"); err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetSyncState("game1", env.peer.ID, []string{"old.dat"}, nil); err != nil {
		t.Fatal(err)
	}
	syncGame(t, env, "updated_bidirectional")
	if game, _ := stamps(t, env); game != "" {
		t.Errorf("the peer still lacks mine.dat, and the game reads as synced with it at %s", game)
	}
}

// What the peer sent is all here: the two are the same.
func TestSyncedStamp_ASaveTakenIsSynced(t *testing.T) {
	env := setupEngine(t)
	write(t, env.remoteDir, "save.dat", "theirs")
	syncGame(t, env, "updated")
	if game, _ := stamps(t, env); game == "" {
		t.Error("this device took the peer's save, and the game reads as never synced")
	}
}

func TestSyncedStamp_TheSameSaveIsSynced(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "same")
	write(t, env.remoteDir, "save.dat", "same")
	syncGame(t, env, "in_sync")
	if game, _ := stamps(t, env); game == "" {
		t.Error("the two hold the same save, and the game reads as never synced")
	}
}

// "Keep mine": the peer still holds the version turned down, and asks its own
// user about it. Each sync until then asks it again, and none is a sync.
func TestSyncedStamp_KeepMineIsNotSyncedUntilThePeerTakesIt(t *testing.T) {
	env := keptMine(t)
	if game, _ := stamps(t, env); game != "" {
		t.Errorf("answered on this device alone, and the game reads as synced at %s", game)
	}
	syncGame(t, env, "triggered_peer_pull")
	if game, _ := stamps(t, env); game != "" {
		t.Errorf("the peer still holds the version turned down, and the game reads as synced at %s", game)
	}
	write(t, env.remoteDir, "save.dat", "local version")
	syncGame(t, env, "in_sync")
	if game, _ := stamps(t, env); game == "" {
		t.Error("the peer took this device's version, and the game reads as never synced")
	}
}

// "Keep theirs" leaves both holding the peer's version.
func TestSyncedStamp_KeepTheirsIsSynced(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "local version")
	write(t, env.remoteDir, "save.dat", "remote version")
	syncGame(t, env, "conflict")
	if _, err := env.engine.ResolveConflict(context.Background(), "game1", env.peer.ID, "keep-remote"); err != nil {
		t.Fatal(err)
	}
	if game, _ := stamps(t, env); game == "" {
		t.Error("this device took the peer's version, and the game reads as never synced")
	}
}

// keepsFiles is a peer that answers a deletion and keeps the file, as one
// whose game has it open does.
type keepsFiles struct{ *fakeTransport }

func (keepsFiles) DeleteRemote(context.Context, Peer, FileRef) error { return nil }

// A deletion the peer did not carry out leaves the file there; one it is seen
// to have carried out leaves the two the same.
func TestSyncedStamp_ADeletionSentIsNotSyncedUntilSeen(t *testing.T) {
	env := setupEngine(t)
	env.engine.Transport = keepsFiles{env.transport}
	for _, f := range []string{"a.dat", "b.dat", "c.dat", "d.dat", "e.dat", "f.dat"} {
		write(t, env.localDir, f, f)
		write(t, env.remoteDir, f, f)
	}
	syncGame(t, env, "in_sync")
	if err := env.store.UpdateGamePeerLastSynced("game1", env.peer.ID, "2026-01-01T00:00:00.000Z"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(env.localDir, "a.dat")); err != nil {
		t.Fatal(err)
	}
	syncGame(t, env, "deletions_synced")
	if game, _ := stamps(t, env); game != "2026-01-01T00:00:00.000Z" {
		t.Errorf("the peer was only asked to delete a.dat, and the game reads as synced at %s", game)
	}
	env.engine.Transport = env.transport
	syncGame(t, env, "deletions_synced")
	if game, _ := stamps(t, env); game == "2026-01-01T00:00:00.000Z" {
		t.Error("the two hold the same files again, and the time did not move")
	}
}

// The save folder agreeing says nothing about a game's other locations: one
// only offered to the peer, or waiting on a decision, is not synced.
func TestSyncedStamp_AnotherLocationStillDifferentIsNotSynced(t *testing.T) {
	setup := func(t *testing.T) (env *engineEnv, here, there string) {
		env = setupEngine(t)
		here, there = t.TempDir(), t.TempDir()
		env.engine.Transport = &rootsTransport{fakeTransport: env.transport, roots: map[string]string{"config": there}}
		if err := env.store.AddGameRoot("game1", "config", here); err != nil {
			t.Fatal(err)
		}
		write(t, env.localDir, "save.dat", "same")
		write(t, env.remoteDir, "save.dat", "same")
		return env, here, there
	}
	t.Run("offered", func(t *testing.T) {
		env, here, there := setup(t)
		write(t, here, "config.ini", "mine")
		syncGame(t, env, "in_sync")
		if game, _ := stamps(t, env); game != "" {
			t.Errorf("the peer lacks config.ini, and the game reads as synced at %s", game)
		}
		write(t, there, "config.ini", "mine")
		syncGame(t, env, "in_sync")
		if game, _ := stamps(t, env); game == "" {
			t.Error("both locations are the same now, and the game reads as never synced")
		}
	})
	t.Run("offered while the save is taken", func(t *testing.T) {
		env, here, _ := setup(t)
		write(t, here, "config.ini", "mine")
		write(t, env.remoteDir, "slot2.dat", "theirs")
		syncGame(t, env, "updated")
		if game, _ := stamps(t, env); game != "" {
			t.Errorf("the peer lacks config.ini, and the game reads as synced at %s", game)
		}
	})
	t.Run("waiting on a decision", func(t *testing.T) {
		env, here, there := setup(t)
		write(t, here, "config.ini", "mine")
		write(t, there, "config.ini", "theirs")
		syncGame(t, env, "in_sync")
		if env.engine.rootConflict("game1", "config") == nil {
			t.Fatal("setup: no question about the config location")
		}
		if game, _ := stamps(t, env); game != "" {
			t.Errorf("config.ini differs on the two, and the game reads as synced at %s", game)
		}
	})
	t.Run("emptied here on purpose", func(t *testing.T) {
		env, _, there := setup(t)
		write(t, there, "config.ini", "both had it")
		if err := env.store.SetSyncStateForRoot("game1", env.peer.ID, "config", []string{"config.ini"}, nil); err != nil {
			t.Fatal(err)
		}
		if err := env.store.SetDeletionHold("game1", store.HoldConfirmed, 1, map[string][]string{"config": {"config.ini"}}); err != nil {
			t.Fatal(err)
		}
		syncGame(t, env, "in_sync")
		if _, err := os.Stat(filepath.Join(there, "config.ini")); err != nil {
			t.Fatalf("setup: the peer deletes its files in a sync of its own: %v", err)
		}
		if game, _ := stamps(t, env); game != "" {
			t.Errorf("the peer still has config.ini, and the game reads as synced at %s", game)
		}
	})
	t.Run("taken", func(t *testing.T) {
		env, here, there := setup(t)
		write(t, there, "config.ini", "theirs")
		syncGame(t, env, "in_sync")
		if got := readFile(t, here, "config.ini"); got != "theirs" {
			t.Fatalf("setup: config.ini here is %q", got)
		}
		if game, _ := stamps(t, env); game == "" {
			t.Error("this device took config.ini and the two are the same, and the game reads as never synced")
		}
	})
}
