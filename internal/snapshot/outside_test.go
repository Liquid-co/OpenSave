package snapshot

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// linkFolder makes link lead to target: a junction on Windows, where symbolic
// links need a privilege, and a symbolic link elsewhere.
func linkFolder(t *testing.T, link, target string) {
	t.Helper()
	var err error
	if runtime.GOOS == "windows" {
		err = exec.Command("cmd", "/c", "mklink", "/J", link, target).Run()
	} else {
		err = os.Symlink(target, link)
	}
	if err != nil {
		t.Skipf("cannot make a link here: %v", err)
	}
}

// An archive is never written into a folder it is made of: it would take
// itself in as it grew, until the disk was full.
func TestArchiveIsNotWrittenIntoItsOwnFolders(t *testing.T) {
	dir := t.TempDir()
	save, config, elsewhere := filepath.Join(dir, "save"), filepath.Join(dir, "config"), filepath.Join(dir, "elsewhere")
	for _, folder := range []string{filepath.Join(save, "deep"), config, elsewhere} {
		mustMkdir(t, folder)
		if err := os.WriteFile(filepath.Join(folder, "a.sav"), []byte("x"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(dir, "link")
	linkFolder(t, link, filepath.Join(save, "deep"))

	extra := map[string]string{"config": config}
	for label, c := range map[string]struct {
		in    string
		extra map[string]string
	}{
		"the save folder":           {save, nil},
		"below it":                  {filepath.Join(save, "deep"), nil},
		"by a link to it":           {link, nil},
		"the save, of two folders":  {save, extra},
		"another folder of it":      {config, extra},
		"by a link, of two folders": {link, extra},
	} {
		out := filepath.Join(c.in, "out.zip")
		if _, err := ZipRoots(save, c.extra, out); err == nil {
			t.Errorf("%s: an archive was written into what it is made of", label)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: the archive refused was left there", label)
		}
	}

	for label, extra := range map[string]map[string]string{"one folder": nil, "two": extra} {
		if _, err := ZipRoots(save, extra, filepath.Join(elsewhere, "out.zip")); err != nil {
			t.Errorf("%s, into a folder beside them: %v", label, err)
		}
	}
	// A save that is a single file is read alone, wherever the archive goes.
	if _, err := ZipRoots(filepath.Join(save, "deep", "a.sav"), nil, filepath.Join(save, "deep", "out.zip")); err != nil {
		t.Errorf("one file: %v", err)
	}
}

// The snapshot is refused with what to do about it, and nothing is made in the
// save, whichever of its folders the snapshots would be kept in.
func TestCreate_NotIntoTheSave(t *testing.T) {
	env := setup(t)
	config := filepath.Join(t.TempDir(), "config")
	writeSave(t, env.saveDir, "slot.sav", "x")
	writeSave(t, config, "settings.ini", "x")
	if err := env.store.AddGameRoot("game1", "config", config); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{env.saveDir, config} {
		settings, err := env.store.GetSettings()
		if err != nil {
			t.Fatal(err)
		}
		settings.BackupsDir = filepath.Join(folder, "snapshots")
		if err := env.store.UpdateSettings(settings); err != nil {
			t.Fatal(err)
		}
		_, err = env.mgr.Create("game1", "", false)
		if err == nil || !strings.HasPrefix(err.Error(), "snapshots would be kept inside the save itself") {
			t.Errorf("a snapshot kept in the save it is of: %v", err)
		}
		if left, _ := os.ReadDir(folder); len(left) != 1 {
			t.Errorf("%s holds %v", folder, left)
		}
	}
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
}
