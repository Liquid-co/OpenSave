package snapshot

import (
	"archive/zip"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/ignore"
	"github.com/opensave/opensave/internal/iopar"
	"github.com/opensave/opensave/internal/store"
)

// keepRules makes the manager's restores leave alone what text excludes, as
// the daemon does with a game's sync rules.
func keepRules(env *testEnv, text string) {
	rules := ignore.Parse(text)
	env.mgr.KeepFor = func(store.Game) Keep { return KeepMatching(rules) }
}

func readOr(dir, rel string) string {
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		return "<absent>"
	}
	return string(raw)
}

func snapshotCount(t *testing.T, env *testEnv) int {
	t.Helper()
	game, err := env.store.GetGame("game1")
	if err != nil {
		t.Fatal(err)
	}
	snaps, err := env.store.ListSnapshots("game1", game.ActiveBranch)
	if err != nil {
		t.Fatal(err)
	}
	return len(snaps)
}

// makeDirLink makes link a link to the folder target: a junction on Windows,
// which needs no special rights there, and a symbolic link elsewhere.
func makeDirLink(t *testing.T, link, target string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Skipf("cannot make a junction here: %v %s", err, out)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot make a symbolic link here: %v", err)
	}
}

// A restore puts the snapshot's save in place and leaves this device's
// excluded files exactly as they were — in the main folder and in an extra
// location, nested or not — and does not write the excluded files the
// snapshot has and this device does not.
func TestRestoreLeavesExcludedFilesAsTheyWere(t *testing.T) {
	env := setup(t)
	configDir := filepath.Join(t.TempDir(), "config")
	if err := env.store.AddGameRoot("game1", "config", configDir); err != nil {
		t.Fatal(err)
	}

	// The snapshot, as another device would have made it: its own copies of
	// the excluded files, and one this device does not have.
	writeSave(t, env.saveDir, "slot1.sav", "theirs")
	writeSave(t, env.saveDir, "settings.ini", "their graphics")
	writeSave(t, env.saveDir, "logs/theirs.log", "their log")
	writeSave(t, configDir, "keybinds.cfg", "their keys")
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}

	// This device, before taking it.
	for _, dir := range []string{env.saveDir, configDir} {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}
	writeSave(t, env.saveDir, "slot1.sav", "mine")
	writeSave(t, env.saveDir, "settings.ini", "my graphics")
	writeSave(t, env.saveDir, "logs/mine.log", "my log")
	writeSave(t, configDir, "keybinds.cfg", "my keys")

	keepRules(env, "settings.ini\nlogs/\nkeybinds.cfg")
	if _, err := env.mgr.Restore("game1", snap.ID); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ dir, rel, want string }{
		{env.saveDir, "slot1.sav", "theirs"},
		{env.saveDir, "settings.ini", "my graphics"},
		{env.saveDir, "logs/mine.log", "my log"},
		{env.saveDir, "logs/theirs.log", "<absent>"},
		{configDir, "keybinds.cfg", "my keys"},
	} {
		if got := readOr(c.dir, c.rel); got != c.want {
			t.Errorf("%s is %q, want %q", c.rel, got, c.want)
		}
	}
}

// A kept file is never opened, so nothing about it changes: not its contents,
// not its modification time, not its read-only flag. The copy-aside this
// replaced lost the last two.
func TestRestoreLeavesKeptFilesUntouched(t *testing.T) {
	env := setup(t)
	writeSave(t, env.saveDir, "slot1.sav", "old")
	writeSave(t, env.saveDir, "settings.ini", "snapshot's")
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	writeSave(t, env.saveDir, "slot1.sav", "new")
	writeSave(t, env.saveDir, "settings.ini", "mine")
	settings := filepath.Join(env.saveDir, "settings.ini")
	when := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(settings, when, when); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(settings, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(settings, 0o666) })

	keepRules(env, "settings.ini")
	if _, err := env.mgr.Restore("game1", snap.ID); err != nil {
		t.Fatal(err)
	}
	if got := readOr(env.saveDir, "slot1.sav"); got != "old" {
		t.Errorf("slot1.sav is %q, want the snapshot's", got)
	}
	info, err := os.Stat(settings)
	if err != nil {
		t.Fatal(err)
	}
	if got := readOr(env.saveDir, "settings.ini"); got != "mine" {
		t.Errorf("settings.ini is %q, want this device's", got)
	}
	if !info.ModTime().Equal(when) {
		t.Errorf("settings.ini modified at %v, want %v", info.ModTime(), when)
	}
	if info.Mode().Perm()&0o200 != 0 {
		t.Errorf("settings.ini lost its read-only flag (mode %v)", info.Mode())
	}
}

