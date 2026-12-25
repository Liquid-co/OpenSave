package syncengine

import (
	"context"
	"maps"
	"slices"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/ignore"
	"github.com/opensave/opensave/internal/store"
)

// Which of two saves carries on from the other, by the states each device has
// held.
//
// What two devices last agreed on is where both start from, and with two of
// them that is enough. With three it falls behind: two of them take a save
// from the third, each on its own. They hold the same save then and have not
// said so to each other. When one of them is played on, both have moved off
// what they agreed on, and the person was asked to choose between a save and
// the one it carries on from. When one of them put its earlier save back, that
// was the very one agreed on: it read as the side that had not moved, and the
// other's save undid the restore.
//
// So each device keeps the states of a save it has held, in order
// (store.NoteHeld), and says with its files what it last agreed on with the
// one asking and what it has held since. A device that has held the save the
// other has now, and left it, is ahead of it.
//
// This needs no more than the states: nobody's clock, and no third device.

// Agreed is what a device last agreed on with the one asking about a save
// location, and the states it has held since.
type Agreed struct {
	store.Agreement
	Asked []AskedToDelete `json:"asked,omitempty"`
}

// AskedToDelete is a state from which other devices' deletions, and nothing
// else, have led to the one a device is at now, and what they took since. The
// device that asked for them sends the rest of its save in a request of its
// own, and between the two this one is at a state nobody chose. A third device
// then saw a save with a change of its own in it.
//
// Deletions come in one after the other, and the other device can be at any
// state between them: each is given.
type AskedToDelete struct {
	Before string   `json:"before"`
	Lost   []string `json:"lost"`
}

// maxAsked is how many of those are kept.
const maxAsked = 10

// carriesOn reports whether a save goes on from one that others' deletions
// have led to: one of the states before them was agreed on, or held here since
// and left, and it lacks all that was deleted after, so that it loses nothing
// by it.
func carriesOn(m delta.Manifest, asked []AskedToDelete, left []string, agreed string) bool {
	return slices.ContainsFunc(asked, func(a AskedToDelete) bool {
		return (a.Before == agreed || slices.Contains(left, a.Before)) && !slices.ContainsFunc(a.Lost, func(p string) bool {
			_, has := m.Files[p]
			return has || slices.Contains(m.Dirs, p)
		})
	})
}

// AgreedWith is what this device last agreed on with a peer, by location
// (ManifestResponse.Agreed).
func (e *Engine) AgreedWith(gameID, peerID string) map[string]Agreed {
	if peerID == "" {
		return nil
	}
	roots := []string{delta.PrimaryRoot}
	if paths, err := e.Store.GameRootPaths(gameID); err == nil {
		roots = append(roots, slices.Collect(maps.Keys(paths))...)
	}
	agreed := map[string]Agreed{}
	for _, root := range roots {
		if a := e.Store.AgreementWith(gameID, peerID, root); a.Hash != "" {
			agreed[root] = Agreed{a, e.askedToDelete(gameID, root)}
		}
	}
	return agreed
}

func (e *Engine) askedToDelete(gameID, root string) []AskedToDelete {
	e.heldMu.Lock()
	defer e.heldMu.Unlock()
	if last := e.held[gameID+"\x00"+root]; last != nil {
		return last.asked
	}
	return nil
}

// heldFiles is the state of a save location noted last, and the files another
// device has asked to delete of it since.
type heldFiles struct {
	hash  string
	files map[string]string
	dirs  []string
	gone  map[string]bool
	asked []AskedToDelete
}

