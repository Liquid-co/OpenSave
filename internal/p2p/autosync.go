package p2p

// "Sync automatically", passed between the devices that sync a game.
//
// The switch is one for all of them (store/autosync.go). A choice made here is
// told to every paired device at once, and with every request for the game's
// files and every answer to one, which is how a device that was away learns of
// it (syncengine/autosync.go). A version from before that has neither: it
// answers the notice with "not found", ignores the rest, and keeps its own
// switch, as all did.

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/opensave/opensave/internal/store"
)

const autoSyncRoute = "/auto-sync"

// autoSyncNotice says that a game's switch was turned on or off on the device
// that sends it.
type autoSyncNotice struct {
	GameID string `json:"gameId"`
	On     *bool  `json:"on"`
	At     int64  `json:"at"` // store.AutoSync.At
}

// NotifyAutoSync tells every paired device how a game's switch is here.
func (e *Engine) NotifyAutoSync(gameID string) {
	now := e.Sync.AutoSyncOf(gameID)
	if now == nil {
		return
	}
	e.notifyPeers(autoSyncRoute, map[string]any{"gameId": gameID, "on": now.On, "at": now.At})
}

func (e *Engine) handlePeerAutoSync(w http.ResponseWriter, r *http.Request) {
	if lanPeerID(r) == "" {
		jsonError(w, http.StatusUnauthorized, "Unauthorized: Requesting peer is not paired.")
		return
	}
	var body autoSyncNotice
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.GameID == "" || body.On == nil {
		jsonError(w, http.StatusBadRequest, "gameId and on are required")
		return
	}
	e.applyPeerAutoSync(lanPeerID(r), body)
	jsonOK(w, map[string]any{"success": true})
}

// applyPeerAutoSync follows a paired device's notice, for the game this device
// knows under that id or tracks as the same one.
func (e *Engine) applyPeerAutoSync(peerID string, said autoSyncNotice) {
	game, err := e.trackedGameForPeer(said.GameID)
	if err != nil {
		return // not tracked here
	}
	e.Sync.TakeAutoSync(game.ID, peerID, &store.AutoSync{On: *said.On, At: said.At})
}

// autoSyncToQuery and autoSyncFromQuery carry the switch in a manifest
// request's address, as the rest of a request on the LAN is.
func autoSyncToQuery(q url.Values, s *store.AutoSync) {
	if s == nil {
		return
	}
	q.Set("autoSync", strconv.FormatBool(s.On))
	q.Set("autoSyncAt", strconv.FormatInt(s.At, 10))
}

func autoSyncFromQuery(q url.Values) *store.AutoSync {
	on, err := strconv.ParseBool(q.Get("autoSync"))
	if err != nil {
		return nil
	}
	at, err := strconv.ParseInt(q.Get("autoSyncAt"), 10, 64)
	if err != nil {
		return nil
	}
	return &store.AutoSync{On: on, At: at}
}