// "Only these files": `*` then `!*.sav`. The saves are put back, a save made
// since is removed, a folder left empty goes, and everything else stays.
func TestRestoreWithAnAllowlist(t *testing.T) {
	env := setup(t)
	writeSave(t, env.saveDir, "slot1.sav", "v1")
	writeSave(t, env.saveDir, "saves/slot2.sav", "v1")
	writeSave(t, env.saveDir, "config.ini", "old")
	writeSave(t, env.saveDir, "logs/run.txt", "old")
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	writeSave(t, env.saveDir, "slot1.sav", "v2")
	writeSave(t, env.saveDir, "saves/slot2.sav", "v2")
	writeSave(t, env.saveDir, "saves/slot3.sav", "since")
	writeSave(t, env.saveDir, "config.ini", "new")
	writeSave(t, env.saveDir, "logs/run.txt", "new")
	writeSave(t, env.saveDir, "later/old.sav", "since")

	keepRules(env, "*\n!*.sav")
	if _, err := env.mgr.Restore("game1", snap.ID); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ rel, want string }{
		{"slot1.sav", "v1"},
		{"saves/slot2.sav", "v1"},
		{"saves/slot3.sav", "<absent>"},
		{"config.ini", "new"},
		{"logs/run.txt", "new"},
		{"later/old.sav", "<absent>"},
	} {
		if got := readOr(env.saveDir, c.rel); got != c.want {
			t.Errorf("%s is %q, want %q", c.rel, got, c.want)
		}
	}
	if _, err := os.Stat(filepath.Join(env.saveDir, "later")); !os.IsNotExist(err) {
		t.Errorf("the folder emptied by the restore is still there (%v)", err)
	}
}

// A switch to another branch leaves the kept files, as a restore does — also
// to a branch started empty.
func TestSwitchBranchLeavesExcludedFiles(t *testing.T) {
	env := setup(t)
	writeSave(t, env.saveDir, "slot1.sav", "main")
	writeSave(t, env.saveDir, "settings.ini", "main's")
	if _, err := env.mgr.Create("game1", "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := env.mgr.CreateBranch("game1", "fresh", false); err != nil {
		t.Fatal(err)
	}
	writeSave(t, env.saveDir, "settings.ini", "mine")

	keepRules(env, "settings.ini")
	if err := env.mgr.SwitchBranch("game1", "fresh"); err != nil {
		t.Fatal(err)
	}
	if got := readOr(env.saveDir, "slot1.sav"); got != "<absent>" {
		t.Errorf("slot1.sav is %q on the empty branch, want it gone", got)
	}
	if got := readOr(env.saveDir, "settings.ini"); got != "mine" {
		t.Errorf("settings.ini is %q after the switch, want it left alone", got)
	}

	writeSave(t, env.saveDir, "settings.ini", "mine, later")
	if err := env.mgr.SwitchBranch("game1", "main"); err != nil {
		t.Fatal(err)
	}
	if got := readOr(env.saveDir, "slot1.sav"); got != "main" {
		t.Errorf("slot1.sav is %q back on main, want main's", got)
	}
	if got := readOr(env.saveDir, "settings.ini"); got != "mine, later" {
		t.Errorf("settings.ini is %q back on main, want it left alone", got)
	}
}

// A save that is one file is the save: it is restored whatever the rules say,
// with and without extra locations.
func TestRestoreSingleFileSaveIsNeverKept(t *testing.T) {
	for _, withExtra := range []bool{false, true} {
		env := setup(t)
		saveFile := filepath.Join(filepath.Dir(env.saveDir), "profile.sav")
		if err := os.WriteFile(saveFile, []byte("v1"), 0o666); err != nil {
			t.Fatal(err)
		}
		game, err := env.store.GetGame("game1")
		if err != nil {
			t.Fatal(err)
		}
		game.SavePath = saveFile
		if err := env.store.UpdateGame(game); err != nil {
			t.Fatal(err)
		}
		if withExtra {
			configDir := filepath.Join(t.TempDir(), "config")
			if err := env.store.AddGameRoot("game1", "config", configDir); err != nil {
				t.Fatal(err)
			}
			writeSave(t, configDir, "keys.cfg", "keys")
		}
		snap, err := env.mgr.Create("game1", "", false)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(saveFile, []byte("v2"), 0o666); err != nil {
			t.Fatal(err)
		}
		keepRules(env, "*")
		if _, err := env.mgr.Restore("game1", snap.ID); err != nil {
			t.Fatalf("extra location %v: %v", withExtra, err)
		}
		if got, _ := os.ReadFile(saveFile); string(got) != "v1" {
			t.Errorf("extra location %v: the save is %q, want the snapshot's", withExtra, got)
		}
		preview, err := env.mgr.PreviewRestore("game1", snap.ID)
		if err != nil {
			t.Fatal(err)
		}
		if preview.Kept != 0 && !withExtra {
			t.Errorf("the preview counts the single-file save as kept (%d)", preview.Kept)
		}
	}
}