// noteHeld records that a save location here holds the files of a manifest, as
// this device's exclusion rules see them.
//
// After the state it was left in by the deletions another device asked for, if
// there were any: that device knows it as its own, and a game that saved right
// after them left nothing else to know it by.
func (e *Engine) noteHeld(gameID, root string, filtered delta.Manifest) {
	now := &heldFiles{hash: filtered.RootHash(delta.PrimaryRoot), files: make(map[string]string, len(filtered.Files)), dirs: filtered.Dirs}
	for p, f := range filtered.Files {
		now.files[p] = f.Hash
	}
	key := gameID + "\x00" + root
	e.heldMu.Lock()
	defer e.heldMu.Unlock()
	if last := e.held[key]; last != nil && last.hash == now.hash {
		now.asked, now.gone = last.asked, last.gone // it can have been read before those went
	} else if last != nil && len(last.gone) > 0 {
		left := delta.Manifest{Files: map[string]delta.FileEntry{}}
		for p, hash := range last.files {
			if !last.gone[p] {
				left.Files[p] = delta.FileEntry{Hash: hash}
			}
		}
		for _, dir := range last.dirs {
			if !last.gone[dir] {
				left.Dirs = append(left.Dirs, dir)
			}
		}
		hash := left.RootHash(delta.PrimaryRoot)
		e.noteHeldHash(gameID, root, hash)
		if hash == now.hash {
			gone := slices.Collect(maps.Keys(last.gone))
			for _, a := range last.asked[max(0, len(last.asked)-maxAsked+1):] {
				now.asked = append(now.asked, AskedToDelete{a.Before, slices.Concat(a.Lost, gone)})
			}
			now.asked = append(now.asked, AskedToDelete{last.hash, gone})
		}
	}
	if e.held == nil {
		e.held = map[string]*heldFiles{}
	}
	e.held[key] = now
	e.noteHeldHash(gameID, root, now.hash)
}

// readHeld reads a save location and notes that this device holds it, both
// before anything can replace the save. Noted a moment later, a save read just
// before a restore came after the one restored, and read as the later of the two.
//
// path is where the caller has the location. With the game in another folder by
// now it is not read: the save there is not one held in this one, and an old copy
// here had gone on from it and replaced the later save of the others.
//
// The manifest is all of the location, what rules leave out included.
func (e *Engine) readHeld(ctx context.Context, gameID, root, path string, rules ignore.Rules) (delta.Manifest, error) {
	done, err := e.Reading(ctx, gameID)
	if err != nil {
		return delta.Manifest{}, err
	}
	defer done()
	if now, err := e.folderOf(gameID, root); err != nil || now != path {
		return delta.Manifest{}, errSaveMoved
	}
	m, err := delta.BuildManifest(path)
	if err == nil {
		e.noteHeld(gameID, root, filterManifest(m, rules))
	}
	return m, err
}

// folderOf is where a save location of a game is.
func (e *Engine) folderOf(gameID, root string) (string, error) {
	if root != delta.PrimaryRoot {
		extra, err := e.Store.GameRootPaths(gameID)
		return extra[root], err
	}
	game, err := e.Store.GetGame(gameID)
	return game.SavePath, err
}

// NoteHeldNow records what the save of a game is under a list of files that
// shouldn't sync that was just changed. A game that saves right after it, before
// a sync has read the save, left nothing to know that state by. A device that
// was off, with another version of a file that no longer syncs, is at it when it
// comes back, and was taken for one that had changed its save as well.
func (e *Engine) NoteHeldNow(ctx context.Context, gameID string) {
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return
	}
	folders := map[string]string{delta.PrimaryRoot: game.SavePath}
	if extra, err := e.Store.GameRootPaths(gameID); err == nil {
		maps.Copy(folders, extra)
	}
	rules := e.rulesFor(gameID)
	for root, path := range folders {
		_, _ = e.readHeld(ctx, gameID, root, path, rules)
	}
}

func (e *Engine) noteHeldHash(gameID, root, hash string) {
	if err := e.Store.NoteHeld(gameID, root, hash); err != nil {
		e.Log("warn", err.Error())
	}
}

