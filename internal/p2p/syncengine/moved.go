package syncengine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/fsx"
	"github.com/opensave/opensave/internal/store"
)

// A sync reads both saves, decides, fetches what it needs and only then
// changes anything. The game can save in between, on either device, and what
// was decided is about a save that is not there any more. Then nothing is
// changed, and the sync runs again on what is there now ("peer_busy").

// errSaveMoved is what a sync stops with then.
var errSaveMoved = errors.New("the save changed while it was being synced")

// errSaveInUse is what a sync stops with when another program has a file open
// that it is about to replace or delete.
var errSaveInUse = errors.New("open in another program, and nothing can replace or delete it until it is closed")

// inUseWait is how long a sync waits for that. A virus scanner or a backup is
// done sooner; a game can have its save open for as long as it runs.
const inUseWait = 3 * time.Second

// waitUntilFree waits until no other program has any of a location's files
// open in a way that keeps them from being replaced or deleted. Asked before
// the first of them is touched: all of a save arrives, or none of it. A file
// that could not be deleted used to stay, unnoticed, as one written here since,
// and went back to the devices it had been deleted on.
func (e *Engine) waitUntilFree(root syncRoot, files ...[]string) error {
	until := time.Now().Add(inUseWait)
	for _, p := range slices.Concat(files...) {
		full := root.Path
		if fi, err := os.Stat(full); err != nil || fi.IsDir() {
			full = delta.LocalNameFor(root.Path, p)
		}
		for fsx.HeldOpen(full) {
			if time.Now().After(until) {
				return fmt.Errorf("%s is %w", p, errSaveInUse)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	return nil
}

// FileGoneMessage is what a device answers when asked for a file that is not
// in its save any more. Asking again does not help, so nobody does.
const FileGoneMessage = "This file is not in the save any more"

// noteLeft remembers a file that a pull from a peer has left for the next one.
func (e *Engine) noteLeft(gameID, root, peerID, tmpPath string) {
	if tmpPath == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	key := gameID + "\x00" + root
	if e.left == nil {
		e.left = map[string]map[string]string{}
	}
	if e.left[key] == nil {
		e.left[key] = map[string]string{}
	}
	e.left[key][tmpPath] = peerID
}

// clearLeft removes what pulls have left in a location, from a peer or, for
// "", from all of them: the save is here now, or another one is.
func (e *Engine) clearLeft(gameID, root, peerID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	key := gameID + "\x00" + root
	for tmpPath, from := range e.left[key] {
		if peerID == "" || from == peerID {
			delta.RemoveLeft(tmpPath)
			delete(e.left[key], tmpPath)
		}
	}
}

// movedHere reports whether any file a sync is about to replace or delete here
// is not the one it was when the save was read. What the game wrote since is
// in no snapshot: the copy taken before a sync replaces files is from before
// the fetching, which can take minutes.
func (e *Engine) movedHere(root syncRoot, was delta.Manifest, d Decision) bool {
	if len(d.FilesToPull)+len(d.FilesToDeleteLocally) == 0 {
		return false
	}
	now, err := delta.BuildManifest(root.Path)
	if err != nil {
		return true
	}
	return differIn(d.FilesToPull, was, now) || differIn(d.FilesToDeleteLocally, was, now)
}

// peerMoved reports whether the peer holds other files now than those a sync
// was to fetch, asked when one of them could not be.
func (e *Engine) peerMoved(ctx context.Context, peer Peer, gameID string, game store.Game, root string, was delta.Manifest, files []string) bool {
	if ctx.Err() != nil {
		return false
	}
	isFile, _ := delta.ResolveLocalSaveFilePath(game.SavePath)
	answer, err := e.fetchManifest(ctx, peer, gameID, ManifestQuery{
		Name: game.Name, SavePath: game.SavePath, IsFile: isFile, AppID: game.AppID, CoverURL: game.CoverURL,
	})
	if err != nil {
		return false
	}
	now := answer.Manifest
	if root != delta.PrimaryRoot {
		now = delta.Manifest{Files: answer.Manifest.Extra[root].Files}
	}
	return differIn(files, was, now)
}

// differIn reports whether two manifests differ in any of the files named.
func differIn(files []string, a, b delta.Manifest) bool {
	for _, p := range files {
		if a.Files[p].Hash != b.Files[p].Hash {
			return true
		}
	}
	return false
}
