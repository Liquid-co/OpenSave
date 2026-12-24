package daemon

import (
	"context"
	"fmt"

	"github.com/opensave/opensave/internal/store"
)

// A game's list of files that shouldn't sync is one for all the devices that
// sync it (store/sync_list.go, syncengine/synclist.go). Changed here, the
// others are told; changed on one of them, this device goes by it. Either way
// the game's history says so and names the device.

// SetSyncList changes which files of a game don't sync, here and on the
// devices it syncs with.
func (d *Daemon) SetSyncList(gameID, list string) error {
	changed, err := d.ChangeSyncList(gameID, list)
	if err != nil || !changed {
		return err
	}
	d.Log.Log("info", fmt.Sprintf("the files that shouldn't sync of %q were changed, on every device that syncs it", gameID))
	d.P2P.Sync.RecordActivity(store.ActivityEvent{GameID: gameID, Kind: store.ActivitySyncList})
	d.P2P.NotifySyncList(gameID)
	d.P2P.GoSync(func(ctx context.Context) { d.P2P.Sync.NoteHeldNow(ctx, gameID) })
	// A file that syncs again goes to the others now, and a question about one
	// that no longer does is over, here and there.
	d.SyncSoon(gameID)
	return nil
}

// ChangeSyncList is SetSyncList for a daemon that is not running: the other
// devices learn of it with the next sync.
func (d *Daemon) ChangeSyncList(gameID, list string) (changed bool, err error) {
	return d.replaceSyncList(gameID, func(now store.SyncList) (store.SyncList, bool) {
		return now.Changed(list), list != now.List
	})
}

// takeSyncList goes by the list of another device (syncengine.TakeSyncList).
func (d *Daemon) takeSyncList(gameID, peerID string, theirs store.SyncList) error {
	changed, err := d.replaceSyncList(gameID, func(now store.SyncList) (store.SyncList, bool) {
		return theirs, now.GivesWayTo(theirs)
	})
	if err != nil || !changed {
		return err
	}
	name, device := gameID, peerID
	if game, err := d.Store.GetGame(gameID); err == nil {
		name = game.Name
	}
	if peer, err := d.Store.GetPeer(peerID); err == nil {
		device = peer.Name
	}
	d.Log.Log("info", fmt.Sprintf("%s changed the files that shouldn't sync of %q, so they are the same here", device, name))
	d.P2P.Sync.RecordActivity(store.ActivityEvent{GameID: gameID, Kind: store.ActivitySyncList, Device: device})
	if d.OnGameChanged != nil {
		d.OnGameChanged(gameID)
	}
	d.P2P.GoSync(func(ctx context.Context) { d.P2P.Sync.NoteHeldNow(ctx, gameID) })
	d.SyncSoon(gameID)
	return nil
}

// replaceSyncList puts the list next makes of the one a game has in its place,
// if next says so, and reports whether other files sync now than before.
//
// What was agreed with the other devices is a hash of the save as the old list
// saw it, and can only be read with it (syncengine/formerrules.go), so the old
// one is kept. The last-snapshot hash is restated: a value that can never match
// again reads as a change nobody made (LastSnapshotHashUnder).
func (d *Daemon) replaceSyncList(gameID string, next func(now store.SyncList) (store.SyncList, bool)) (changed bool, err error) {
	// Again if it became another one meanwhile: two devices tell at once.
	for range 5 {
		now, err := d.Store.SyncListOf(gameID)
		if err != nil {
			return false, err
		}
		to, ok := next(now)
		if !ok {
			return false, nil
		}
		game, err := d.Store.GetGame(gameID)
		if err != nil {
			return false, err
		}
		game.SyncIgnore = now.List
		rules, hashWas, hash := d.IgnoreText(game), game.LastManifestHash, game.LastManifestHash
		if to.List != now.List {
			game.SyncIgnore = to.List
			hash = d.LastSnapshotHashUnder(game, rules)
		}
		if ok, err := d.Store.ReplaceSyncList(gameID, now, to, rules, hashWas, hash); err != nil {
			return false, err
		} else if ok {
			return to.List != now.List, nil
		}
	}
	return false, fmt.Errorf("the files that shouldn't sync of %s kept changing", gameID)
}
