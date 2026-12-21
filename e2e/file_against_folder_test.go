package e2e

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/testutil"
)

// GitHub #185: an emulator save tracked as one file on A, offered to B, and
// placed on B at a folder already holding files of its own — a recomp's save
// folder. A single-file save has room for exactly one file, and every file B
// sent was written over it: A's emulator save ended up holding B's config, with
// no safety copy, and B's folder then lost the files A no longer listed.

// placeSingleFileOffer tracks ZELDA.fla on A as a single file, has B record the
// offer, writes B's folder with the given files, and places the offer there.
func placeSingleFileOffer(t *testing.T, a, b *testutil.TestDaemon, onB map[string]string) (gameID, emuDir, emuFile, folder string) {
	t.Helper()
	a.PairWith(b)
	setUnknownGamePolicy(t, b, store.UnknownGameAsk)

	emuDir = filepath.Join(a.SaveDir, "Project64", "Save")
	emuFile = filepath.Join(emuDir, "ZELDA.fla")
	mustWrite(t, emuFile, "EMULATOR SAVE")
	mustWrite(t, filepath.Join(emuDir, "OTHER GAME.eep"), "another game's save")
	gameID = trackAt(a, "Zelda", emuFile)

	syncTo(a, gameID, b.NodeID())
	if !testutil.WaitFor(30*time.Second, func() bool {
		offers, _ := b.Daemon.Store.ListOfferedGames()
		return len(offers) > 0
	}) {
		t.Fatal("setup: no offer was recorded on B")
	}

	folder = filepath.Join(b.SaveDir, "Recomp", "saves")
	if err := os.MkdirAll(folder, 0o777); err != nil {
		t.Fatal(err)
	}
	for name, content := range onB {
		mustWrite(t, filepath.Join(folder, name), content)
	}
	var placed struct {
		ID string `json:"id"`
	}
	b.API(http.MethodPost, "/api/offered-games/"+gameID+"/place", map[string]string{"path": folder}, &placed)
	if placed.ID != gameID {
		t.Fatalf("setup: placing the offer failed: %s", b.LastError())
	}
	return gameID, emuDir, emuFile, folder
}

// listDir is every file under dir, by its path there, with its contents.
func listDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		b, _ := os.ReadFile(p)
		out[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	return out
}

func sameFiles(t *testing.T, who, dir string, want map[string]string) {
	t.Helper()
	got := listDir(t, dir)
	if len(got) != len(want) {
		t.Errorf("%s holds %v, want exactly %v", who, got, want)
		return
	}
	for name, content := range want {
		if got[name] != content {
			t.Errorf("%s: %s holds %q, want %q (all: %v)", who, name, got[name], content, got)
		}
	}
}

func TestFileAgainstFolder_NothingIsWrittenEitherWay(t *testing.T) {
	a := testutil.NewTestDaemon(t, "Shape-A")
	b := testutil.NewTestDaemon(t, "Shape-B")
	recompFiles := map[string]string{"recomp.bin": "RECOMP OWN SAVE", "config.json": "RECOMP CONFIG"}
	gameID, emuDir, _, folder := placeSingleFileOffer(t, a, b, recompFiles)

	// Both ways, more than once: the damage used to come from either side,
	// and from the syncs that follow a first one.
	for i := 0; i < 3; i++ {
		if status, _ := syncTo(a, gameID, b.NodeID()); status != "shape_mismatch" {
			t.Errorf("A -> B round %d: %q, want shape_mismatch", i, status)
		}
		if status, _ := syncTo(b, gameID, a.NodeID()); status != "shape_mismatch" {
			t.Errorf("B -> A round %d: %q, want shape_mismatch", i, status)
		}
	}
	a.WaitSyncIdle(gameID)
	b.WaitSyncIdle(gameID)

	sameFiles(t, "A's emulator folder", emuDir, map[string]string{
		"ZELDA.fla": "EMULATOR SAVE", "OTHER GAME.eep": "another game's save",
	})
	sameFiles(t, "B's recomp folder", folder, recompFiles)

	// Said, on both devices, and in words that say what to do.
	for _, d := range []*testutil.TestDaemon{a, b} {
		said := false
		for _, entry := range d.Daemon.Log.History() {
			if entry.Level == "error" && strings.Contains(entry.Message, "was not synced") &&
				strings.Contains(entry.Message, "Track the game the same way on both") {
				said = true
			}
		}
		if !said {
			t.Errorf("%s never said why %q was not synced", d.Name(), gameID)
		}
	}
}