// The registry location is never kept, whatever the rules: its file is how a
// restore writes the registry half back.
func TestRegistryLocationIsNeverKept(t *testing.T) {
	dir := t.TempDir()
	save := filepath.Join(dir, "save")
	registry := filepath.Join(dir, "registry")
	writeSave(t, save, "slot.sav", "now")
	writeSave(t, registry, "registry.json", "now")
	archive := filepath.Join(dir, "snap.zip")
	writeZipContents(t, archive, map[string]string{
		"slot.sav":                            "then",
		RootPrefix + "registry/registry.json": "then",
	})
	keep := KeepMatching(ignore.Parse("*"))
	if _, err := UnzipRoots(archive, save, map[string]string{"registry": registry}, keep); err != nil {
		t.Fatal(err)
	}
	if got := readOr(save, "slot.sav"); got != "now" {
		t.Errorf("slot.sav is %q, want it left alone under *", got)
	}
	if got := readOr(registry, "registry.json"); got != "then" {
		t.Errorf("registry.json is %q, want the snapshot's", got)
	}
}

// Clearing never follows a link: one not kept is removed as itself, one kept
// stays, and in neither case is anything it points at touched. An archive that
// would write beneath a kept link is refused before anything is cleared.
func TestRestoreNeverReachesThroughALink(t *testing.T) {
	dir := t.TempDir()
	save := filepath.Join(dir, "save")
	outside := filepath.Join(dir, "outside")
	writeSave(t, save, "slot.sav", "now")
	writeSave(t, outside, "precious.txt", "untouched")
	link := filepath.Join(save, "link")
	makeDirLink(t, link, outside)

	if err := clearSavePath(save, keepIn(KeepNothing, "")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Errorf("the link survived a clear that keeps nothing (%v)", err)
	}
	if got := readOr(outside, "precious.txt"); got != "untouched" {
		t.Fatalf("clearing reached through the link: precious.txt is %q", got)
	}

	makeDirLink(t, link, outside)
	writeSave(t, save, "slot.sav", "now")
	archive := filepath.Join(dir, "snap.zip")
	writeZipContents(t, archive, map[string]string{"slot.sav": "then", "link/new.txt": "written through"})
	keep := KeepMatching(ignore.Parse("*\n!*.sav\n!/link/new.txt"))
	_, err := UnzipRoots(archive, save, nil, keep)
	if !errors.Is(err, ErrKeptInTheWay) {
		t.Fatalf("UnzipRoots error = %v, want ErrKeptInTheWay", err)
	}
	if got := readOr(outside, "new.txt"); got != "<absent>" {
		t.Errorf("the archive was written through the kept link")
	}
	if got := readOr(save, "slot.sav"); got != "now" {
		t.Errorf("slot.sav is %q after a refused restore, want it unchanged", got)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the kept link is gone after a refused restore: %v", err)
	}
}

