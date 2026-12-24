package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/opensave/opensave/internal/p2p/syncengine"
)

// SyncSoon syncs a game whose save here has just changed with the devices that
// are online, in the background. The watcher asks for it when a game has saved.
// Whatever puts another save in place at someone's request (a snapshot, a
// branch, a copy from the cloud or a backup file) has to ask itself: the
// watcher passes over what OpenSave wrote (snapshot/owntouch_marks.go), and the
// others would hear of it at the next check, up to a minute later. A game set
// not to sync by itself is left alone.
func (d *Daemon) SyncSoon(gameID string) {
	d.P2P.GoSync(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(syncengine.Automatic(ctx), 10*time.Minute)
		defer cancel()
		if _, err := d.P2P.SyncGame(ctx, gameID); err != nil && !errors.Is(err, syncengine.ErrPaused) &&
			!errors.Is(err, syncengine.ErrHeld) && !errors.Is(err, syncengine.ErrAutoSyncOff) {
			d.Log.Log("info", fmt.Sprintf("post-snapshot sync for %s: %v", gameID, err))
		}
	})
}

// SwitchBranch switches a game to another branch at someone's request, from
// the window or the command line, and notes the branch it left, so that a
// peer still on that branch is asked to follow instead of being followed back
// by this device's next sync (syncengine/choices.go, GitHub #85). Following a
// peer's branch during a sync is not this: it goes through the sync engine.
func (d *Daemon) SwitchBranch(gameID, name string) error {
	from := ""
	if game, err := d.Store.GetGame(gameID); err == nil {
		from = game.ActiveBranch
	}
	if err := d.Snapshots.SwitchBranch(gameID, name); err != nil {
		return err
	}
	if from != name && d.P2P != nil && d.P2P.Sync != nil {
		d.P2P.Sync.NoteBranchSwitch(gameID, from)
		d.SyncSoon(gameID)
	}
	return nil
}
