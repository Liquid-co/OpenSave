package syncengine

import (
	"context"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// A save location is one of two shapes: a folder, or a single file — an
// emulator's battery save, tracked with "Track a single file instead". Two
// devices need not have tracked the same game the same way: a game offered by
// another device can be placed at a folder here (GitHub #185), and a single
// file is not the same thing as a folder holding it.
//
// One shape against the other syncs only while the folder holds nothing but
// that one file. A single-file save has room for exactly one file: every file
// pulled into it is written over the same path (pullFiles), so a folder's
// files pulled into it left the save holding whichever came last — an
// emulator save replaced by a recomp's config, with no safety copy — and the
// folder then lost the files the other side no longer listed. So anything
// else is refused, both ways, before anything is compared, and said.
//
// A folder holding only that file, or nothing yet, still syncs as it always
// has: that is how a single file offered by another device is placed in an
// empty folder here.

// ShapeMismatchMessage is the answer to a device asking for a save this device
// holds in the other shape. The asking side matches on it (isShapeMismatch);
// one copy of the text, so the two cannot drift.
const ShapeMismatchMessage = "This save is one file on one of the two devices and a folder holding other files on the other"

// What a save location is on its device's disk, as a manifest answer reports
// it. Empty means nothing is there yet, or a device too old to say.
const (
	ShapeFile   = "file"
	ShapeFolder = "folder"
)

// LocalShape reports what path is on this disk: ShapeFile, ShapeFolder, or ""
// when nothing is there.
func LocalShape(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if info.IsDir() {
		return ShapeFolder
	}
	return ShapeFile
}

// FileName is the name a single-file save is listed under in its manifest
// (delta.BuildManifest): its base name. Either separator is taken, since the
// path may come from a device on another system.
func FileName(savePath string) string {
	p := strings.TrimRight(strings.ReplaceAll(savePath, `\`, "/"), "/")
	return delta.NormalizeRelPath(path.Base(p))
}

// shapeClash reports why one save location cannot sync between this device
// and another, or "" when it can. Each side is its shape (ShapeFile,
// ShapeFolder or "") and the files it lists, already filtered by this game's
// rules: a file excluded from syncing is never written anywhere, so it is in
// nobody's way. localName is this device's file name when its location is a
// single file.
//
// The folder side may list one file at most, and only one with the single
// file's name. A name differing only in letter case counts as the same file
// when it is the only one — two systems can store one name differently — but
// not beside another: on a case-sensitive disk (Linux, a Steam Deck) zelda.fla
// and ZELDA.fla are two files, and both would be written over the one.
//
// A device too old to report its shape is judged by what it lists: more than
// one file can only be a folder. One file under another name could be a
// single-file save named differently, which has always ended in a conflict
// for someone to answer, never in a write; that is left as it was.
func shapeClash(localShape, localName string, local map[string]delta.FileEntry, remoteShape string, remote map[string]delta.FileEntry) string {
	switch {
	case localShape == ShapeFile && remoteShape != ShapeFile:
		if onlyThat(remote, localName) || (remoteShape == "" && len(remote) < 2) {
			return ""
		}
		return fmt.Sprintf("it is the single file %s here, and a folder holding %s on the other device",
			localName, describeNames(namesOtherThan(remote, localName)))
	case localShape == ShapeFolder && remoteShape == ShapeFile:
		if len(remote) != 1 {
			if len(local) == 0 {
				return ""
			}
			return fmt.Sprintf("it is a single file on the other device, and a folder holding %s here", describeNames(sortedNames(local)))
		}
		var remoteName string
		for name := range remote {
			remoteName = name
		}
		if onlyThat(local, remoteName) {
			return ""
		}
		return fmt.Sprintf("it is the single file %s on the other device, and a folder holding %s here",
			remoteName, describeNames(namesOtherThan(local, remoteName)))
	}
	return ""
}

// onlyThat reports whether files lists nothing, or that one file alone — under
// its name in any letter case.
func onlyThat(files map[string]delta.FileEntry, name string) bool {
	if len(files) > 1 {
		return false
	}
	for rel := range files {
		return strings.EqualFold(rel, name)
	}
	return true
}

// namesOtherThan lists the files in files not named exactly name.
func namesOtherThan(files map[string]delta.FileEntry, name string) []string {
	var out []string
	for rel := range files {
		if rel != name {
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out
}

func sortedNames(files map[string]delta.FileEntry) []string {
	out := make([]string, 0, len(files))
	for rel := range files {
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}

// describeNames names up to three files, and how many more there are.
func describeNames(names []string) string {
	const shown = 3
	if len(names) <= shown {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:shown], ", "), len(names)-shown)
}

// mainShapeClash is shapeClash for a game's main save location, against the
// answer a peer gave. This device's files are read only when they matter: when
// its save is a folder and the peer's a single file.
func (e *Engine) mainShapeClash(ctx context.Context, gameID string, game store.Game, remoteData ManifestResponse) string {
	localShape := LocalShape(game.SavePath)
	switch {
	case localShape == ShapeFile && remoteData.Shape != ShapeFile:
	case localShape == ShapeFolder && remoteData.Shape == ShapeFile:
	default:
		return ""
	}
	rules := e.rulesFor(gameID)
	var local delta.Manifest
	if localShape == ShapeFolder {
		read, err := e.ReadManifest(ctx, gameID, game.SavePath)
		if err != nil {
			return "" // the sync reads it again, and says why it cannot
		}
		local = filterManifest(read, rules)
	}
	return shapeClash(localShape, FileName(game.SavePath), local.Files,
		remoteData.Shape, filterManifest(remoteData.Manifest, rules).Files)
}

// ShapeClashForAsker is shapeClash from the side answering a manifest request:
// a device that says its save is a single file (asker), at askerPath, asking
// for this game's save, which is local here. A device that predates this check
// would otherwise pull this folder's files into its one file; one that does not
// refuses on its own as well. rules are this game's here.
func (e *Engine) ShapeClashForAsker(gameID, savePath string, local delta.Manifest, askerIsFile bool, askerPath string) string {
	if !askerIsFile || strings.TrimSpace(askerPath) == "" {
		return ""
	}
	name := FileName(askerPath)
	filtered := filterManifest(local, e.rulesFor(gameID))
	return shapeClash(LocalShape(savePath), FileName(savePath), filtered.Files,
		ShapeFile, map[string]delta.FileEntry{name: {}})
}

// isShapeMismatch reports whether a peer refused to describe a save because it
// holds it in the other shape.
func isShapeMismatch(err error) bool {
	return err != nil && strings.Contains(err.Error(), ShapeMismatchMessage)
}

// shapeNotes keeps a refusal from being said on every sync: once, then again
// after shapeRetell, per game and device.
var shapeNotes = struct {
	sync.Mutex
	said map[string]time.Time
}{said: map[string]time.Time{}}

const shapeRetell = 30 * time.Minute

// noteShapeClash says, at most once in shapeRetell, that a save was left alone
// because the two devices hold it in different shapes, and what to do about it.
func (e *Engine) noteShapeClash(gameID, gameName string, peer Peer, why string) {
	key := gameID + "\x00" + peer.ID
	shapeNotes.Lock()
	last, said := shapeNotes.said[key]
	if said && time.Since(last) < shapeRetell {
		shapeNotes.Unlock()
		return
	}
	shapeNotes.said[key] = time.Now()
	shapeNotes.Unlock()

	msg := fmt.Sprintf("%q was not synced with %s: %s. A single-file save can only hold that one file, so syncing would overwrite it. "+
		"Nothing was changed on either device. Track the game the same way on both — the file on its own, or the folder holding it — "+
		"or move the other files out of that folder.", gameName, peer.Name, why)
	if e.Log != nil {
		e.Log("error", msg)
	}
	// The toast shows a line of it; the activity log has the rest.
	if e.Progress.OnSyncError != nil {
		e.Progress.OnSyncError(gameID, ProgressEvent{PeerName: peer.Name, Reason: ReasonShape,
			Error: "it is one file on one device and a folder of other files on the other, so nothing was changed (Activity says what to do)"})
	}
}