// A kept file where the snapshot needs a folder, and a folder holding kept
// files where the snapshot has a file, are refused before the safety copy and
// before anything is cleared — for a restore, and for a branch switch before
// its backup and its move.
func TestKeptClashesAreRefusedBeforeAnythingChanges(t *testing.T) {
	t.Run("kept file where a folder goes", func(t *testing.T) {
		env := setup(t)
		writeSave(t, env.saveDir, "slot1.sav", "then")
		writeSave(t, env.saveDir, "logs/run.txt", "then")
		snap, err := env.mgr.Create("game1", "", false)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(env.saveDir, "logs")); err != nil {
			t.Fatal(err)
		}
		writeSave(t, env.saveDir, "logs", "a file now")
		writeSave(t, env.saveDir, "slot1.sav", "now")
		before := snapshotCount(t, env)

		keepRules(env, "/logs")
		_, err = env.mgr.Restore("game1", snap.ID)
		if !errors.Is(err, ErrKeptInTheWay) {
			t.Fatalf("Restore error = %v, want ErrKeptInTheWay", err)
		}
		if got := readOr(env.saveDir, "slot1.sav"); got != "now" {
			t.Errorf("slot1.sav is %q after a refused restore", got)
		}
		if n := snapshotCount(t, env); n != before {
			t.Errorf("a refused restore took a safety copy (%d snapshots, had %d)", n, before)
		}
		if _, err := env.mgr.PreviewRestore("game1", snap.ID); !errors.Is(err, ErrKeptInTheWay) {
			t.Errorf("PreviewRestore error = %v, want the same refusal", err)
		}
	})
	t.Run("kept files in a folder where a file goes", func(t *testing.T) {
		env := setup(t)
		writeSave(t, env.saveDir, "data", "a file then")
		snap, err := env.mgr.Create("game1", "", false)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(env.saveDir, "data")); err != nil {
			t.Fatal(err)
		}
		writeSave(t, env.saveDir, "data/keep.ini", "mine")
		keepRules(env, "keep.ini")
		if _, err := env.mgr.Restore("game1", snap.ID); !errors.Is(err, ErrKeptInTheWay) {
			t.Fatalf("Restore error = %v, want ErrKeptInTheWay", err)
		}
		if got := readOr(env.saveDir, "data/keep.ini"); got != "mine" {
			t.Errorf("data/keep.ini is %q after a refused restore", got)
		}
	})
	t.Run("branch switch", func(t *testing.T) {
		env := setup(t)
		writeSave(t, env.saveDir, "logs/run.txt", "main")
		if _, err := env.mgr.Create("game1", "", false); err != nil {
			t.Fatal(err)
		}
		if _, err := env.mgr.CreateBranch("game1", "other", true); err != nil {
			t.Fatal(err)
		}
		if err := env.mgr.SwitchBranch("game1", "other"); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(env.saveDir, "logs")); err != nil {
			t.Fatal(err)
		}
		writeSave(t, env.saveDir, "logs", "a file now")
		writeSave(t, env.saveDir, "slot.sav", "on other")
		before := snapshotCount(t, env)

		keepRules(env, "/logs")
		if err := env.mgr.SwitchBranch("game1", "main"); !errors.Is(err, ErrKeptInTheWay) {
			t.Fatalf("SwitchBranch error = %v, want ErrKeptInTheWay", err)
		}
		game, _ := env.store.GetGame("game1")
		if game.ActiveBranch != "other" {
			t.Errorf("a refused switch moved the branch to %q", game.ActiveBranch)
		}
		if got := readOr(env.saveDir, "slot.sav"); got != "on other" {
			t.Errorf("slot.sav is %q after a refused switch", got)
		}
		if n := snapshotCount(t, env); n != before {
			t.Errorf("a refused switch took a backup (%d snapshots, had %d)", n, before)
		}
	})
}

// Without a rule there is no restore: a manager with no KeepFor, and an
// unzip given a nil Keep, refuse before touching anything.
func TestNoKeepRuleRefusesEveryRestore(t *testing.T) {
	env := setup(t)
	writeSave(t, env.saveDir, "slot1.sav", "then")
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.mgr.CreateBranch("game1", "other", false); err != nil {
		t.Fatal(err)
	}
	writeSave(t, env.saveDir, "slot1.sav", "now")
	env.mgr.KeepFor = nil
	if _, err := env.mgr.Restore("game1", snap.ID); err == nil {
		t.Error("Restore went ahead with no rules")
	}
	if err := env.mgr.SwitchBranch("game1", "other"); err == nil {
		t.Error("SwitchBranch went ahead with no rules")
	}
	if _, err := env.mgr.PreviewRestore("game1", snap.ID); err == nil {
		t.Error("PreviewRestore went ahead with no rules")
	}
	if _, err := UnzipRoots(snap.ZipPath, env.saveDir, nil, nil); err == nil {
		t.Error("UnzipRoots went ahead with a nil Keep")
	}
	if err := UnzipTo(snap.ZipPath, env.saveDir, nil); err == nil {
		t.Error("UnzipTo went ahead with a nil Keep")
	}
	if got := readOr(env.saveDir, "slot1.sav"); got != "now" {
		t.Errorf("slot1.sav is %q, want it untouched", got)
	}
}

