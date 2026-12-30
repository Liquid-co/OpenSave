package syncengine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opensave/opensave/internal/delta"
)

func files(names ...string) map[string]delta.FileEntry {
	out := map[string]delta.FileEntry{}
	for _, n := range names {
		out[n] = delta.FileEntry{}
	}
	return out
}

// GitHub #185: a single-file save has room for one file. What may sync between
// it and a folder, and what must not.
func TestShapeClash(t *testing.T) {
	cases := []struct {
		name                  string
		localShape, localName string
		local                 map[string]delta.FileEntry
		remoteShape           string
		remote                map[string]delta.FileEntry
		clash                 bool
	}{
		// The two shapes that always synced, as they always did.
		{"folder and folder", ShapeFolder, "", files("a.sav", "b.sav"), ShapeFolder, files("c.sav", "d.sav"), false},
		{"file and file", ShapeFile, "a.srm", files("a.srm"), ShapeFile, files("a.srm"), false},
		// Named differently: always a conflict for someone to answer, never a
		// write (e2e TestObscure_SingleFileSavesWithDifferentNames).
		{"file and file named differently", ShapeFile, "a.srm", files("a.srm"), ShapeFile, files("b.srm"), false},
		{"nothing here yet", "", "x", nil, ShapeFolder, files("c.sav", "d.sav"), false},

		// A single file offered here and placed at an empty folder, or one
		// holding only that file: how it has always been placed.
		{"file, empty folder there", ShapeFile, "ZELDA.fla", files("ZELDA.fla"), ShapeFolder, files(), false},
		{"file, folder of only it there", ShapeFile, "ZELDA.fla", files("ZELDA.fla"), ShapeFolder, files("ZELDA.fla"), false},
		{"folder of only it, file there", ShapeFolder, "save", files("ZELDA.fla"), ShapeFile, files("ZELDA.fla"), false},
		{"empty folder, file there", ShapeFolder, "save", files(), ShapeFile, files("ZELDA.fla"), false},
		{"same name in another case", ShapeFile, "ZELDA.fla", files("ZELDA.fla"), ShapeFolder, files("zelda.fla"), false},

		// What would be written over the one file, or lost from the folder.
		{"file, folder of other files there", ShapeFile, "ZELDA.fla", files("ZELDA.fla"), ShapeFolder, files("recomp.bin", "config.json"), true},
		{"file, folder of it and others there", ShapeFile, "ZELDA.fla", files("ZELDA.fla"), ShapeFolder, files("ZELDA.fla", "config.json"), true},
		{"file, folder of one other file there", ShapeFile, "ZELDA.fla", files("ZELDA.fla"), ShapeFolder, files("recomp.bin"), true},
		{"folder of other files, file there", ShapeFolder, "save", files("recomp.bin", "config.json"), ShapeFile, files("ZELDA.fla"), true},
		{"folder of it and others, file there", ShapeFolder, "save", files("ZELDA.fla", "config.json"), ShapeFile, files("ZELDA.fla"), true},

		// On a case-sensitive disk two names differing in case are two files,
		// and both would be written over the one.
		{"file, folder of it in two cases there", ShapeFile, "ZELDA.fla", files("ZELDA.fla"), ShapeFolder, files("ZELDA.fla", "zelda.fla"), true},
		{"folder of it in two cases, file there", ShapeFolder, "save", files("ZELDA.fla", "zelda.fla"), ShapeFile, files("ZELDA.fla"), true},
		{"folder of only it in another case, file there", ShapeFolder, "save", files("zelda.fla"), ShapeFile, files("ZELDA.fla"), false},

		// A device too old to say its shape: two files or more can only be a
		// folder; one file under another name may be a single-file save, left
		// as it was.
		{"file, old peer listing two", ShapeFile, "ZELDA.fla", files("ZELDA.fla"), "", files("recomp.bin", "config.json"), true},
		{"file, old peer listing one other", ShapeFile, "ZELDA.fla", files("ZELDA.fla"), "", files("recomp.bin"), false},
		{"folder, old peer", ShapeFolder, "save", files("recomp.bin", "config.json"), "", files("ZELDA.fla"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			why := shapeClash(c.localShape, c.localName, c.local, c.remoteShape, c.remote)
			if (why != "") != c.clash {
				t.Fatalf("shapeClash = %q, want a clash: %v", why, c.clash)
			}
		})
	}
}

func TestShapeClash_SaysWhichFiles(t *testing.T) {
	why := shapeClash(ShapeFile, "ZELDA.fla", files("ZELDA.fla"), ShapeFolder,
		files("a", "b", "c", "d", "e"))
	for _, want := range []string{"ZELDA.fla", "a, b, c and 2 more"} {
		if !strings.Contains(why, want) {
			t.Errorf("%q does not say %q", why, want)
		}
	}
}

func TestLocalShapeAndFileName(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "save.srm")
	if err := os.WriteFile(file, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	if got := LocalShape(dir); got != ShapeFolder {
		t.Errorf("LocalShape(folder) = %q", got)
	}
	if got := LocalShape(file); got != ShapeFile {
		t.Errorf("LocalShape(file) = %q", got)
	}
	if got := LocalShape(filepath.Join(dir, "missing")); got != "" {
		t.Errorf("LocalShape(missing) = %q", got)
	}
	for in, want := range map[string]string{
		`C:\Emu\Save\ZELDA.fla`:         "ZELDA.fla",
		"/home/deck/emu/save/ZELDA.fla": "ZELDA.fla",
		`D:\saves\`:                     "saves",
	} {
		if got := FileName(in); got != want {
			t.Errorf("FileName(%q) = %q, want %q", in, got, want)
		}
	}
}

// The app is told which refusal this is, so that it says what helps instead of
// promising another try — and once, however often the sync comes round.
func TestShapeClashIsNamedToTheApp(t *testing.T) {
	var got []ProgressEvent
	e := &Engine{Progress: ProgressCallbacks{OnSyncError: func(_ string, ev ProgressEvent) { got = append(got, ev) }}}
	for range 3 {
		e.noteShapeClash("named-to-the-app", "Zelda", Peer{ID: "deck", Name: "Steam Deck"}, "it is the single file a.sav here")
	}
	if len(got) != 1 || got[0].Reason != ReasonShape || got[0].PeerName != "Steam Deck" || got[0].Error == "" {
		t.Fatalf("the app heard %+v, want one refusal named %q", got, ReasonShape)
	}
	// Both interfaces read it under this name (lib/stores.js).
	if sent, err := json.Marshal(got[0]); err != nil || !strings.Contains(string(sent), `"reason":"shape"`) {
		t.Errorf("sent as %s (%v)", sent, err)
	}
}
