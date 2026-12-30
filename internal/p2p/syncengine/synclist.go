package syncengine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/opensave/opensave/internal/store"
)

// A game's list of files that shouldn't sync is shared by the devices that
// sync it (store/sync_list.go). A change is told to all of them at once. One
// that was away then learns of it with its next sync: every answer about a
// game's files comes with the list the other device goes by, and before
// anything is compared the older of the two gives way. Where that is the other
// device's, it is given this one first, and asked again: what it says it holds,
// and agreed on, it says of the files its list leaves in.

// giveListTimeout is how long a sync waits for the other device to take a
// list. It goes on without after that, as with a device that has none to share.
const giveListTimeout = 15 * time.Second

// SyncListOf is a game's list as this device has it, to tell another one; nil
// if the game cannot be read.
func (e *Engine) SyncListOf(gameID string) *store.SyncList {
	list, err := e.Store.SyncListOf(gameID)
	if err != nil {
		return nil
	}
	return &list
}

// TakeSyncList goes by another device's list for the game where that is the
// one to go by. nil is a device that did not say: one on a version that keeps
// the list to itself.
//
// peerID is empty for a request that nobody proved to be a paired device's, as
// for TakeAutoSync.
func (e *Engine) TakeSyncList(gameID, peerID string, theirs *store.SyncList) {
	if theirs == nil || peerID == "" || e.ReplaceSyncList == nil {
		return
	}
	if mine := e.SyncListOf(gameID); mine == nil || !mine.GivesWayTo(*theirs) {
		return
	}
	if err := e.ReplaceSyncList(gameID, peerID, *theirs); err != nil {
		e.Log("warn", fmt.Sprintf("could not take over the files that shouldn't sync of %s: %v", gameID, err))
	}
}

// shareSyncList settles which list the two devices go by, given the peer's. It
// reports whether the peer was given this device's.
func (e *Engine) shareSyncList(ctx context.Context, gameID string, peer Peer, theirs *store.SyncList) (given bool) {
	if theirs == nil {
		return false
	}
	mine := e.SyncListOf(gameID)
	if mine == nil || !theirs.GivesWayTo(*mine) {
		e.TakeSyncList(gameID, peer.ID, theirs)
		return false
	}
	if e.GiveSyncList == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, giveListTimeout)
	defer cancel()
	if err := e.GiveSyncList(ctx, peer, gameID, *mine); err != nil {
		if !errors.Is(err, context.Canceled) {
			e.Log("info", fmt.Sprintf("%s has not taken the files that shouldn't sync of %s yet: %v", peer.Name, gameID, err))
		}
		return false
	}
	return true
}
