package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// builtInterfaces is a build with both interfaces, each page saying which.
func builtInterfaces() map[string]fs.FS {
	return map[string]fs.FS{
		interfaceClassic: fstest.MapFS{
			"index.html":        {Data: []byte("<html>classic</html>")},
			"assets/classic.js": {Data: []byte("classic")},
		},
		interfaceNew: fstest.MapFS{
			"index.html":    {Data: []byte("<html>new</html>")},
			"assets/new.js": {Data: []byte("new")},
		},
	}
}

func TestEveryoneStartsOnTheNewInterface(t *testing.T) {
	file := filepath.Join(t.TempDir(), interfaceFileName)
	ui := newInterfaces(file, builtInterfaces())
	if got := ui.Current(); got != interfaceNew {
		t.Fatalf("with no choice made, the window shows %q, want the new interface", got)
	}
	if got := ui.Available(); strings.Join(got, ",") != "classic,new" {
		t.Fatalf("available = %v, want both", got)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("starting wrote a choice nobody made (%v)", err)
	}
}

func TestAChoiceOutlastsTheApp(t *testing.T) {
	file := filepath.Join(t.TempDir(), interfaceFileName)
	ui := newInterfaces(file, builtInterfaces())
	if err := ui.Use(interfaceClassic); err != nil {
		t.Fatal(err)
	}
	if got := newInterfaces(file, builtInterfaces()).Current(); got != interfaceClassic {
		t.Fatalf("after choosing the classic interface, the next launch shows %q", got)
	}
	if err := ui.Use(interfaceNew); err != nil {
		t.Fatal(err)
	}
	if got := newInterfaces(file, builtInterfaces()).Current(); got != interfaceNew {
		t.Fatalf("after going back, the next launch shows %q", got)
	}
}

func TestAnUnreadableChoiceIsTheNewInterface(t *testing.T) {
	for _, held := range []string{"", "modern", "CLASSIC", "classic interface", "\x00"} {
		file := filepath.Join(t.TempDir(), interfaceFileName)
		if err := os.WriteFile(file, []byte(held), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := newInterfaces(file, builtInterfaces()).Current(); got != interfaceNew {
			t.Errorf("file holding %q: shows %q, want the new interface", held, got)
		}
	}
	// Written by hand, with the line end an editor adds: still read.
	file := filepath.Join(t.TempDir(), interfaceFileName)
	if err := os.WriteFile(file, []byte(" classic\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := newInterfaces(file, builtInterfaces()).Current(); got != interfaceClassic {
		t.Errorf("file holding \"classic\" and a line end: shows %q", got)
	}
}

func TestSwitchingRefusesWhatIsNotThere(t *testing.T) {
	file := filepath.Join(t.TempDir(), interfaceFileName)
	ui := newInterfaces(file, builtInterfaces())
	for _, name := range []string{"", "modern", "../new", "New"} {
		if err := ui.Use(name); err == nil {
			t.Errorf("Use(%q) was accepted", name)
		}
	}
	if ui.Current() != interfaceNew {
		t.Fatalf("a refused switch changed the interface to %q", ui.Current())
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("a refused switch wrote the file (%v)", err)
	}

	// A build without the classic interface offers only the new one, and
	// shows it whatever was chosen before.
	files := builtInterfaces()
	files[interfaceClassic] = fstest.MapFS{".stub": {Data: []byte("stub")}}
	if err := os.WriteFile(file, []byte("classic"), 0o600); err != nil {
		t.Fatal(err)
	}
	only := newInterfaces(file, files)
	if only.Current() != interfaceNew || strings.Join(only.Available(), ",") != "new" {
		t.Fatalf("build without the classic interface: current %q, available %v", only.Current(), only.Available())
	}
	if err := only.Use(interfaceClassic); err == nil {
		t.Fatal("switched to an interface this build does not have")
	}
}

func TestAChoiceThatCannotBeKeptChangesNothing(t *testing.T) {
	// OpenSave's folder is gone (or read-only): the switch fails as a whole
	// rather than showing an interface the next launch would not.
	file := filepath.Join(t.TempDir(), "gone", interfaceFileName)
	ui := newInterfaces(file, builtInterfaces())
	if err := ui.Use(interfaceClassic); err == nil {
		t.Fatal("a choice that could not be written was reported kept")
	}
	if ui.Current() != interfaceNew {
		t.Fatalf("the window moved to %q though the choice was not kept", ui.Current())
	}

	// No folder found at all: the choice lasts until the app closes.
	mem := newInterfaces("", builtInterfaces())
	if err := mem.Use(interfaceClassic); err != nil || mem.Current() != interfaceClassic {
		t.Fatalf("without a folder: err %v, current %q", err, mem.Current())
	}
}

// A build of the app made by `wails build` has both. `npm run build` makes
// both; a build script that made only one would ship without the switch.
func TestABuiltAppHasBothInterfaces(t *testing.T) {
	if _, err := fs.Stat(subOrEmpty(newAssets, "frontend/dist"), "index.html"); err != nil {
		t.Skip("the interfaces are not built here (CI stubs them)")
	}
	if _, err := fs.Stat(subOrEmpty(classicAssets, "frontend/dist-classic"), "index.html"); err != nil {
		t.Fatal("frontend/dist is built but frontend/dist-classic is not: npm run build must build both")
	}
}
