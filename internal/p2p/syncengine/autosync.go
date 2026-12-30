package syncengine

import (
	"context"
	"errors"
	"fmt"

	"github.com/opensave/opensave/internal/store"
)

// A game's "Sync automatically" switch is shared by the devices that sync it
// (store/autosync.go). Every request for a game's files says how the asking
// device has it, and the answer how the other one does once it has read that,
// so the two agree from then on: a device that was off, or out of reach, when
// the switch was changed learns of it the first time they talk.
//
// Off, the game syncs only when somebody asks for it. An automatic sync that
// learns of it on the way ends there, before any save moves.

// automaticKey marks a context whose syncs nobody asked for.
type automaticKey struct{}

// Automatic marks the syncs run with ctx as OpenSave's own: a save that
// changed, a device that came online, the regular check. Any other sync is one
// somebody asked for — on this device, or on the one that had this device
// fetch its save — and runs whatever the game's switch says.
func Automatic(ctx context.Context) context.Context {
	return context.WithValue(ctx, automaticKey{}, true)
}

// IsAutomatic reports whether ctx is one of those.
func IsAutomatic(ctx context.Context) bool {
	is, _ := ctx.Value(automaticKey{}).(bool)
	return is
}

// ErrAutoSyncOff is an automatic sync of a game that is set not to sync by
// itself. Not a failure: it is what the switch is for.
var ErrAutoSyncOff = errors.New("this game is set not to sync automatically")

// AutoSyncOf is a game's switch as this device has it, to tell another one;
// nil if the game cannot be read.
func (e *Engine) AutoSyncOf(gameID string) *store.AutoSync {
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return nil
	}
	return &store.AutoSync{On: game.AutoSync, At: game.AutoSyncAt}
}

// TakeAutoSync follows another device's switch for the game where that was
// chosen later than this one's. nil is a device that did not say: one on a
// version that keeps the switch to itself.
//
// peerID is empty for a request that nobody proved to be a paired device's:
// anything on this computer can make one, a page in a browser included.
func (e *Engine) TakeAutoSync(gameID, peerID string, theirs *store.AutoSync) {
	if theirs == nil || peerID == "" {
		return
	}
	changed, err := e.Store.TakeAutoSync(gameID, *theirs)
	if err != nil {
		e.Log("warn", fmt.Sprintf("could not follow whether %s syncs automatically: %v", gameID, err))
		return
	}
	if changed && e.OnAutoSyncTaken != nil {
		e.OnAutoSyncTaken(gameID, peerID, theirs.On)
	}
}

// syncsAutomatically reports whether a game syncs by itself. One that cannot
// be read is left to the sync, which says what is wrong with it.
func (e *Engine) syncsAutomatically(gameID string) bool {
	game, err := e.Store.GetGame(gameID)
	return err != nil || game.AutoSync
}