// noteGone records that a file or folder was deleted here at a peer's request.
func (e *Engine) noteGone(gameID, root, rel string) {
	e.heldMu.Lock()
	defer e.heldMu.Unlock()
	if last := e.held[gameID+"\x00"+root]; last != nil && (last.files[rel] != "" || slices.Contains(last.dirs, rel)) {
		if last.gone == nil {
			last.gone = map[string]bool{}
		}
		last.gone[rel] = true
	}
}

// noteTaken records that a save location here holds a peer's save, taken as it
// is, with the states that led to it there since the two last agreed. They lead
// to the save here now. A third device can be at one of them: it took the save
// while the game was still writing it, say.
func (e *Engine) noteTaken(gameID, root, base string, remote delta.Manifest, answer ManifestResponse) {
	for _, hash := range leftSince(answer.Agreed[root].Agreement, base, remote.RootHash(delta.PrimaryRoot)) {
		e.noteHeldHash(gameID, root, hash)
	}
	e.noteHeld(gameID, root, remote)
	e.Store.PutBackIsOver(gameID, root, remote.RootHash(delta.PrimaryRoot))
}

// noteLeavesPeerAt records the state a peer is left in by the deletions it is
// asked to make, before it takes the rest: what it held, and this device's
// save goes on from, without them. The peer is at that state when its own sync
// comes to take the rest, and it is a step on the way to the save here.
func (e *Engine) noteLeavesPeerAt(gameID, root string, d Decision, local, remote delta.Manifest) {
	if len(d.FilesToDeleteOnPeer)+len(d.DirsToDeleteOnPeer) == 0 {
		return
	}
	left := delta.Manifest{Files: maps.Clone(remote.Files)}
	for _, p := range d.FilesToDeleteOnPeer {
		delete(left.Files, p)
	}
	for _, dir := range remote.Dirs {
		if !slices.Contains(d.DirsToDeleteOnPeer, dir) {
			left.Dirs = append(left.Dirs, dir)
		}
	}
	e.noteHeld(gameID, root, left)
	e.noteHeld(gameID, root, local)
}

// sideBehind is what whoIsBehind found.
type sideBehind int

const (
	unknownBehind sideBehind = iota
	thisBehind               // the peer's save carries on from the one here
	peerBehind               // the save here carries on from the peer's
)

// whoIsBehind settles which of two saves of a location carries on from the
// other, where the states the two devices have held say so. base is what this
// device recorded as last agreed on; local and remote are as its rules see
// them.
//
// Each can have held the other's. One of them then went back to a save from
// before, and if it was put back from the history on one side only
// (store.CloudHead.PutBack), that was a decision made after both had held the
// other one, and it stands. Otherwise nobody can tell.
func (e *Engine) whoIsBehind(ctx context.Context, gameID string, peer Peer, root, base string, local, remote delta.Manifest, answer ManifestResponse) sideBehind {
	localHash, remoteHash := local.RootHash(delta.PrimaryRoot), remote.RootHash(delta.PrimaryRoot)
	if base == "" || localHash == remoteHash {
		return unknownBehind
	}
	// An empty folder is a state like any other only where it was emptied on
	// purpose. The one that did it can have started a new save since, and a
	// third device be at the empty one still.
	if len(local.Files) == 0 && !e.DeletionConfirmed(gameID) || len(remote.Files) == 0 && !answer.DeletionConfirmed {
		return unknownBehind
	}
	theirs := answer.Agreed[root]
	ours, later := e.Store.AgreementAsOf(gameID, peer.ID, root, theirs.Agreement)
	left, theyLeft := without(ours.Since, localHash), leftSince(theirs.Agreement, ours.Hash, remoteHash)
	here, there := slices.Contains(left, remoteHash), slices.Contains(theyLeft, localHash)
	if !here && !there {
		// Or would be, but for deletions a third device asked one of them for
		// and the other has as well.
		here = carriesOn(local, theirs.Asked, left, ours.Hash)
		there = carriesOn(remote, e.askedToDelete(gameID, root), theyLeft, ours.Hash)
	}
	switch {
	case here && !there:
		return peerBehind
	case there && !here:
		return thisBehind
	case here && there:
		return e.putBackOnOneSide(ctx, gameID, answer)
	}
	// The two agreed on something since base: whoever is still at it has not
	// moved.
	switch {
	case later && ours.Hash == localHash:
		return thisBehind
	case later && ours.Hash == remoteHash:
		return peerBehind
	case theirs.Hash == remoteHash && len(theyLeft) == 0 && theirs.Count >= ours.Count && e.Store.HasHeld(gameID, root, remoteHash):
		// Two syncs crossed: each device took the other's save at the same
		// moment, and each has recorded another one as agreed on. The peer has
		// not moved from the one it took.
		return peerBehind
	}
	return unknownBehind
}

