package cliapp

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/opensave/opensave/internal/daemon"
	"github.com/opensave/opensave/internal/store"
)

func exportDaemon(t *testing.T) *daemon.Daemon {
	t.Helper()
	d, err := daemon.New(daemon.Options{HomeOverride: t.TempDir(), DisableDiscovery: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Stop)
	return d
}

func exportGame(t *testing.T, d *daemon.Daemon, name, savePath string) {
	t.Helper()
	if err := d.Store.CreateGame(store.Game{ID: "g", Name: name, SavePath: savePath}); err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
}

func wantFile(t *testing.T, path, content string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("%v", err)
	} else if string(raw) != content {
		t.Errorf("%s holds %q, want %q", path, raw, content)
	}
}

// linkFolder makes link a link to the folder target: a junction on Windows,
// which needs no special rights there.
func linkFolder(t *testing.T, link, target string) {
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

// The game's folder inside the destination can be the save folder: a save in
// Documents/Moonlit Harbor, exported to Documents. Each file was opened for
// writing on top of itself, and the save was left with nothing but empty files.
func TestExportOntoTheSaveItselfIsRefused(t *testing.T) {
	docs := t.TempDir()
	save := filepath.Join(docs, "Moonlit Harbor")
	put(t, filepath.Join(save, "slot1.sav"), "level one")
	d := exportDaemon(t)
	exportGame(t, d, "Moonlit Harbor", save)

	if code := cmdExport(d, []string{"g", docs}); code == 0 {
		t.Error("exporting a save onto itself reported success")
	}
	wantFile(t, filepath.Join(save, "slot1.sav"), "level one")
}

// The same for a save that is one file, in a folder with the game's name.
func TestExportOfAFileOntoItselfIsRefused(t *testing.T) {
	docs := t.TempDir()
	save := filepath.Join(docs, "Moonlit Harbor", "harbor.srm")
	put(t, save, "level one")
	d := exportDaemon(t)
	exportGame(t, d, "Moonlit Harbor", save)

	if code := cmdExport(d, []string{"g", docs}); code == 0 {
		t.Error("exporting a save onto itself reported success")
	}
	wantFile(t, save, "level one")
}

// A save folder can be a link to where its files really are; EmuDeck makes
// them. Its files are what is exported.
func TestExportOfALinkedSaveFolder(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, "real", "memcards", "one.ps2"), "level one")
	linkFolder(t, filepath.Join(dir, "saves"), filepath.Join(dir, "real"))
	d := exportDaemon(t)
	exportGame(t, d, "Moonlit Harbor", filepath.Join(dir, "saves"))

	if code := cmdExport(d, []string{"g", filepath.Join(dir, "out")}); code != 0 {
		t.Errorf("exit %d", code)
	}
	wantFile(t, filepath.Join(dir, "out", "Moonlit Harbor", "memcards", "one.ps2"), "level one")
}

// A link inside the save to another folder is passed by, and does not keep the
// rest from being exported.
func TestExportPassesByALinkedFolderInsideTheSave(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, "save", "slot1.sav"), "level one")
	put(t, filepath.Join(dir, "elsewhere", "other.txt"), "not a save")
	linkFolder(t, filepath.Join(dir, "save", "link"), filepath.Join(dir, "elsewhere"))
	d := exportDaemon(t)
	exportGame(t, d, "Moonlit Harbor", filepath.Join(dir, "save"))

	if code := cmdExport(d, []string{"g", filepath.Join(dir, "out")}); code != 0 {
		t.Errorf("exit %d", code)
	}
	wantFile(t, filepath.Join(dir, "out", "Moonlit Harbor", "slot1.sav"), "level one")
	if _, err := os.Stat(filepath.Join(dir, "out", "Moonlit Harbor", "link")); err == nil {
		t.Error("the link came along")
	}
}

// One to a file gives that file, as it does in a snapshot.
func TestExportFollowsALinkedFile(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, "elsewhere", "slot1.sav"), "level one")
	if err := os.MkdirAll(filepath.Join(dir, "save"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "elsewhere", "slot1.sav"), filepath.Join(dir, "save", "slot1.sav")); err != nil {
		t.Skipf("cannot make a symbolic link here: %v", err)
	}
	d := exportDaemon(t)
	exportGame(t, d, "Moonlit Harbor", filepath.Join(dir, "save"))

	if code := cmdExport(d, []string{"g", filepath.Join(dir, "out")}); code != 0 {
		t.Errorf("exit %d", code)
	}
	wantFile(t, filepath.Join(dir, "out", "Moonlit Harbor", "slot1.sav"), "level one")
}

// Nor may the copy go anywhere inside the save, in any of its folders, or by
// way of a link. There it would be part of the save on every device, and the
// copying came to it and went on, copy within copy.
func TestExportIntoTheSaveIsRefused(t *testing.T) {
	dir := t.TempDir()
	save, config := filepath.Join(dir, "save"), filepath.Join(dir, "config")
	put(t, filepath.Join(save, "slot1.sav"), "level one")
	put(t, filepath.Join(config, "deep", "game.ini"), "easy")
	linkFolder(t, filepath.Join(dir, "way-in"), save)
	d := exportDaemon(t)
	exportGame(t, d, "Moonlit Harbor", save)
	if err := d.Store.AddGameRoot("g", "config", config); err != nil {
		t.Fatal(err)
	}

	for _, dest := range []string{save, filepath.Join(save, "new"), filepath.Join(config, "deep"), filepath.Join(dir, "way-in", "new")} {
		if code := cmdExport(d, []string{"g", dest}); code == 0 {
			t.Errorf("exporting to %s reported success", dest)
		}
	}
	for folder, want := range map[string]int{save: 1, config: 1, filepath.Join(config, "deep"): 1} {
		if in, err := os.ReadDir(folder); err != nil || len(in) != want {
			t.Errorf("%s holds %v (%v), want what it did", folder, in, err)
		}
	}
	// Beside them is fine, even with a name that starts like theirs.
	if code := cmdExport(d, []string{"g", filepath.Join(dir, "save copy")}); code != 0 {
		t.Errorf("exit %d", code)
	}
	wantFile(t, filepath.Join(dir, "save copy", "Moonlit Harbor", "slot1.sav"), "level one")
	wantFile(t, filepath.Join(dir, "save copy", "Moonlit Harbor - config", "deep", "game.ini"), "easy")
}

// A save that is one file keeps the name the game knows it by.
func TestExportOfAFileKeepsItsName(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, "roms", "harbor.srm"), "level one")
	d := exportDaemon(t)
	exportGame(t, d, "Moonlit Harbor", filepath.Join(dir, "roms", "harbor.srm"))

	if code := cmdExport(d, []string{"g", filepath.Join(dir, "out")}); code != 0 {
		t.Errorf("exit %d", code)
	}
	wantFile(t, filepath.Join(dir, "out", "Moonlit Harbor", "harbor.srm"), "level one")
}