// The way a single file offered by another device has always been placed: in
// an empty folder. It must go on syncing both ways — until the folder gains a
// file of its own.
func TestFileAgainstFolder_AnEmptyFolderStillTakesTheFile(t *testing.T) {
	a := testutil.NewTestDaemon(t, "ShapeEmpty-A")
	b := testutil.NewTestDaemon(t, "ShapeEmpty-B")
	gameID, emuDir, emuFile, folder := placeSingleFileOffer(t, a, b, nil)
	onB := filepath.Join(folder, "ZELDA.fla")

	syncTo(a, gameID, b.NodeID())
	if !testutil.WaitFor(30*time.Second*testutil.TimeoutScale, func() bool {
		got, _ := os.ReadFile(onB)
		return string(got) == "EMULATOR SAVE"
	}) {
		t.Fatalf("the save never reached B's folder: %v", listDir(t, folder))
	}
	a.WaitSyncIdle(gameID)
	b.WaitSyncIdle(gameID)

	time.Sleep(1100 * time.Millisecond)
	mustWrite(t, emuFile, "PLAYED ON A")
	syncTo(a, gameID, b.NodeID())
	if !testutil.WaitFor(30*time.Second*testutil.TimeoutScale, func() bool {
		got, _ := os.ReadFile(onB)
		return string(got) == "PLAYED ON A"
	}) {
		got, _ := os.ReadFile(onB)
		t.Fatalf("A's edit never reached B: B holds %q", got)
	}
	a.WaitSyncIdle(gameID)
	b.WaitSyncIdle(gameID)

	time.Sleep(1100 * time.Millisecond)
	mustWrite(t, onB, "PLAYED ON B")
	syncTo(b, gameID, a.NodeID())
	if !testutil.WaitFor(30*time.Second*testutil.TimeoutScale, func() bool {
		got, _ := os.ReadFile(emuFile)
		return string(got) == "PLAYED ON B"
	}) {
		got, _ := os.ReadFile(emuFile)
		t.Fatalf("B's edit never reached A: A holds %q", got)
	}
	a.WaitSyncIdle(gameID)
	b.WaitSyncIdle(gameID)

	sameFiles(t, "A's emulator folder", emuDir, map[string]string{
		"ZELDA.fla": "PLAYED ON B", "OTHER GAME.eep": "another game's save",
	})
	sameFiles(t, "B's folder", folder, map[string]string{"ZELDA.fla": "PLAYED ON B"})

	// Then B's folder gains a file of its own: from here it would be written
	// over A's one file, and then deleted from B.
	time.Sleep(1100 * time.Millisecond)
	mustWrite(t, filepath.Join(folder, "config.ini"), "B CONFIG")
	for i := 0; i < 2; i++ {
		if status, _ := syncTo(b, gameID, a.NodeID()); status != "shape_mismatch" {
			t.Errorf("B -> A after B's folder gained a file: %q, want shape_mismatch", status)
		}
		if status, _ := syncTo(a, gameID, b.NodeID()); status != "shape_mismatch" {
			t.Errorf("A -> B after B's folder gained a file: %q, want shape_mismatch", status)
		}
	}
	a.WaitSyncIdle(gameID)
	b.WaitSyncIdle(gameID)
	sameFiles(t, "A's emulator folder", emuDir, map[string]string{
		"ZELDA.fla": "PLAYED ON B", "OTHER GAME.eep": "another game's save",
	})
	sameFiles(t, "B's folder", folder, map[string]string{"ZELDA.fla": "PLAYED ON B", "config.ini": "B CONFIG"})
}

