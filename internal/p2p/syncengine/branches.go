package syncengine

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/opensave/opensave/internal/store"
)

// Which branch a game is on is one choice for all of its devices, and the
// latest one counts. Each device says with its save when the branch was
// switched to (store.BranchSince), a device that follows takes that over, and
// where two are on different branches the one switched to first follows.
//
// It used to be the one that asked, except on the device that was switched by
// hand, which knew what it had left (choices.go). With three devices that was
// not enough. The second had just followed, met the third, which had not heard
// yet, and followed that one back to the old branch. A new branch started empty
// was then filled with the save of the old one.
//
// A device with a version that does not say when is judged as before.

// Placing lets one at a time replace a game's save: a sync with what it has
// fetched, a restore, a switch of branch. Writing (settle.go) keeps the save
// from being read meanwhile, but writes nest, and a restore or a switch could
// land in the middle of a sync putting its files in place. Taken after Writing
// where both are held, and never while Reading.
func (e *Engine) Placing(gameID string) (done func()) {
	e.placesMu.Lock()
	if e.places == nil {
		e.places = map[string]*sync.Mutex{}
	}
	mu := e.places[gameID]
	if mu == nil {
		mu = &sync.Mutex{}
		e.places[gameID] = mu
	}
	e.placesMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

// placeNow does what a sync has to do to the save of a game, unless the game
// was switched to another branch since the sync read it.
func (e *Engine) placeNow(game store.Game, do func() error) error {
	defer e.Placing(game.ID)()
	if e.switchedSince(game) {
		return errSaveMoved
	}
	return do()
}

// branchOf is the branch a game is on.
func (e *Engine) branchOf(gameID string) string {
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return ""
	}
	return game.ActiveBranch
}

// SwitchBranch switches a game to another branch at somebody's request, and
// reports whether it was on another one. Every device follows.
func (e *Engine) SwitchBranch(gameID, name string) (switched bool, err error) {
	defer e.Placing(gameID)()
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return false, err
	}
	was := e.Store.BranchSince(gameID, game.ActiveBranch)
	if err := e.Snapshots.SwitchBranch(gameID, name); err != nil || game.ActiveBranch == name {
		return false, err
	}
	if err := e.Store.SetBranchSince(gameID, name, max(time.Now().UnixMilli(), was+1)); err != nil {
		e.Log("warn", err.Error())
	}
	e.leftBranch(gameID)
	e.NoteBranchSwitch(gameID, game.ActiveBranch)

	// A sync under way read the save of the other branch, and records at its
	// end what the devices share of it.
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.activeSyncs[gameID] {
		if e.switchedInSync == nil {
			e.switchedInSync = map[string]bool{}
		}
		e.switchedInSync[gameID] = true
	}
	return true, nil
}

// leftBranch drops what is remembered, outside the database, of the save on the
// branch a game was switched away from (store.SwitchActiveBranch forgets the
// rest). A branch can be come back to, holding the save it did: what had been
// served of it then read as agreed on, and the folder just emptied for it as
// every file deleted here. And a question about the save left is over. Both
// are in the history, each on its branch. Kept, it was asked of the folder just
// emptied, and nothing was put into that until somebody had answered.
func (e *Engine) leftBranch(gameID string) {
	e.ForgetServed(gameID)
	prefix := rootConflictKey(gameID, "")
	e.mu.Lock()
	for key := range e.rootConflicts {
		if strings.HasPrefix(key, prefix) {
			delete(e.rootConflicts, key)
		}
	}
	if e.switches == nil {
		e.switches = map[string]int{}
	}
	e.switches[gameID]++
	e.mu.Unlock()
	e.clearConflict(gameID)
	e.holdChanged(gameID)
}

// forgetIfSwitched drops what a sync has recorded about a game that was
// switched to another branch while it ran.
func (e *Engine) forgetIfSwitched(gameID string) {
	e.mu.Lock()
	switched := e.switchedInSync[gameID]
	delete(e.switchedInSync, gameID)
	e.mu.Unlock()
	if !switched {
		return
	}
	if err := e.Store.ForgetSharedState(gameID); err != nil {
		e.Log("warn", err.Error())
	}
}

// switchedSince reports whether a game is on another branch than it was, for a
// sync about to replace its save.
func (e *Engine) switchedSince(game store.Game) bool {
	now, err := e.Store.GetGame(game.ID)
	return err == nil && now.ActiveBranch != game.ActiveBranch
}