// The preview counts what a restore leaves alone rather than listing it: the
// kept files here, and the kept files the snapshot has that are missing here
// and will not come back.
func TestPreviewCountsKeptFiles(t *testing.T) {
	env := setup(t)
	writeSave(t, env.saveDir, "slot1.sav", "then")
	writeSave(t, env.saveDir, "settings.ini", "then")
	writeSave(t, env.saveDir, "gone.ini", "then")
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	writeSave(t, env.saveDir, "settings.ini", "now")
	writeSave(t, env.saveDir, "new.ini", "now")
	if err := os.Remove(filepath.Join(env.saveDir, "gone.ini")); err != nil {
		t.Fatal(err)
	}

	keepRules(env, "*.ini")
	preview, err := env.mgr.PreviewRestore("game1", snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Changes) != 0 {
		t.Errorf("kept files listed as changes: %+v", preview.Changes)
	}
	if preview.Kept != 2 || preview.NotWritten != 1 {
		t.Errorf("Kept %d, NotWritten %d; want 2 and 1", preview.Kept, preview.NotWritten)
	}
	if len(preview.NotWrittenFiles) != 1 || preview.NotWrittenFiles[0] != (LeftOut{Path: "gone.ini"}) {
		t.Errorf("NotWrittenFiles = %+v, want gone.ini", preview.NotWrittenFiles)
	}
	if preview.Identical() {
		t.Error("Identical() with a kept file the restore will not bring back")
	}

	// The report a restore is told with says the same, without reading files.
	report, err := env.mgr.KeptByRestore("game1", snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Kept != 2 || len(report.NotWritten) != 1 || report.NotWritten[0].Path != "gone.ini" {
		t.Errorf("KeptByRestore = %+v, want 2 kept and gone.ini not written", report)
	}
}

func TestLeftOutArchivePath(t *testing.T) {
	if got := (LeftOut{Path: "profile/user.cfg"}).ArchivePath(); got != "profile/user.cfg" {
		t.Errorf("main save: %q", got)
	}
	if got := (LeftOut{Location: "cfg", Path: "gpu.ini"}).ArchivePath(); got != RootPrefix+"cfg/gpu.ini" {
		t.Errorf("extra location: %q", got)
	}
}

// A restore the disk refuses part-way puts the save back from the safety copy,
// and the kept file is the same as it was throughout.
func TestFailedRestoreLeavesKeptFilesAndPutsTheSaveBack(t *testing.T) {
	env := setup(t)
	writeSave(t, env.saveDir, "a.sav", "then")
	writeSave(t, env.saveDir, "b.sav", "then")
	writeSave(t, env.saveDir, "settings.ini", "snapshot's")
	snap, err := env.mgr.Create("game1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	writeSave(t, env.saveDir, "a.sav", "now")
	writeSave(t, env.saveDir, "b.sav", "now")
	writeSave(t, env.saveDir, "settings.ini", "mine")
	settings := filepath.Join(env.saveDir, "settings.ini")
	when := time.Date(2021, 5, 6, 7, 8, 9, 0, time.UTC)
	if err := os.Chtimes(settings, when, when); err != nil {
		t.Fatal(err)
	}

	// One at a time, so "the second file" is the second file; failed once,
	// so putting the save back is not failed too.
	oldKind := driveKindOf
	driveKindOf = func(string) iopar.Kind { return iopar.HDD }
	var writes atomic.Int32
	extractFault = func(string) error {
		if writes.Add(1) == 2 {
			return errors.New("the disk refused")
		}
		return nil
	}
	t.Cleanup(func() { driveKindOf = oldKind; extractFault = nil })

	keepRules(env, "settings.ini")
	if _, err := env.mgr.Restore("game1", snap.ID); err == nil {
		t.Fatal("Restore succeeded through a refused write")
	}
	for _, c := range []struct{ rel, want string }{
		{"a.sav", "now"},
		{"b.sav", "now"},
		{"settings.ini", "mine"},
	} {
		if got := readOr(env.saveDir, c.rel); got != c.want {
			t.Errorf("%s is %q, want %q (put back)", c.rel, got, c.want)
		}
	}
	if info, err := os.Stat(settings); err != nil || !info.ModTime().Equal(when) {
		t.Errorf("settings.ini was touched: %v %v", info.ModTime(), err)
	}
}

// writeZipContents writes an archive holding each named file with its
// contents.
func writeZipContents(t *testing.T, path string, files map[string]string) {
	t.Helper()
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(out)
	for name, content := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}