// A device that predates the check asks as it always has, and would write the
// folder's files over its one file: the device holding the folder refuses it.
func TestFileAgainstFolder_TheFolderSideRefusesAnAskingSingleFile(t *testing.T) {
	a := testutil.NewTestDaemon(t, "ShapeAsk-A")
	b := testutil.NewTestDaemon(t, "ShapeAsk-B")
	a.PairWith(b)
	folder := filepath.Join(b.SaveDir, "Recomp", "saves")
	mustWrite(t, filepath.Join(folder, "recomp.bin"), "RECOMP OWN SAVE")
	mustWrite(t, filepath.Join(folder, "config.json"), "RECOMP CONFIG")
	gameID := trackAt(b, "Zelda", folder)

	var peer syncengine.Peer
	if !testutil.WaitFor(30*time.Second, func() bool {
		for _, p := range a.Daemon.P2P.OnlinePeers() {
			if p.ID == b.NodeID() {
				peer = p
				return true
			}
		}
		return false
	}) {
		t.Fatal("setup: B never came online for A")
	}
	ask := func(q syncengine.ManifestQuery) (syncengine.ManifestResponse, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return a.Daemon.P2P.Sync.Transport.FetchManifest(ctx, peer, gameID, q)
	}

	emuFile := filepath.Join(a.SaveDir, "Project64", "Save", "ZELDA.fla")
	if _, err := ask(syncengine.ManifestQuery{Name: "Zelda", SavePath: emuFile, IsFile: true}); err == nil ||
		!strings.Contains(err.Error(), syncengine.ShapeMismatchMessage) {
		t.Errorf("a single file asking for a folder of other files was answered: %v", err)
	}
	// Even under the name of one of them: the other one would still be written
	// over it.
	if _, err := ask(syncengine.ManifestQuery{Name: "Zelda", SavePath: filepath.Join(a.SaveDir, "recomp.bin"), IsFile: true}); err == nil ||
		!strings.Contains(err.Error(), syncengine.ShapeMismatchMessage) {
		t.Errorf("a single file asking for a folder holding it and another file was answered: %v", err)
	}
	// A folder asking is answered, and told the shape.
	resp, err := ask(syncengine.ManifestQuery{Name: "Zelda", SavePath: filepath.Join(a.SaveDir, "anywhere")})
	if err != nil {
		t.Fatalf("a folder asking was refused: %v", err)
	}
	if resp.Shape != syncengine.ShapeFolder || len(resp.Manifest.Files) != 2 {
		t.Errorf("answer: shape %q, %d files; want a folder of 2", resp.Shape, len(resp.Manifest.Files))
	}
	sameFiles(t, "B's folder", folder, map[string]string{"recomp.bin": "RECOMP OWN SAVE", "config.json": "RECOMP CONFIG"})
}

// The same for an extra save location. Two locations that start out different
// already wait for someone to choose (root_adopt.go), so the danger is later:
// the location agreed while the folder held only that one file, and then the
// folder side gained another, which was written over the single file. The
// main save goes on syncing; the location is left alone, and said.
func TestFileAgainstFolder_AnExtraLocationIsLeftAlone(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "ShapeRoot", map[string]string{"save.sav": "primary data"})

	aEmu := extraDir(t, a, "emu")
	writeIn(t, aEmu, "battery.srm", "SHARED SAVE")
	writeIn(t, aEmu, "other.srm", "another game's save")
	bEmu := extraDir(t, b, "emu")
	writeIn(t, bEmu, "battery.srm", "SHARED SAVE")

	addRoot(t, a, gameID, "emu", filepath.Join(aEmu, "battery.srm"))
	addRoot(t, b, gameID, "emu", bEmu)
	time.Sleep(syncSettleWindow)
	syncTo(a, gameID, b.NodeID())
	syncTo(b, gameID, a.NodeID())
	a.WaitSyncIdle(gameID)
	b.WaitSyncIdle(gameID)

	// B's folder gains a file of its own.
	writeIn(t, bEmu, "config.ini", "B CONFIG")
	a.WriteSave("save.sav", "primary data, played")
	time.Sleep(syncSettleWindow)
	for i := 0; i < 2; i++ {
		syncTo(b, gameID, a.NodeID())
		syncTo(a, gameID, b.NodeID())
	}
	a.WaitSyncIdle(gameID)
	b.WaitSyncIdle(gameID)

	if !testutil.WaitFor(30*time.Second*testutil.TimeoutScale, func() bool {
		return b.ReadSave("save.sav") == "primary data, played"
	}) {
		t.Errorf("the main save stopped syncing: B holds %q", b.ReadSave("save.sav"))
	}
	sameFiles(t, "A's emulator folder", aEmu, map[string]string{
		"battery.srm": "SHARED SAVE", "other.srm": "another game's save",
	})
	sameFiles(t, "B's emu location", bEmu, map[string]string{"battery.srm": "SHARED SAVE", "config.ini": "B CONFIG"})

	said := false
	for _, entry := range a.Daemon.Log.History() {
		if entry.Level == "error" && strings.Contains(entry.Message, "(emu)") && strings.Contains(entry.Message, "was not synced") {
			said = true
		}
	}
	if !said {
		t.Error("A never said why the emu location was not synced")
	}
}

