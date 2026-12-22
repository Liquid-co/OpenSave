package daemon

import (
	"context"
	"fmt"

	"github.com/opensave/opensave/internal/store"
)

// A game's "Sync automatically" switch is one for all the devices that sync it
// (store/autosync.go, syncengine/autosync.go). Turned here, the others are
// told; turned on one of them, this device follows. Either way the game's
// history says so and names the device: a switch that moves by itself should
// not leave anyone wondering.

// SetAutoSync turns a game's automatic syncing on or off, here and on the
// devices it syncs with.
func (d *Daemon) SetAutoSync(gameID string, on bool) error {
	if err := d.Store.SetAutoSync(gameID, on); err != nil {
		return err
	}
	d.Log.Log("info", fmt.Sprintf("automatic sync turned %s for %q, on every device that syncs it", onOff(on), gameID))
	d.P2P.Sync.RecordActivity(store.ActivityEvent{GameID: gameID, Kind: autoSyncKind(on)})
	d.P2P.NotifyAutoSync(gameID)
	return nil
}

func autoSyncKind(on bool) string {
	if on {
		return store.ActivityAutoSyncOn
	}
	return store.ActivityAutoSyncOff
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// autoSyncTaken runs when the switch was turned on another device and this one
// has followed. That device may be waiting for an answer, so what takes time
// is left to the background.
func (d *Daemon) autoSyncTaken(gameID, peerID string, on bool) {
	name, device := gameID, peerID
	if game, err := d.Store.GetGame(gameID); err == nil {
		name = game.Name
	}
	if peer, err := d.Store.GetPeer(peerID); err == nil {
		device = peer.Name
	}
	d.Log.Log("info", fmt.Sprintf("%s turned automatic sync %s for %q, so it is %s here too", device, onOff(on), name, onOff(on)))
	d.P2P.Sync.RecordActivity(store.ActivityEvent{GameID: gameID, Kind: autoSyncKind(on), Device: device})
	if d.OnGameChanged != nil {
		d.OnGameChanged(gameID)
	}
	// Its save is watched for changes only while it syncs by itself.
	d.P2P.GoSync(func(context.Context) { d.ResyncWatchers() })
}
