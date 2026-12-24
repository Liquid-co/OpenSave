package snapshot

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// keepOpen opens a file the way a game does that keeps its save open: nobody
// can delete it until it is closed.
func keepOpen(t *testing.T, path string) (closeIt func()) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return func() { f.Close() }
}

func filesIn(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || isSyncTemp(p) {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func shortOpenWait(t *testing.T) {
	was := openWait
	openWait = 100 * time.Millisecond
	t.Cleanup(func() { openWait = was })
}

// openCase is a save with one file open, an older snapshot of it, and a branch
// with another save.
func openCase(t *testing.T) (env *testEnv, older string, save map[string]string) {
	env = setup(t)
	writeSave(t, env.saveDir, "a.sav", "older a")
	writeSave(t, env.saveDir, "slot1.sav", "older one")
	snap, err := env.mgr.Create("game1", "older", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.mgr.CreateBranch("game1", "fresh", false); err != nil {
		t.Fatal(err)
	}
	writeSave(t, env.saveDir, "a.sav", "newer a")
	writeSave(t, env.saveDir, "slot1.sav", "newer one")
	writeSave(t, env.saveDir, "z/last.sav", "z")
	return env, snap.ID, filesIn(t, env.saveDir)
}

func TestRestoreAndSwitch_AFileOpenElsewhereChangesNothing(t *testing.T) {
	shortOpenWait(t)
	for name, do := range map[string]func(env *testEnv, older string) error{
		"restore": func(env *testEnv, older string) error { _, err := env.mgr.Restore("game1", older); return err },
		"switch":  func(env *testEnv, _ string) error { return env.mgr.SwitchBranch("game1", "fresh") },
	} {
		t.Run(name, func(t *testing.T) {
			env, older, save := openCase(t)
			closeIt := keepOpen(t, filepath.Join(env.saveDir, "slot1.sav"))
			if err := do(env, older); !errors.Is(err, ErrOpenElsewhere) {
				t.Errorf("err = %v, want one that says the file is open", err)
			}
			if got := filesIn(t, env.saveDir); !maps.Equal(got, save) {
				t.Errorf("the save is %v now, want it as it was: %v", got, save)
			}
			if g, _ := env.store.GetGame("game1"); g.ActiveBranch != "main" {
				t.Errorf("on branch %q", g.ActiveBranch)
			}
			closeIt()
			if err := do(env, older); err != nil {
				t.Errorf("once it was closed: %v", err)
			}
		})
	}
}

// What a sync is fetching into is no part of the save, and does not stop it
// from being replaced.
func TestRestoreAndSwitch_WhileASyncFetches(t *testing.T) {
	shortOpenWait(t)
	for name, do := range map[string]func(env *testEnv, older string) error{
		"restore": func(env *testEnv, older string) error { _, err := env.mgr.Restore("game1", older); return err },
		"switch":  func(env *testEnv, _ string) error { return env.mgr.SwitchBranch("game1", "fresh") },
	} {
		t.Run(name, func(t *testing.T) {
			env, older, _ := openCase(t)
			writeSave(t, env.saveDir, "slot1.sav.opensave.tmp", "half of it")
			keepOpen(t, filepath.Join(env.saveDir, "slot1.sav.opensave.tmp"))
			if err := do(env, older); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{}
			if name == "restore" {
				want = map[string]string{"a.sav": "older a", "slot1.sav": "older one"}
			}
			if got := filesIn(t, env.saveDir); !maps.Equal(got, want) {
				t.Errorf("the save is %v, want %v", got, want)
			}
		})
	}
}

// One that is opened after the look at it stops the emptying part-way. What
// was removed by then goes back.
func TestPutBack_WhenAFileCannotBeRemoved(t *testing.T) {
	shortOpenWait(t)
	env, _, save := openCase(t)
	safety, err := env.mgr.CreateBeforeReplacing("game1", "before")
	if err != nil {
		t.Fatal(err)
	}
	keepOpen(t, filepath.Join(env.saveDir, "slot1.sav"))
	keep := func(string, string) bool { return false }
	if err := clearSavePathGuarded(env.saveDir, keepIn(keep, "")); err == nil {
		t.Fatal("emptied a folder with a file open in it")
	}
	if maps.Equal(filesIn(t, env.saveDir), save) {
		t.Fatal("nothing was removed: not the case this is about")
	}
	said := env.mgr.putBack(safety, env.saveDir, nil, keep)
	if got := filesIn(t, env.saveDir); !maps.Equal(got, save) {
		t.Errorf("put back as %v, want %v (%s)", got, save, said)
	}
}
