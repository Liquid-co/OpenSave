package syncengine

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/opensave/opensave/internal/delta"
)

// A device whose game deleted one file and wrote another, and a peer that has
// both as they were: a.sav, and gone.sav, which goes.
func aDeletion(t *testing.T) *engineEnv {
	t.Helper()
	env := setupEngine(t)
	for _, dir := range []string{env.localDir, env.remoteDir} {
		write(t, dir, "a.sav", "one")
		write(t, dir, "deep/gone.sav", "gone")
	}
	if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	return env
}

func manifestIn(t *testing.T, dir string) delta.Manifest {
	t.Helper()
	m, err := delta.BuildManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// The device that deleted it: nothing is deleted on the peer, which is told to
// come for the save, and told what goes when it does.
func TestHandOver_ThePeerIsToldWithTheSave(t *testing.T) {
	env := aDeletion(t)
	env.transport.takesDeletions = true
	if err := os.RemoveAll(filepath.Join(env.localDir, "deep")); err != nil {
		t.Fatal(err)
	}
	write(t, env.localDir, "b.sav", "written since")

	had := manifestIn(t, env.remoteDir)
	if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if len(env.transport.deletedOnPeer) > 0 || env.transport.pullTriggers == 0 {
		t.Errorf("asked to delete %v one by one, and to come for the save %d times", env.transport.deletedOnPeer, env.transport.pullTriggers)
	}
	told := env.engine.ToDeleteBy("game1", env.peer.ID, manifestIn(t, env.localDir))[""]
	if told.From != had.ManifestHash() || !slices.Equal(told.Files, []string{"deep/gone.sav"}) || !slices.Equal(told.Dirs, []string{"deep"}) {
		t.Errorf("told %+v, want deep/gone.sav and deep, of %s", told, had.ManifestHash())
	}
	if other := env.engine.ToDeleteBy("game1", "node_other", manifestIn(t, env.localDir)); len(other) > 0 {
		t.Errorf("another device is told %v", other)
	}

	// It has come: said once.
	for _, f := range []string{"deep/gone.sav", "deep"} {
		if err := os.Remove(filepath.Join(env.remoteDir, f)); err != nil {
			t.Fatal(err)
		}
	}
	write(t, env.remoteDir, "b.sav", "written since")
	env.engine.RefreshLineage(t.Context(), "game1", env.peer)
	if again := env.engine.ToDeleteBy("game1", env.peer.ID, manifestIn(t, env.localDir)); len(again) > 0 {
		t.Errorf("told again: %v", again)
	}
}

// The peer: what it is told goes with what it takes, though its own record of
// what the two share no longer has it.
func TestHandOver_GoesAsTheSaveArrives(t *testing.T) {
	for _, c := range []struct {
		name string
		then func(t *testing.T, env *engineEnv)
		kept bool
	}{
		{"as it was", func(*testing.T, *engineEnv) {}, false},
		{"written anew since", func(t *testing.T, env *engineEnv) { write(t, env.localDir, "deep/gone.sav", "anew") }, true},
		{"taken already, and restored", func(t *testing.T, env *engineEnv) {
			// Another agreement than the peer knows of: its report was lost.
			if err := env.store.SetAgreedHash("game1", env.peer.ID, "later"); err != nil {
				t.Fatal(err)
			}
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			env := aDeletion(t)
			agreed := env.store.AgreementWith("game1", env.peer.ID, "")
			env.transport.toDelete = map[string]ToDelete{"": {From: manifestIn(t, env.localDir).ManifestHash(), Files: []string{"deep/gone.sav"}, Dirs: []string{"deep"}}}
			env.transport.agreed = map[string]Agreed{"": {Agreement: agreed}}
			if err := env.store.SetSyncState("game1", env.peer.ID, []string{"a.sav"}, nil); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(filepath.Join(env.remoteDir, "deep")); err != nil {
				t.Fatal(err)
			}
			c.then(t, env)
			env.transport.onFetchBlocks = func() {
				if !maps.Equal(filesIn(t, env.localDir), map[string]string{"a.sav": "one", "deep/": "", "deep/gone.sav": "gone"}) {
					t.Errorf("before all of it is here, the save is %v", filesIn(t, env.localDir))
				}
			}
			if !c.kept {
				write(t, env.remoteDir, "b.sav", "written since")
			}
			if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
				t.Fatal(err)
			}
			_, err := os.Stat(filepath.Join(env.localDir, "deep", "gone.sav"))
			if kept := err == nil; kept != c.kept {
				t.Errorf("kept: %v, want %v; the save is %v", kept, c.kept, filesIn(t, env.localDir))
			}
		})
	}
}
