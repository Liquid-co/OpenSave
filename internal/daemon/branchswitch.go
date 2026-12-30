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
// the window or the command line. The other devices follow, and none of them is
// followed back (syncengine/branches.go, GitHub #85).
func (d *Daemon) SwitchBranch(gameID, name string) error {
	switched, err := d.P2P.Sync.SwitchBranch(gameID, name)
	if switched {
		d.SyncSoon(gameID)
	}
	return err
}
