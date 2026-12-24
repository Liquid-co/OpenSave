package snapshot

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/opensave/opensave/internal/iopar"
	"github.com/opensave/opensave/internal/store"
)

// treeOf is every file under dir with its contents, and every folder.
func treeOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel = filepath.ToSlash(rel); d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		b, err := os.ReadFile(p)
		out[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func putTree(t *testing.T, dir string, tree map[string]string) {
	t.Helper()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	for rel, content := range tree {
		if strings.HasSuffix(rel, "/") {
			if err := os.MkdirAll(filepath.Join(dir, rel), 0o777); err != nil {
				t.Fatal(err)
			}
			continue
		}
		writeSave(t, dir, rel, content)
	}
}

// closedAt does something that writes files into the save, and leaves
// everything as it was just before the nth of them was written: as if OpenSave
// had been closed at that moment. It reports false when there was no nth.
// part, if given, is what that file had got of its contents by then.
func closedAt(t *testing.T, env *testEnv, nth int, part func(rel string) string, do func() error) bool {
	t.Helper()
	oldKind := driveKindOf
	driveKindOf = func(string) iopar.Kind { return iopar.HDD } // one at a time
	defer func() { driveKindOf = oldKind; extractFault = nil }()

	var tree map[string]string
	var records []store.UnfinishedChange
	var branch string
	var n atomic.Int32
	extractFault = func(dest string) error {
		if int(n.Add(1)) == nth {
			tree = treeOf(t, env.saveDir)
			if part != nil {
				rel, _ := filepath.Rel(env.saveDir, dest)
				tree[filepath.ToSlash(rel)] = part(filepath.ToSlash(rel))
			}
			records, _ = env.store.UnfinishedChanges()
			game, _ := env.store.GetGame("game1")
			branch = game.ActiveBranch
		}
		return nil
	}
	if err := do(); err != nil {
		t.Fatal(err)
	}
	if left, _ := env.store.UnfinishedChanges(); len(left) > 0 {
		t.Fatalf("finished, and still recorded as unfinished: %+v", left)
	}
	if tree == nil {
		return false
	}
	extractFault = nil
	putTree(t, env.saveDir, tree)
	for _, r := range records {
		if err := env.store.BeginChange(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.store.SwitchActiveBranch("game1", branch); err != nil {
		t.Fatal(err)
	}
	return true
}

func same(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Fatalf("%s: the save is\n%v\nwant\n%v", what, got, want)
	}
}

var (
	savedOnce = map[string]string{"a.sav": "first a", "both.sav": "the same", "old/only.sav": "first only", "old/": "", "was empty/": ""}
	savedNow  = map[string]string{"a.sav": "now a, longer", "both.sav": "the same", "new/x.sav": "now x", "new/": "", "empty/": "", "settings.ini": "mine"}
)

// A restore empties the save folder and fills it again. Closed in between, it
// left the save with part of its files, and the ones missing were deleted on
// the other devices.
func TestUnfinished_ARestoreCutShortIsUndone(t *testing.T) {
	parts := map[string]func(rel string) string{
		"nothing":          nil,
		"its name":         func(string) string { return "" },
		"the beginning":    func(rel string) string { return savedOnce[rel][:2] },
		"zeros at the end": func(rel string) string { return savedOnce[rel][:2] + "\x00\x00\x00" },
		"all":              func(rel string) string { return savedOnce[rel] },
	}
	for written, part := range parts {
		cut := 0
		for nth := 1; ; nth++ {
			env := setup(t)
			keepRules(env, "settings.ini")
			putTree(t, env.saveDir, savedOnce)
			snap, err := env.mgr.Create("game1", "", false)
			if err != nil {
				t.Fatal(err)
			}
			putTree(t, env.saveDir, savedNow)
			if !closedAt(t, env, nth, part, func() error { _, err := env.mgr.Restore("game1", snap.ID); return err }) {
				break
			}
			if written == "all" && readOr(env.saveDir, "old/only.sav") == savedOnce["old/only.sav"] {
				continue // the last file: all of the snapshot is there
			}
			cut++
			undone := env.mgr.UndoUnfinished()
			same(t, fmt.Sprintf("closed at file %d, %s of it written", nth, written), treeOf(t, env.saveDir), savedNow)
			if len(undone) != 1 || undone[0].Files == 0 || undone[0].Game.ID != "game1" {
				t.Errorf("undone = %+v, want the game said once, with its files", undone)
			}
			if again := env.mgr.UndoUnfinished(); len(again) > 0 {
				t.Errorf("undone twice: %+v", again)
			}
		}
		if cut < 2 {
			t.Fatalf("setup: closed at %d moments only", cut)
		}
	}
}

// Everything was in place already, and only the record of it was left.
func TestUnfinished_ARestoreThatWasDoneStays(t *testing.T) {
	env := setup(t)
	putTree(t, env.saveDir, savedOnce)
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	putTree(t, env.saveDir, savedNow)
	var records []store.UnfinishedChange
	var once sync.Once // several files are written side by side
	extractFault = func(string) error { once.Do(func() { records, _ = env.store.UnfinishedChanges() }); return nil }
	defer func() { extractFault = nil }()
	if _, err := env.mgr.Restore("game1", snap.ID); err != nil {
		t.Fatal(err)
	}
	extractFault = nil
	if len(records) != 1 {
		t.Fatalf("records during the restore = %+v, want one", records)
	}
	if err := env.store.BeginChange(records[0]); err != nil {
		t.Fatal(err)
	}
	if undone := env.mgr.UndoUnfinished(); len(undone) > 0 {
		t.Errorf("undone = %+v, want nothing", undone)
	}
	same(t, "restored whole", treeOf(t, env.saveDir), savedOnce)
}

// Somebody played on what was left, before OpenSave started again: what they
// have stays, and only what is missing comes.
func TestUnfinished_ASaveUsedSinceIsKept(t *testing.T) {
	env := setup(t)
	putTree(t, env.saveDir, map[string]string{"a.sav": "first a", "b.sav": "first b", "c.sav": "first c"})
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	putTree(t, env.saveDir, map[string]string{"a.sav": "now a", "b.sav": "now b", "c.sav": "now c", "d.sav": "now d"})
	if !closedAt(t, env, 2, nil, func() error { _, err := env.mgr.Restore("game1", snap.ID); return err }) {
		t.Fatal("setup: not that many files")
	}
	arrived := treeOf(t, env.saveDir)
	writeSave(t, env.saveDir, "b.sav", "played")
	env.mgr.UndoUnfinished()
	want := map[string]string{"a.sav": "first a", "b.sav": "played", "c.sav": "first c"}
	if len(arrived) != 1 {
		t.Fatalf("setup: %v had arrived, want one file", arrived)
	}
	same(t, "used since", treeOf(t, env.saveDir), want)
}

// A switch of branch cut short: the save comes back, and the game is on the
// branch it was on.
func TestUnfinished_ASwitchCutShortIsUndone(t *testing.T) {
	for nth := 1; nth <= 3; nth++ {
		env := setup(t)
		putTree(t, env.saveDir, savedOnce)
		if _, err := env.mgr.CreateBranch("game1", "side", true); err != nil {
			t.Fatal(err)
		}
		putTree(t, env.saveDir, savedNow)
		if !closedAt(t, env, nth, nil, func() error { return env.mgr.SwitchBranch("game1", "side") }) {
			t.Fatal("setup: not that many files")
		}
		if game, _ := env.store.GetGame("game1"); game.ActiveBranch != "side" {
			t.Fatalf("setup: on %q when closed", game.ActiveBranch)
		}
		env.mgr.UndoUnfinished()
		same(t, "switch closed half-way", treeOf(t, env.saveDir), savedNow)
		if game, _ := env.store.GetGame("game1"); game.ActiveBranch != "main" {
			t.Errorf("on branch %q, want %q", game.ActiveBranch, "main")
		}
	}
}

// A save that is one file is gone for a moment.
func TestUnfinished_ASaveOfOneFile(t *testing.T) {
	env := setup(t)
	file := filepath.Join(env.saveDir, "game.sav")
	writeSave(t, env.saveDir, "game.sav", "first")
	game, err := env.store.GetGame("game1")
	if err != nil {
		t.Fatal(err)
	}
	game.SavePath = file
	if err := env.store.UpdateGame(game); err != nil {
		t.Fatal(err)
	}
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	writeSave(t, env.saveDir, "game.sav", "now")
	for _, part := range []func(string) string{nil, func(string) string { return "fir" }} {
		if !closedAt(t, env, 1, part, func() error { _, err := env.mgr.Restore("game1", snap.ID); return err }) {
			t.Fatal("setup: nothing was written")
		}
		env.mgr.UndoUnfinished()
		same(t, "one file", treeOf(t, env.saveDir), map[string]string{"game.sav": "now"})
	}
}

// Nothing was there before: what had arrived goes again. Part of a save would
// be passed on as the save.
func TestUnfinished_NothingWasThereBefore(t *testing.T) {
	env := setup(t)
	putTree(t, env.saveDir, savedOnce)
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	putTree(t, env.saveDir, nil)
	if !closedAt(t, env, 3, nil, func() error { _, err := env.mgr.Restore("game1", snap.ID); return err }) {
		t.Fatal("setup: not that many files")
	}
	env.mgr.UndoUnfinished()
	same(t, "into an empty folder", treeOf(t, env.saveDir), map[string]string{})
}

// A restore that fails says so and puts the save back itself. No record stays.
func TestUnfinished_AFailedRestoreLeavesNoRecord(t *testing.T) {
	env := setup(t)
	putTree(t, env.saveDir, savedOnce)
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	var n atomic.Int32
	extractFault = func(string) error {
		if n.Add(1) == 1 {
			return errors.New("the disk refused")
		}
		return nil
	}
	defer func() { extractFault = nil }()
	if _, err := env.mgr.Restore("game1", snap.ID); err == nil {
		t.Fatal("setup: the restore was meant to fail")
	}
	if left, err := env.store.UnfinishedChanges(); err != nil || len(left) > 0 {
		t.Errorf("records left: %+v, %v", left, err)
	}
}