// Over the relay the answer comes from another handler, which needs the same
// refusal and the same report of its shape.
func TestFileAgainstFolder_OverTheRelay(t *testing.T) {
	relayURL, _ := startRelayServer(t)
	a := testutil.NewTestDaemon(t, "ShapeWan-A")
	b := testutil.NewTestDaemon(t, "ShapeWan-B")

	emuDir := filepath.Join(a.SaveDir, "Project64", "Save")
	emuFile := filepath.Join(emuDir, "ZELDA.fla")
	mustWrite(t, emuFile, "EMULATOR SAVE")
	folder := filepath.Join(b.SaveDir, "Recomp", "saves")
	recompFiles := map[string]string{"recomp.bin": "RECOMP OWN SAVE", "config.json": "RECOMP CONFIG"}
	for name, content := range recompFiles {
		mustWrite(t, filepath.Join(folder, name), content)
	}
	restoreSyncOnTrack := suppressSyncOnTrack(a, b) // see sync_on_track_test.go
	gameID := trackAt(a, "Zelda", emuFile)
	if got := trackAt(b, "Zelda", folder); got != gameID {
		t.Fatalf("setup: the two devices track it as %q and %q", gameID, got)
	}
	restoreSyncOnTrack()
	pairOverRelay(t, a, b, relayURL, "shape-room")

	for i := 0; i < 2; i++ {
		if status, _ := syncTo(a, gameID, b.NodeID()); status != "shape_mismatch" {
			t.Errorf("A -> B over the relay, round %d: %q, want shape_mismatch", i, status)
		}
		if status, _ := syncTo(b, gameID, a.NodeID()); status != "shape_mismatch" {
			t.Errorf("B -> A over the relay, round %d: %q, want shape_mismatch", i, status)
		}
	}
	a.WaitSyncIdle(gameID)
	b.WaitSyncIdle(gameID)
	sameFiles(t, "A's emulator folder", emuDir, map[string]string{"ZELDA.fla": "EMULATOR SAVE"})
	sameFiles(t, "B's recomp folder", folder, recompFiles)

	// An older device asking over the relay is refused too, and a folder
	// asking is told the shape.
	var peer syncengine.Peer
	for _, p := range a.Daemon.P2P.OnlinePeers() {
		if p.ID == b.NodeID() {
			peer = p
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := a.Daemon.P2P.Sync.Transport.FetchManifest(ctx, peer, gameID,
		syncengine.ManifestQuery{Name: "Zelda", SavePath: emuFile, IsFile: true}); err == nil ||
		!strings.Contains(err.Error(), syncengine.ShapeMismatchMessage) {
		t.Errorf("a single file asking over the relay was answered: %v", err)
	}
	resp, err := a.Daemon.P2P.Sync.Transport.FetchManifest(ctx, peer, gameID,
		syncengine.ManifestQuery{Name: "Zelda", SavePath: filepath.Join(a.SaveDir, "anywhere")})
	if err != nil || resp.Shape != syncengine.ShapeFolder {
		t.Errorf("a folder asking over the relay: shape %q, err %v; want a folder", resp.Shape, err)
	}
}

// "Keep theirs" on a conflict raised while B's folder held only the one file:
// by the time it is answered the folder has gained another, and taking B's save
// would write both over A's one file.
func TestFileAgainstFolder_KeepTheirsAfterTheFolderGainedAFile(t *testing.T) {
	a := testutil.NewTestDaemon(t, "ShapeKeep-A")
	b := testutil.NewTestDaemon(t, "ShapeKeep-B")
	gameID, emuDir, emuFile, folder := placeSingleFileOffer(t, a, b, nil)
	onB := filepath.Join(folder, "ZELDA.fla")
	syncTo(a, gameID, b.NodeID())
	if !testutil.WaitFor(30*time.Second*testutil.TimeoutScale, func() bool {
		got, _ := os.ReadFile(onB)
		return string(got) == "EMULATOR SAVE"
	}) {
		t.Fatalf("setup: the save never reached B: %v", listDir(t, folder))
	}
	a.WaitSyncIdle(gameID)
	b.WaitSyncIdle(gameID)
	pauseAutoSync(t, a, b, gameID)

	time.Sleep(1100 * time.Millisecond)
	mustWrite(t, emuFile, "PLAYED ON A")
	mustWrite(t, onB, "PLAYED ON B")
	syncTo(a, gameID, b.NodeID())
	if !testutil.WaitFor(30*time.Second, func() bool {
		_, raised := a.Daemon.P2P.Sync.ActiveConflicts()[gameID]
		return raised
	}) {
		t.Fatal("setup: no conflict was raised on A")
	}

	mustWrite(t, filepath.Join(folder, "config.ini"), "B CONFIG")
	if _, err := a.Daemon.P2P.Sync.ResolveConflict(context.Background(), gameID, b.NodeID(), "keep-remote"); err == nil ||
		!strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("keep theirs went ahead: %v", err)
	}
	sameFiles(t, "A's emulator folder", emuDir, map[string]string{
		"ZELDA.fla": "PLAYED ON A", "OTHER GAME.eep": "another game's save",
	})
	sameFiles(t, "B's folder", folder, map[string]string{"ZELDA.fla": "PLAYED ON B", "config.ini": "B CONFIG"})
}

// The same for an extra location's conflict.
func TestFileAgainstFolder_KeepTheirsForALocationAfterTheFolderGainedAFile(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "ShapeRootKeep", map[string]string{"save.sav": "primary data"})
	aEmu := extraDir(t, a, "emu")
	writeIn(t, aEmu, "battery.srm", "A'S SAVE")
	writeIn(t, aEmu, "other.srm", "another game's save")
	bEmu := extraDir(t, b, "emu")
	writeIn(t, bEmu, "battery.srm", "B'S SAVE")
	addRoot(t, a, gameID, "emu", filepath.Join(aEmu, "battery.srm"))
	addRoot(t, b, gameID, "emu", bEmu)
	pauseAutoSync(t, a, b, gameID)
	time.Sleep(syncSettleWindow)
	syncTo(a, gameID, b.NodeID())
	if !testutil.WaitFor(30*time.Second, func() bool { return len(a.Daemon.P2P.Sync.ActiveRootConflicts()) > 0 }) {
		t.Fatal("setup: no conflict was raised over the emu location")
	}

	writeIn(t, bEmu, "config.ini", "B CONFIG")
	if err := a.Daemon.P2P.Sync.ResolveRootConflict(context.Background(), gameID, b.NodeID(), "emu", "keep-remote"); err == nil ||
		!strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("keep theirs for the location went ahead: %v", err)
	}
	sameFiles(t, "A's emulator folder", aEmu, map[string]string{"battery.srm": "A'S SAVE", "other.srm": "another game's save"})
	sameFiles(t, "B's emu location", bEmu, map[string]string{"battery.srm": "B'S SAVE", "config.ini": "B CONFIG"})
}
