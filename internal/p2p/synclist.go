package p2p

// The list of files that shouldn't sync, passed between the devices that sync
// a game.
//
// It is one for all of them (store/sync_list.go). A change made here is told
// to every paired device at once, and comes with every answer about the game's
// files, which is how a device that was away learns of it
// (syncengine/synclist.go). A list can be long, and the address of a request
// ends up in logs, so it only ever goes in a body. A version from before that
// answers the notice with "not found", ignores the rest, and keeps its own
// list, as all did.

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/store"
)

const syncListRoute = "/sync-list"

// syncListNotice is a game's list as the device that sends it has it.
type syncListNotice struct {
	GameID string  `json:"gameId"`
	List   *string `json:"list"`
	At     int64   `json:"at"` // store.SyncList.At
}

func syncListBody(gameID string, now store.SyncList) map[string]any {
	return map[string]any{"gameId": gameID, "list": now.List, "at": now.At}
}

// NotifySyncList tells every paired device a game's list as it is here.
func (e *Engine) NotifySyncList(gameID string) {
	if now := e.Sync.SyncListOf(gameID); now != nil {
		e.notifyPeers(syncListRoute, syncListBody(gameID, *now))
	}
}

// giveSyncList tells one device, and waits until it has taken it.
func (e *Engine) giveSyncList(ctx context.Context, peer syncengine.Peer, gameID string, now store.SyncList) error {
	if peer.Wan() {
		_, err := e.Wan.Request(ctx, peer.ID, syncListRoute, http.MethodPost, syncListBody(gameID, now))
		return err
	}
	return (&lanTransport{engine: e}).postJSON(ctx, peer, peerURL(peer, syncListRoute), syncListBody(gameID, now), nil)
}

func (e *Engine) handlePeerSyncList(w http.ResponseWriter, r *http.Request) {
	if lanPeerID(r) == "" {
		jsonError(w, http.StatusUnauthorized, "Unauthorized: Requesting peer is not paired.")
		return
	}
	var said syncListNotice
	r.Body = http.MaxBytesReader(w, r.Body, 7*store.MaxSyncList) // each byte of it can take six in JSON
	if err := json.NewDecoder(r.Body).Decode(&said); err != nil || said.GameID == "" || said.List == nil {
		jsonError(w, http.StatusBadRequest, "gameId and list are required")
		return
	}
	e.applyPeerSyncList(lanPeerID(r), said)
	jsonOK(w, map[string]any{"success": true})
}

// applyPeerSyncList goes by a paired device's list, for the game this device
// knows under that id or tracks as the same one.
func (e *Engine) applyPeerSyncList(peerID string, said syncListNotice) {
	game, err := e.trackedGameForPeer(said.GameID)
	if err != nil {
		return // not tracked here
	}
	e.Sync.TakeSyncList(game.ID, peerID, &store.SyncList{List: *said.List, At: said.At})
}