// peerIsToFollow reports whether a peer on another branch than this device is
// the one to follow.
func (e *Engine) peerIsToFollow(game store.Game, peer Peer, there ManifestResponse) bool {
	stillThere := e.notFollowedYet(game.ID, peer, there.ActiveBranch)
	if there.BranchSince == nil {
		return stillThere
	}
	here := e.Store.BranchSince(game.ID, game.ActiveBranch)
	if here != *there.BranchSince {
		return here > *there.BranchSince
	}
	return game.ActiveBranch > there.ActiveBranch
}

// followBranch puts a game on the branch a peer is on. The caller holds
// Writing. It reports false where the game was switched here meanwhile.
func (e *Engine) followBranch(game store.Game, peer Peer, there ManifestResponse) (bool, error) {
	defer e.Placing(game.ID)()
	if e.switchedSince(game) {
		return false, nil
	}
	since := max(time.Now().UnixMilli(), e.Store.BranchSince(game.ID, game.ActiveBranch)+1)
	if there.BranchSince != nil {
		since = *there.BranchSince
	}
	if err := e.Snapshots.SwitchBranch(game.ID, there.ActiveBranch); err != nil {
		return false, err
	}
	if err := e.Store.SetBranchSince(game.ID, there.ActiveBranch, since); err != nil {
		e.Log("warn", err.Error())
	}
	e.leftBranch(game.ID)
	// Passed on to the devices synced with before this one, also where the two
	// branches hold the same files and there is nothing to fetch.
	e.noteTaking(game.ID)
	// Those that do not say when they switched, and have not heard of this one.
	if peers, err := e.Store.ListPeers(); err == nil {
		for _, p := range peers {
			if p.ID == peer.ID {
				e.Store.ClearPeerNote(game.ID, p.ID, store.NoteLeftBranch)
				continue
			}
			_ = e.Store.SetPeerNote(game.ID, p.ID, store.NoteLeftBranch, game.ActiveBranch)
		}
	}
	return true, nil
}

// onSameBranch notes what a peer on the same branch knows of when it was
// switched to, so that a later switch here comes after it.
func (e *Engine) onSameBranch(game store.Game, peer Peer, there ManifestResponse) {
	e.notFollowedYet(game.ID, peer, there.ActiveBranch) // followed: the note goes
	if there.BranchSince == nil || *there.BranchSince <= e.Store.BranchSince(game.ID, game.ActiveBranch) {
		return
	}
	if err := e.Store.SetBranchSince(game.ID, game.ActiveBranch, *there.BranchSince); err != nil {
		e.Log("warn", fmt.Sprintf("%q: %v", game.Name, err))
	}
}

// noteDatesSwitches remembers whether a peer says when a game came to its
// branch, which one on 2.5.0 or older does not.
func (e *Engine) noteDatesSwitches(peerID string, dates bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.datesSwitches == nil {
		e.datesSwitches = map[string]bool{}
	}
	e.datesSwitches[peerID] = dates
}

// MistakenDeletion reports whether a peer asks for a deletion only because it
// followed this device to another branch.
//
// A device that follows empties its save folder, to take the save of that
// branch. One on 2.5.0 or older can still remember having shown these very
// files to this device, within the last hour and before the two had agreed on
// them. It takes that for what both hold, and its empty folder for every file
// deleted there, and asks for them to be deleted here. The save was then gone
// on every device, and only in the history of the branch.
//
// So nothing is deleted for such a peer from the save of a branch the two have
// shared nothing of. A newer one forgets what it has shown as it switches
// (leftBranch), and is not doubted.
func (e *Engine) MistakenDeletion(gameID, root string, peer Peer) bool {
	if peer.ID == "" {
		return false
	}
	e.mu.Lock()
	dates := e.datesSwitches[peer.ID]
	e.mu.Unlock()
	if dates {
		return false
	}
	game, err := e.Store.GetGame(gameID)
	if err != nil || e.Store.BranchSince(gameID, game.ActiveBranch) == 0 {
		return false
	}
	if e.Store.GetAgreedHashForRoot(gameID, peer.ID, root) != "" {
		return false
	}
	files, _, err := e.Store.GetSyncStateForRoot(gameID, peer.ID, root)
	return err == nil && len(files) == 0
}