// leftSince is the states a peer has held since it and this device last agreed,
// on base by this device's account, and left again. The peer tells those since
// the agreement it has a record of, and that can be an earlier one: then those
// up to base are from before.
func leftSince(theirs store.Agreement, base, current string) []string {
	held := theirs.Since
	if theirs.Hash != base {
		for i := len(held) - 1; i >= 0; i-- {
			if held[i] == base {
				held = held[i+1:]
				break
			}
		}
	}
	return without(held, current)
}

// without is states held, oldest first, without the current one.
func without(held []string, current string) []string {
	if n := len(held); n > 0 && held[n-1] == current {
		return held[:n-1]
	}
	return held
}

// putBackOnOneSide is the side behind when the save of the other, and not its
// own, was put back from the history.
func (e *Engine) putBackOnOneSide(ctx context.Context, gameID string, answer ManifestResponse) sideBehind {
	ours, _, err := e.Store.GetCloudHead(gameID)
	if err != nil {
		return unknownBehind
	}
	theirsPutBack := answer.SaveRecord.usable() && answer.SaveRecord.PutBack && answer.SaveRecord.Exact
	switch oursPutBack := ours.PutBack && e.isAt(ctx, gameID, ours); {
	case theirsPutBack && !oursPutBack:
		return thisBehind
	case oursPutBack && !theirsPutBack:
		return peerBehind
	}
	return unknownBehind
}

// isAt reports whether the save here still is the snapshot its record names.
func (e *Engine) isAt(ctx context.Context, gameID string, rec store.CloudHead) bool {
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return false
	}
	whole, ok := e.wholeSave(ctx, game, false)
	return ok && e.saveIs(gameID, rec.Snapshot, whole)
}

// bankBehind records what whoIsBehind found as what the two agree on, with its
// files as what both have held, and returns it: the save of the side behind.
// Not the files while the game is held as emptied, for the reason the push
// proof gives (SyncWithPeer).
func (e *Engine) bankBehind(gameID string, peer Peer, root string, side sideBehind, local, remote delta.Manifest) (agreed string) {
	shared := remote
	if side == thisBehind {
		shared = local
	}
	agreed = shared.RootHash(delta.PrimaryRoot)
	if agreed == e.Store.GetAgreedHashForRoot(gameID, peer.ID, root) {
		return agreed
	}
	if !e.puttingBackWith(gameID, peer.ID) {
		if root == delta.PrimaryRoot {
			e.persistLineage(gameID, peer.ID, shared, shared)
		} else {
			e.persistRootLineage(gameID, peer.ID, root, shared, shared)
		}
	}
	if side == peerBehind && !e.Store.HasHeld(gameID, root, agreed) {
		// Known only by how the peer came to it (carriesOn). A step on the way
		// to the save here all the same: recorded as agreed after that save,
		// the peer's next change read as made without it.
		e.noteHeldHash(gameID, root, agreed)
		e.noteHeldHash(gameID, root, local.RootHash(delta.PrimaryRoot))
	}
	_ = e.Store.StartFrom(gameID, peer.ID, root, agreed)
	return agreed
}
