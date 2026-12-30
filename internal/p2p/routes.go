package p2p

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/e2ee"
	"github.com/opensave/opensave/internal/logging"
	"github.com/opensave/opensave/internal/owntouch"
	"github.com/opensave/opensave/internal/p2p/pairing"
	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/switchtitle"
	"github.com/opensave/opensave/internal/version"
)

// RegisterRoutes mounts the peer-to-peer protocol under /api/p2p on the
// daemon's router. Unlike the dashboard routes (localhost-only), these are
// reachable from the LAN but guarded by requirePairedPeer.
func (e *Engine) RegisterRoutes(r chi.Router) {
	r.Get("/api/p2p/ping", e.handlePing)
	r.Post("/api/p2p/handshake", e.handleHandshake)
	r.Post("/api/p2p/handshake-check", e.handleHandshakeCheck)
	r.Post("/api/p2p/approve-confirm", e.handleApproveConfirm)

	r.Group(func(r chi.Router) {
		r.Use(e.requirePairedPeer)
		r.Post("/api/p2p/unpair", e.handleUnpair)
		r.Post("/api/p2p/untrack", e.handlePeerUntrack)
		r.Post("/api/p2p/retrack", e.handlePeerRetrack)
		r.Post("/api/p2p"+autoSyncRoute, e.handlePeerAutoSync)
		r.Post("/api/p2p"+syncListRoute, e.handlePeerSyncList)
		r.Get("/api/p2p/games", e.handlePeerGameList)
		r.Post("/api/p2p/play-sessions", e.handlePlaySessions)
		r.Post("/api/p2p/sync-event/{gameId}", e.handleSyncEvent)
		r.Get("/api/p2p/app-binary", e.handleAppBinary)
		r.Post("/api/p2p/look", e.handleLook)

		// What moves save data, or starts a sync: refused while paused.
		r.Group(func(r chi.Router) {
			r.Use(e.refuseWhilePaused)
			r.Get("/api/p2p/manifest/{gameId}", e.handleManifest)
			r.Post("/api/p2p/blocks/{gameId}", e.handleBlocks)
			r.Post("/api/p2p/delete-file/{gameId}", e.handleDeleteFile)
			r.Get("/api/sync/trigger/{gameId}", e.handleSyncTrigger)
		})
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	if host == "::1" {
		return "127.0.0.1"
	}
	return host
}

// unsignedRefusal is what a paired device is told when its request was not
// signed with the pairing's key, over the network or the relay.
const unsignedRefusal = "Unauthorized: this request was not signed with the key from pairing. " +
	"Update both devices to OpenSave 2.4.1 or later; if they were paired over the internet before 2.4.0, unpair and pair them again."

// requirePairedPeer allows localhost (dashboard/CLI) plus IPs matching a
// paired peer. A valid request from a paired peer also refreshes its
// online status, and a peer coming back online triggers a full auto-sync
// (matching the JS guard's side effects).
func (e *Engine) requirePairedPeer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if isLoopbackIP(ip) {
			// The dashboard and the CLI, which do not sign — and, on one
			// machine, another device's daemon, which does: a second install
			// for testing, or every device in the e2e suite. That one is still
			// told apart, so a handler that needs to know which device asked
			// (lanPeerID) can, as it could over the network. A signature that
			// fails is not refused here, as nothing on loopback ever was; it
			// just identifies nobody.
			if id, _, ok := e.verifyLANRequest(r); ok && id != "" {
				r = r.WithContext(context.WithValue(r.Context(), lanPeerKey{}, id))
			}
			next.ServeHTTP(w, r)
			return
		}

		// Proof of key first, source address only as a fallback.
		//
		// An address is not an identity on a network somebody else can join:
		// it can be taken by ARP spoofing, and it is handed out again when a
		// DHCP lease expires. A device that proves it holds the key pinned at
		// pairing has said something an address cannot.
		provenID, _, authOK := e.verifyLANRequest(r)
		if !authOK {
			jsonError(w, http.StatusUnauthorized, "Unauthorized: Request failed authentication.")
			return
		}

		peers, err := e.Store.ListPeers()
		if err != nil {
			jsonError(w, http.StatusInternalServerError, "peer lookup failed")
			return
		}
		var matched *store.Peer
		for i := range peers {
			if provenID != "" {
				if peers[i].ID == provenID {
					matched = &peers[i]
					break
				}
				continue
			}
			if peers[i].Address == ip {
				matched = &peers[i]
				break
			}
		}
		if matched == nil {
			e.Log("warn", "blocked unauthorized P2P request from unpaired IP "+ip)
			jsonError(w, http.StatusUnauthorized, "Unauthorized: Requesting peer is not paired.")
			return
		}
		// Unsigned, the request has only its source address to say who sent
		// it, and an address on a shared network can be taken. So nothing
		// that reads or writes saves is served on it (CVE-2026-103398) —
		// only unpairing, which gives nothing away and is how a pairing too
		// old to sign is cleared up.
		if provenID == "" && matched.AuthVerifiedMs == 0 && r.URL.Path != "/api/p2p/unpair" {
			e.Log("warn", fmt.Sprintf(
				"refused an unsigned request from %q: it was not signed with the key from pairing. "+
					"If it runs a version before 2.4.0, update it; if they were paired long ago, unpair and pair the two again.",
				matched.Name))
			jsonError(w, http.StatusUnauthorized, unsignedRefusal)
			return
		}
		// A peer that has proved itself before must keep doing so, or an
		// attacker simply omits the headers and falls back to the address
		// check this exists to replace.
		if provenID == "" && matched.AuthVerifiedMs > 0 {
			// The honest reading of this state is usually not an attack: it is
			// the same device on an older build after a downgrade or a
			// reinstall from a backup. Saying so, and saying how to recover,
			// costs nothing an attacker gains from — they already know
			// whether their forgery worked — and saves the one person who
			// would otherwise see syncing stop with no idea why.
			e.Log("warn", fmt.Sprintf(
				"refused an unsigned request from %q, which has authenticated before. "+
					"If that device was downgraded or reinstalled, unpair and pair the two again.",
				matched.Name))
			jsonError(w, http.StatusUnauthorized,
				"Unauthorized: this device has authenticated before and this request was not signed. "+
					"If it was downgraded or reinstalled, unpair and pair the two devices again.")
			return
		}

		// Throttled online-status refresh (10s), with auto-sync on
		// offline->online transition.
		//
		// Decided under onlineMu, on the peer as it is stored now rather than
		// as the list above read it. A device coming back sends several
		// requests at once; each read "offline" before any had written
		// "online", so each started a sync of every game — twenty in a second
		// for one device (GitHub #15). The lock is taken only when the list
		// says an update is due, so the ordinary request does not wait on it.
		const lastSeenLimit = 10_000
		now := time.Now().UnixMilli()
		if matched.Status != "online" || now-matched.LastSeenMs > lastSeenLimit {
			e.onlineMu.Lock()
			wasOffline := false
			if current, err := e.Store.GetPeer(matched.ID); err == nil &&
				(current.Status != "online" || now-current.LastSeenMs > lastSeenLimit) {
				wasOffline = current.Status != "online"
				current.Status = "online"
				current.LastSeenMs = now
				_ = e.Store.UpdatePeer(current)
			}
			e.onlineMu.Unlock()
			if wasOffline {
				e.Log("info", fmt.Sprintf("peer %q connected; triggering auto-sync for all games", matched.Name))
				e.GoSync(func(ctx context.Context) { e.SyncAllGames(ctx) })
				e.notifyPeerUpdate()
			}
		}
		// The identity this request was matched to — proven where the peer
		// signs, address-matched where it cannot yet. Handlers that act on a
		// peer's behalf act on this, never on an ID in the body.
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), lanPeerKey{}, matched.ID)))
	})
}

func isLoopbackIP(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (e *Engine) handlePing(w http.ResponseWriter, r *http.Request) {
	settings, err := e.Store.GetSettings()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	from := r.URL.Query().Get("from")
	paired := true
	if from != "" {
		_, err := e.Store.GetPeer(from)
		paired = err == nil
		if !paired {
			// A device checks on the devices it believes it is paired with.
			// One this device unpaired, still checking, missed its goodbye.
			e.remindUnpaired(from, clientIP(r))
		}
	}
	jsonOK(w, map[string]any{
		"status":     "ok",
		"paired":     paired,
		"deviceName": settings.DeviceName,
		"deviceType": settings.DeviceType,
		// No game list. This route answers ANY caller — it sits outside the
		// paired-peer group on purpose, so a device can be probed before
		// pairing — and it used to hand every caller the full tracked
		// library. Neither caller read it. See wanclient.go for the same
		// removal from relay presence.
		"appVersion":  version.Version,
		"buildTimeMs": version.BuildTimeMs(),
	})
}

func (e *Engine) handleHandshake(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PeerID     string `json:"peerId"`
		DeviceName string `json:"deviceName"`
		DeviceType string `json:"deviceType"`
		Port       int    `json:"port"`
		PublicKey  string `json:"publicKey"`
		// CheckCommit is the asking device's commitment to its nonce, sent
		// by a version that shows the four-digit check (pairing/check.go).
		CheckCommit string `json:"checkCommit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.PeerID == "" {
		jsonError(w, http.StatusBadRequest, "peerId is required")
		return
	}

	req := pairing.IncomingRequest{
		PeerID:     body.PeerID,
		DeviceName: body.DeviceName,
		DeviceType: orDefault(body.DeviceType, "desktop"),
		Address:    clientIP(r),
		Port:       body.Port,
		PublicKey:  body.PublicKey,
	}
	reply := map[string]any{"status": "pending", "message": "Pairing request received. Waiting for host approval."}
	// Our key goes back so the asking device can pin it and check the
	// approve-confirm carries the same one. It is a public key; anyone we
	// pair with gets it anyway.
	if id, err := e.Store.DeviceIdentity(); err == nil {
		own := e2ee.EncodeKey(id.Public)
		reply["publicKey"] = own
		if body.CheckCommit != "" && body.PublicKey != "" {
			if nonce, err := pairing.NewNonce(); err == nil {
				req.Checks, req.Commit, req.Nonce, req.OwnKey = true, body.CheckCommit, nonce, own
				reply["checkNonce"] = nonce
			}
		}
	}
	e.Pairing.RecordIncoming(req)
	e.Log("info", fmt.Sprintf("pairing request from %q (%s) — awaiting approval", body.DeviceName, clientIP(r)))
	e.notifyPeerUpdate()

	jsonOK(w, reply)
}

// handleHandshakeCheck takes the asking device's nonce, sent once it has our
// answer, and works out the four digits the pairing banner shows.
func (e *Engine) handleHandshakeCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PeerID string `json:"peerId"`
		Nonce  string `json:"nonce"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.PeerID == "" {
		jsonError(w, http.StatusBadRequest, "peerId is required")
		return
	}
	if _, ok := e.Pairing.Reveal(body.PeerID, clientIP(r), body.Nonce); !ok {
		e.Log("warn", fmt.Sprintf("refused a pairing check from %s (peer %s): it does not match the handshake", clientIP(r), body.PeerID))
		jsonError(w, http.StatusBadRequest, "No matching pairing request.")
		return
	}
	e.notifyPeerUpdate()
	jsonOK(w, map[string]any{"status": "ok"})
}

func (e *Engine) handleApproveConfirm(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PeerID     string `json:"peerId"`
		DeviceName string `json:"deviceName"`
		DeviceType string `json:"deviceType"`
		Port       int    `json:"port"`
		PublicKey  string `json:"publicKey"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.PeerID == "" {
		jsonError(w, http.StatusBadRequest, "peerId is required")
		return
	}
	ip := clientIP(r)

	existing, err := e.Store.GetPeer(body.PeerID)
	alreadyPaired := err == nil

	// The device we asked answered our handshake with a key, and the code
	// the user compared came from it. A confirm with another key is not
	// from the device they checked.
	if e.Pairing.KeyMismatch(body.PeerID, ip, body.Port, body.PublicKey) {
		e.Log("warn", fmt.Sprintf("refused a pairing confirmation from %s (peer %s): its key is not the one it answered our request with", ip, body.PeerID))
		jsonError(w, http.StatusBadRequest, "Pairing confirmation rejected: the key does not match the handshake.")
		return
	}

	if !e.Pairing.ValidateConfirm(body.PeerID, ip, body.Port, false) {
		if !alreadyPaired {
			e.Log("warn", fmt.Sprintf("blocked unsolicited approve-confirm from %s (peer %s)", ip, body.PeerID))
			jsonError(w, http.StatusBadRequest, "Pairing confirmation rejected: no matching handshake initiated.")
			return
		}
		status, msg := e.reconfirmWithoutHandshake(existing, body.PublicKey, ip)
		if status != http.StatusOK {
			jsonError(w, status, msg)
			return
		}
		jsonOK(w, map[string]any{"success": true, "message": msg})
		return
	}

	// Consume any pending incoming record from a simultaneous initiation.
	e.Pairing.TakeIncoming(body.PeerID)

	if err := e.Store.UpsertPeer(store.Peer{
		ID: body.PeerID, Name: body.DeviceName, DeviceType: orDefault(body.DeviceType, "desktop"),
		Address: ip, Port: body.Port, Status: "online", LastSeenMs: time.Now().UnixMilli(),
	}); err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Pinned after the peer row exists, and separately from it: writing a key
	// through UpsertPeer would mean every later status update carried one too,
	// and the ones that do not know about keys would blank it.
	if body.PublicKey != "" {
		if err := e.Store.SetPeerPublicKey(body.PeerID, body.PublicKey); err != nil {
			e.Log("warn", fmt.Sprintf("could not pin %q's encryption key, so syncs with it stay unencrypted: %v", body.DeviceName, err))
		}
	}

	// Same machine, fresh identity (reinstall/reset) — drop the ghost entry.
	if removed, _ := e.Store.PrunePeersAtAddress(ip, body.Port, body.PeerID); len(removed) > 0 {
		e.Log("info", fmt.Sprintf("removed stale pairing %v — same device re-paired with a new identity", removed))
	}

	e.Log("success", fmt.Sprintf("pairing confirmed with %q (%s:%d)", body.DeviceName, ip, body.Port))
	e.notifyPeerUpdate()
	jsonOK(w, map[string]any{"success": true, "message": "Pairing confirmed."})
}

func (e *Engine) handleUnpair(w http.ResponseWriter, r *http.Request) {
	// The sender is unpairing itself. Which peer that is comes from the
	// middleware's match, not from the body — a signed request from one
	// paired device could otherwise unpair a different one by naming it.
	// The body's peerId is still read for a loopback caller (the dashboard
	// and CLI), which the middleware lets through without matching a peer.
	peerID := lanPeerID(r)
	if peerID == "" {
		var body struct {
			PeerID string `json:"peerId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.PeerID == "" {
			jsonError(w, http.StatusBadRequest, "peerId is required")
			return
		}
		peerID = body.PeerID
	}
	_ = e.Store.UnpairPeer(peerID)
	e.notifyPeerUpdate()
	jsonOK(w, map[string]any{"success": true})
}

// PeerGame is one entry in the list a device offers a paired peer so the
// user can link two differently-named copies of the same game together.
type PeerGame struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	SavePath string `json:"savePath"`
	AppID    string `json:"appId,omitempty"`
}

// PeerGameList returns the games tracked here, for a paired peer to show in
// its "link a game" picker.
//
// Deliberately not folded into the games map carried by ping and hello:
// that goes out every few seconds to every peer, and names and save paths
// would put a device's whole library on the wire continuously to say
// nothing that changes. This is asked for once, when a human opens the
// picker.
func (e *Engine) PeerGameList() []PeerGame {
	games, err := e.Store.ListGames()
	if err != nil {
		return []PeerGame{}
	}
	out := make([]PeerGame, 0, len(games))
	for _, g := range games {
		out = append(out, PeerGame{ID: g.ID, Name: g.Name, SavePath: g.SavePath, AppID: g.AppID})
	}
	return out
}

func (e *Engine) handlePeerGameList(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, e.PeerGameList())
}

// FetchPeerGames asks a paired peer what it is tracking, over whichever
// transport that peer is currently reachable on.
func (e *Engine) FetchPeerGames(ctx context.Context, peerID string) ([]PeerGame, error) {
	peer, err := e.Store.GetPeer(peerID)
	if err != nil {
		return nil, fmt.Errorf("peer not found: %w", err)
	}

	if peer.Address == "relay" {
		if e.Wan == nil {
			return nil, fmt.Errorf("no relay connection")
		}
		raw, err := e.Wan.Request(ctx, peerID, "/games", "GET", nil)
		if err != nil {
			return nil, err
		}
		var out []PeerGame
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, fmt.Errorf("peer sent an unreadable game list: %w", err)
		}
		return out, nil
	}

	settings, err := e.Store.GetSettings()
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	u := fmt.Sprintf("http://%s:%d/api/p2p/games?from=%s",
		peer.Address, peer.Port, url.QueryEscape(settings.NodeID))
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := lanClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("peer returned %d", resp.StatusCode)
	}
	var out []PeerGame
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("peer sent an unreadable game list: %w", err)
	}
	return out, nil
}

// handlePeerUntrack / handlePeerRetrack mirror a paired peer's game op.
func (e *Engine) handlePeerUntrack(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GameID string `json:"gameId"`
		At     int64  `json:"at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.GameID == "" {
		jsonError(w, http.StatusBadRequest, "gameId is required")
		return
	}
	e.applyPeerUntrack(body.GameID, body.At)
	jsonOK(w, map[string]any{"success": true})
}

func (e *Engine) handlePeerRetrack(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GameID string `json:"gameId"`
		At     int64  `json:"at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.GameID == "" {
		jsonError(w, http.StatusBadRequest, "gameId is required")
		return
	}
	e.applyPeerRetrack(body.GameID, body.At)
	jsonOK(w, map[string]any{"success": true})
}

// manifestGameQuery is what a peer's manifest request tells us about the
// game, used for auto-tracking and cover backfill.
type manifestGameQuery struct {
	Name     string
	SavePath string
	AppID    string
	CoverURL string
	IsFile   bool
	// Held asks whether this device has held the asker's save (syncengine/heldstate.go).
	Held string
	// NewFolders is syncengine.ManifestQuery.NewFolders.
	NewFolders []string
	// AutoSync is syncengine.ManifestQuery.AutoSync, nil from a version that
	// does not send it.
	AutoSync *store.AutoSync
}

func manifestQueryFromURL(q url.Values) manifestGameQuery {
	return manifestGameQuery{
		Name:     q.Get("name"),
		SavePath: q.Get("savePath"),
		AppID:    q.Get("appId"),
		CoverURL: q.Get("coverUrl"),
		IsFile:   q.Get("isFile") == "true",
		Held:     q.Get("held"),

		NewFolders: q["newFolder"],
		AutoSync:   autoSyncFromQuery(q),
	}
}

// backfillCover fills in cover art (and App ID) on a game already tracked
// here from what the peer sent — e.g. a game tracked manually without an App
// ID. Returns the (possibly updated) game.
func (e *Engine) backfillCover(game store.Game, q manifestGameQuery) store.Game {
	if game.CoverURL == "" && q.CoverURL != "" {
		game.CoverURL = q.CoverURL
		if game.AppID == "" {
			game.AppID = q.AppID
		}
		if err := e.Store.UpdateGame(game); err == nil {
			e.notifyGamesUpdate()
		}
	}
	return game
}

// ensureManifestGame returns the tracked game for a peer's manifest
// request — resolving it to an existing local game by alias or App ID,
// auto-tracking it (translated save path, carrying the peer's cover art)
// when still unknown, and backfilling missing cover art on known games.
// Shared by the LAN route and the WAN relay handler so both paths behave
// identically.
// peerID identifies the device asking. It is only needed when this device is
// set to ask before tracking, to record who is waiting; empty is tolerated
// (an unidentified caller simply produces an offer with no named device).
// chooser is the device a signature proved made the request, or "": the only
// one whose naming of a folder may be trusted (Devices, migration 0044).
func (e *Engine) ensureManifestGame(gameID string, q manifestGameQuery, peerID, chooser string) (store.Game, error) {
	if game, err := e.Store.GetGame(gameID); err == nil {
		return e.backfillCover(game, q), nil
	}

	// Not tracked under this exact id. Before creating anything, try to
	// resolve the peer's game to one already tracked here — this is what lets
	// the same title sync across devices when it was tracked under different
	// names (e.g. a Steam title vs. a portable/cracked folder name):
	//   1. an explicit user link (alias), then
	//   2. a shared Steam App ID, but only if the user enabled it (off by
	//      default so a cracked and a legit copy never merge unexpectedly).
	if canonical, ok := e.Store.ResolveGameAlias(gameID); ok {
		if game, err := e.Store.GetGame(canonical); err == nil {
			return e.backfillCover(game, q), nil
		}
	}
	// A Switch game's title id next: it is the same game whatever id each
	// device tracks it under (switchmatch.go).
	if game, ok := e.matchSwitchTitle(gameID, q.SavePath); ok {
		return e.backfillCover(game, q), nil
	}

	settings, sErr := e.Store.GetSettings()
	if sErr != nil {
		return store.Game{}, sErr
	}
	if settings.MatchByAppID && q.AppID != "" {
		game, err := e.Store.FindGameByAppID(q.AppID)
		switch {
		case err == nil:
			// Remember the match as an explicit alias. Only manifest requests
			// carry an App ID; everything else the peer sends — above all the
			// reverse-pull trigger, which arrives as a bare peer-side game id
			// — has nothing to match on. Without recording it, a push from the
			// peer couldn't be resolved locally and the two devices only
			// converged on the next periodic reconcile, up to a minute later.
			if err := e.Store.AddGameAlias(gameID, game.ID); err != nil {
				e.Log("warn", fmt.Sprintf("could not record App-ID match %s -> %s: %v", gameID, game.ID, err))
			} else {
				e.Log("info", fmt.Sprintf("matched peer's %q to local %q by App ID %s", gameID, game.ID, q.AppID))
			}
			return e.backfillCover(game, q), nil
		case errors.Is(err, store.ErrAmbiguousAppID):
			// Several local games share this App ID (e.g. the same title
			// tracked at more than one save location). Guessing could drop a
			// peer's saves into the wrong folder, so say so and let the user
			// link the right pair explicitly.
			e.Log("warn", fmt.Sprintf(
				"%q (app id %s) matches more than one tracked game here — link the correct one from its Manage tab to sync it",
				q.Name, q.AppID))
		}
	}

	if q.Name == "" || q.SavePath == "" {
		return store.Game{}, fmt.Errorf("Game not found.")
	}
	// The user deliberately untracked this game here — do NOT auto-recreate
	// it just because a peer that still tracks it asked for its manifest.
	// Re-tracking it explicitly clears the tombstone.
	if e.Store.IsUntracked(gameID) {
		return store.Game{}, fmt.Errorf("Game not found.")
	}
	// Ask before guessing, when the user has chosen that.
	//
	// Everything above still runs first: an exact id match, a user's explicit
	// link, and App-ID matching all resolve to a real game without ever
	// consulting the peer's path. This only governs what happens when nothing
	// matched and the alternative is to invent a folder.
	//
	// The offer is recorded rather than a game being created, and the peer is
	// told plainly that this device is waiting. Saying "not found" here would
	// be a lie the other device cannot see past: it reports the same thing for
	// a game deliberately untracked, so the user would be told nothing is
	// wrong while their save quietly stopped syncing.
	if settings.ShouldAskBeforeTracking() {
		return e.offerGame(gameID, peerID, q)
	}

	rules := make([]delta.TranslationRule, len(settings.PathTranslations))
	for i, tr := range settings.PathTranslations {
		rules[i] = delta.TranslationRule{FromPattern: tr.FromPattern, ToPattern: tr.ToPattern}
	}
	localPath := delta.TranslatePathToLocal(q.SavePath, rules)
	// A Switch save goes where this device's emulator keeps that game — not
	// under the other install's profile id, which no emulator here has.
	if titleID := switchtitle.FromSavePath(q.SavePath); titleID != "" && e.SwitchSaveFolder != nil {
		localPath = e.SwitchSaveFolder(titleID, localPath)
	}

	// Never auto-track at a profile/system-level folder: syncing it would
	// hash the user's whole profile. Send the requester a clear reason
	// instead of a mysterious walk error.
	if reason := delta.DangerousSyncRoot(localPath); reason != "" {
		return store.Game{}, fmt.Errorf("cannot auto-track %q at %s: %s — set the game's save path on this device manually", q.Name, logging.Quote(localPath), reason)
	}

	// The other device names the folder; only this one decides what may be
	// tracked. A save path in a manifest request is the peer's say, and a
	// paired device — or anyone posing as one — could name any folder this
	// user can read: ~/.ssh, a browser profile, another app's settings. Once
	// tracked, its files were served to the peer and the peer's written into
	// it (CVE-2026-103398). The old guard above refuses only whole profiles,
	// drives and system folders.
	//
	// So a game arriving from a peer is tracked by itself only where this
	// device can vouch for the folder as that game's save: one its scan
	// noted, an emulator's save folder here, or where the save catalogue or
	// Steam says the game keeps its saves on this device. Anywhere else it is
	// offered, and the user picks the folder on this device — unless the
	// user has let that device choose folders (Devices), as for their own.
	//
	// And never at a folder holding programs, whatever vouches for it, a
	// device trusted to choose folders included: a save that sits beside a
	// game's executable makes a scan note that folder, and a peer's files
	// must not be written among the game's own.
	holdsPrograms := delta.HoldsPrograms(localPath)
	known := !holdsPrograms && e.KnownSaveLocation != nil && e.KnownSaveLocation(q.Name, q.AppID, localPath)
	if !known && !holdsPrograms && e.Store.PeerChoosesFolders(chooser) {
		known = true
		e.Log("info", fmt.Sprintf("tracking %q at %s, the folder a device you let choose folders named", q.Name, logging.Quote(localPath)))
	}
	if !known {
		// Said once, when the offer is new: the other device asks again at
		// every sync, every few seconds, for as long as the offer stands.
		if !e.alreadyOffered(gameID, peerID) {
			e.Log("warn", fmt.Sprintf(
				"a paired device asked to sync %q at %s, which this device does not know as a save folder — "+
					"it is offered in the app instead, for you to place", q.Name, logging.Quote(localPath)))
		}
		return e.offerGame(gameID, peerID, q)
	}

	game := store.Game{
		ID: gameID, Name: q.Name, SavePath: localPath, ActiveBranch: "main",
		AutoSync: true,
		// Carry the cover art from the requesting peer so the game
		// doesn't show as a blank tile on this device.
		AppID:    q.AppID,
		CoverURL: q.CoverURL,
	}
	// The alias check above and this insert are not one step, and linking is
	// a separate write that can land between them — leaving the peer's game
	// tracked twice, once under its own id and once as the entry it was just
	// linked to. Re-check and insert together so whichever happens first wins.
	canonicalID, err := e.Store.CreateGameUnlessAliased(game)
	if err != nil {
		return store.Game{}, fmt.Errorf("auto-track failed: %w", err)
	}
	if canonicalID != game.ID {
		// It was linked while we were deciding; use the game it points at.
		if linked, lErr := e.Store.GetGame(canonicalID); lErr == nil {
			return e.backfillCover(linked, q), nil
		}
	}
	if q.IsFile {
		_ = os.MkdirAll(filepath.Dir(localPath), 0o777)
	} else {
		_ = os.MkdirAll(localPath, 0o777)
	}
	e.Log("info", fmt.Sprintf("auto-tracked %q at %s from peer manifest request", q.Name, logging.Quote(localPath)))
	// Offered before, while its folder was not yet known here: it is tracked
	// now, so the offer is answered.
	if err := e.Store.ClearOfferedGame(game.ID); err != nil {
		e.Log("warn", fmt.Sprintf("could not clear the offer for %q: %v", q.Name, err))
	}
	if e.OnAutoTracked != nil {
		e.OnAutoTracked(game)
	}
	e.notifyGamesUpdate()
	return game, nil
}

// offerGame records a game a peer syncs as offered, for the user to place on
// this device, and tells the peer this device is waiting rather than that the
// game does not exist: the same answer, which the peer cannot see past, is
// given for a game deliberately untracked.
// alreadyOffered reports whether this device already offers the game as one
// that device syncs.
func (e *Engine) alreadyOffered(gameID, peerID string) bool {
	offers, err := e.Store.OfferedGame(gameID)
	if err != nil {
		return false
	}
	for _, o := range offers {
		if o.PeerID == peerID {
			return true
		}
	}
	return false
}

func (e *Engine) offerGame(gameID, peerID string, q manifestGameQuery) (store.Game, error) {
	isNew := !e.alreadyOffered(gameID, peerID)
	if err := e.Store.RecordOfferedGame(store.OfferedGame{
		GameID: gameID, PeerID: peerID, Name: q.Name,
		AppID: q.AppID, CoverURL: q.CoverURL, PeerPath: q.SavePath,
	}); err != nil {
		e.Log("warn", fmt.Sprintf("could not record %q as an offered game: %v", q.Name, err))
	} else if isNew {
		// Once, not each time it is asked for: the other device asks at every
		// sync, and each time this looked through every place saves are kept,
		// once a minute for as long as the offer stood. A game installed since
		// is found by the hourly scan.
		e.notifyGamesUpdate()
		if e.OnGameOffered != nil {
			e.OnGameOffered()
		}
	}
	return store.Game{}, fmt.Errorf("%s: %q", syncengine.AwaitingFolderMessage, q.Name)
}

// handleManifest serves a game's manifest + branch + latest-snapshot info.
// If the game isn't tracked here yet, it is auto-tracked using the
// requester's supplied name/savePath (translated to local conventions).
func (e *Engine) handleManifest(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")

	// Which device asked: what was served to it is recorded, and an offer
	// names it. The address stands in for a caller that does not sign, as it
	// always has. Only the device the signature proved, though, may be trusted
	// to choose a folder (ensureManifestGame's chooser).
	provenPeer := lanPeerID(r)
	askingPeer := provenPeer
	if askingPeer == "" {
		if peer, ok := e.peerByAddress(clientIP(r)); ok {
			askingPeer = peer.ID
		}
	}
	query := manifestQueryFromURL(r.URL.Query())
	game, err := e.ensureManifestGame(gameID, query, askingPeer, provenPeer)
	if err != nil {
		jsonError(w, http.StatusNotFound, err.Error())
		return
	}
	e.Sync.TakeAutoSync(game.ID, provenPeer, query.AutoSync) // autosync.go
	if e.holdingBack(game) {
		e.settleNewFolder(game.ID) // files put back can be on this very device
		jsonError(w, http.StatusNotFound, syncengine.HeldMessage)
		return
	}
	// In another folder than the one the asker knows (syncengine/newfolder.go).
	if why := e.Sync.WithholdFrom(game.ID, askingPeer, query.NewFolders); why != "" {
		e.settleNewFolder(game.ID)
		jsonError(w, http.StatusNotFound, why)
		return
	}
	// Being played here: synced when the session ends (syncengine/playing.go).
	if e.Sync.PlayingHere(game.ID) {
		jsonError(w, http.StatusServiceUnavailable, syncengine.PlayingMessage)
		return
	}
	// Never describe a save a sync here is writing: part-way through, it is a
	// mixture no device holds, and the asker would judge it as a save that had
	// moved (syncengine/settle.go). Held still while it is read; a write in
	// progress is waited out if it ends soon, and otherwise answered as busy,
	// which the asker takes as "ask again".
	readDone, ok := e.holdForServing(r.Context(), game.ID)
	if !ok {
		jsonError(w, http.StatusServiceUnavailable, syncengine.SettlingMessage)
		return
	}
	defer readDone()
	// A switch of branch may have been what was waited for: then the save read
	// from here on is that branch's, and must not go by the name of the one
	// before.
	if now, err := e.Store.GetGame(game.ID); err == nil {
		game = now
	}
	branchSince := e.Store.BranchSince(game.ID, game.ActiveBranch)

	// Extra save locations are included when this game has any; a game with
	// none produces exactly the manifest it always did, down to the absent
	// field. An unreadable extra location is logged and left out rather than
	// listed empty, which the peer would read as everything in it being
	// deleted.
	extra, rootsErr := e.Store.GameRootPaths(gameID)
	if rootsErr != nil {
		extra = nil
	}
	manifest, failures, err := delta.BuildMultiManifest(game.SavePath, extra)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "manifest build failed: "+err.Error())
		return
	}
	for name, failure := range failures {
		e.Log("warn", fmt.Sprintf("could not read the %q location of %q: %v — it is left out of this sync", name, game.Name, failure))
	}
	manifest, settled := e.Sync.WithoutNewFolders(game.ID, askingPeer, query.NewFolders, manifest)
	if !settled {
		e.settleNewFolder(game.ID)
	}
	// A device whose save is one file, asking for it where it is a folder
	// holding other files here: it would write every one of them over its
	// file. A device that predates this check would; one that does not refuses
	// on its own too (syncengine/shape.go).
	if why := e.Sync.ShapeClashForAsker(game.ID, game.SavePath, manifest, query.IsFile, query.SavePath); why != "" {
		e.Log("warn", fmt.Sprintf("did not describe %q to a device that holds it as one file: %s", game.Name, why))
		jsonError(w, http.StatusConflict, syncengine.ShapeMismatchMessage+" ("+why+")")
		return
	}
	// Remembered, so the asker found holding exactly this later is known to
	// hold a state this device had (syncengine/served.go).
	e.Sync.NoteServed(game.ID, lanPeerID(r), manifest)

	// Proto tells the asking peer this device understands save locations
	// beyond the primary one, so it is safe to send a root name in a block or
	// delete request. A peer that predates this answers without it and is
	// only ever asked about the primary location.
	rootGenerations, generationErr := e.Store.GameRootsMappedSince(gameID)
	if generationErr != nil {
		jsonError(w, http.StatusInternalServerError, "cannot read root mapping generation")
		return
	}
	resp := syncengine.ManifestResponse{
		RootMappedMs:      rootGenerations,
		NewFolders:        e.Sync.GivenNewFolders(game.ID, askingPeer),
		Manifest:          manifest,
		ActiveBranch:      game.ActiveBranch,
		BranchSince:       &branchSince,
		Proto:             ServedProto(),
		DeletionConfirmed: e.Sync.DeletionConfirmed(game.ID),
		Shape:             syncengine.LocalShape(game.SavePath),
		AutoSync:          e.Sync.AutoSyncOf(game.ID),
		SyncList:          e.Sync.SyncListOf(game.ID),
		Undecided:         e.Sync.UndecidedAbout(game.ID, askingPeer),
		UndecidedCopies:   e.Sync.UndecidedCopies(game.ID, askingPeer),
	}
	for name, path := range extra {
		if _, listed := manifest.Extra[name]; !listed {
			continue
		}
		if shape := syncengine.LocalShape(path); shape != "" {
			if resp.ExtraShapes == nil {
				resp.ExtraShapes = map[string]string{}
			}
			resp.ExtraShapes[name] = shape
		}
	}
	if query.Held != "" {
		resp.HeldYours = e.Sync.HeldState(game.ID, query.Held)
	}
	resp.Agreed = e.Sync.AgreedWith(game.ID, askingPeer)
	resp.TakesDeletions = ServedProto() >= syncengine.ProtoMultiRoot // so that a test can answer as an older version
	resp.ToDelete = e.Sync.ToDeleteBy(game.ID, askingPeer, manifest)
	resp.SaveRecord = e.Sync.SaveRecordFor(game.ID, manifest, settled && rootsErr == nil && len(failures) == 0)
	if latest, err := e.Snapshots.LatestSnapshot(gameID, ""); err == nil {
		resp.LatestSnapshot = &syncengine.SnapshotInfo{ID: latest.ID, Timestamp: latest.Timestamp, Comment: latest.Comment}
	}
	jsonOK(w, resp)
}

// holdForServing holds the game's save still for a manifest to be served from
// it, waiting at most syncengine.ServeSettleWait for a sync writing it to
// finish. ok is false if it did not; otherwise done lets go.
func (e *Engine) holdForServing(ctx context.Context, gameID string) (done func(), ok bool) {
	ctx, cancel := context.WithTimeout(ctx, syncengine.ServeSettleWait)
	defer cancel()
	done, err := e.Sync.Reading(ctx, gameID)
	return done, err == nil
}

func (e *Engine) handleBlocks(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	var body struct {
		RelPath string `json:"relPath"`
		// Root names which save location the path is relative to. Absent on
		// every peer that predates multi-root, which is why it is only ever
		// sent to a peer that answered a manifest request with a proto.
		Root         string   `json:"root"`
		BlockIndices []int    `json:"blockIndices"`
		BlockSize    int      `json:"blockSize"`
		Encodings    []string `json:"encodings"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.RelPath == "" {
		jsonError(w, http.StatusBadRequest, "relPath is required")
		return
	}

	game, err := e.trackedGameForPeer(gameID)
	if err != nil {
		jsonError(w, http.StatusNotFound, "Game not found.")
		return
	}
	base, ok := e.resolveServeRoot(gameID, game, body.Root)
	if !ok {
		jsonError(w, http.StatusNotFound, "This device has no save location named "+strconv.Quote(body.Root)+" for that game.")
		return
	}
	if !delta.IsSafePath(base, body.RelPath) {
		jsonError(w, http.StatusBadRequest, "invalid path")
		return
	}

	// Resolved, not joined: this device's manifest advertises the agreed
	// (composed) spelling, while the file on this disk may be stored
	// decomposed — a macOS save. Joining the key verbatim would fail to
	// find the very file this device just offered.
	fullPath := delta.LocalNameFor(base, body.RelPath)
	if isFile, _ := delta.ResolveLocalSaveFilePath(base); isFile {
		fullPath = base
	}

	blocks, err := delta.ReadBlocks(fullPath, body.BlockIndices, body.BlockSize)
	if os.IsNotExist(err) {
		jsonError(w, http.StatusNotFound, syncengine.FileGoneMessage)
		return
	}
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "read blocks failed: "+err.Error())
		return
	}

	jsonOK(w, map[string]any{"blocks": encodeBlocks(blocks, wantsGzip(body.Encodings))})
}

func (e *Engine) handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	var body struct {
		RelPath string `json:"relPath"`
		Root    string `json:"root"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.RelPath == "" {
		jsonError(w, http.StatusBadRequest, "relPath is required.")
		return
	}

	game, err := e.trackedGameForPeer(gameID)
	if err != nil {
		jsonError(w, http.StatusNotFound, "Game not found.")
		return
	}
	if e.Sync.PlayingHere(game.ID) {
		jsonError(w, http.StatusServiceUnavailable, syncengine.PlayingMessage)
		return
	}
	base, ok := e.resolveServeRoot(gameID, game, body.Root)
	if !ok {
		jsonError(w, http.StatusNotFound, "This device has no save location named "+strconv.Quote(body.Root)+" for that game.")
		return
	}
	if !delta.IsSafePath(base, body.RelPath) {
		jsonError(w, http.StatusBadRequest, "invalid path")
		return
	}

	peer, _ := e.requestPeer(r)
	if !e.deleteForPeer(game.ID, body.Root, base, body.RelPath, peer) {
		jsonError(w, http.StatusConflict, notSharedMessage)
		return
	}
	jsonOK(w, map[string]any{"success": true})
}

// deleteForPeer removes a file, or an empty folder, from a save location
// because another device asked for it. An unknown peer has no ID. It reports
// false where the request is refused (syncengine.MistakenDeletion).
func (e *Engine) deleteForPeer(gameID, root, base, relPath string, peer syncengine.Peer) bool {
	if e.Sync.MistakenDeletion(gameID, root, peer) {
		e.Log("info", fmt.Sprintf("not deleting %s, which %s asked for: it has not taken the save of this branch yet", relPath, peer.Name))
		return false
	}
	// Resolved, not joined: this device's manifest advertises the agreed
	// (composed) spelling, while the file on this disk may be stored
	// decomposed — a macOS save. Joining the key verbatim would fail to
	// find the very file this device just offered.
	full := delta.LocalNameFor(base, relPath)
	_ = os.Chmod(full, 0o666)
	deleting := time.Now()
	// Nobody reads the save between the deletion and the note of who asked.
	deleted := e.Sync.Writing(gameID)
	defer deleted()
	info, err := os.Stat(full)
	if err != nil {
		return true // gone already
	}
	// What is removed is remembered, so a sync of this device's own that
	// lands before the rest of the batch does not take it for a change
	// made here (syncengine/peerdeleted.go).
	var entry delta.FileEntry
	if !info.IsDir() {
		entry, _ = delta.FileEntryFor(full)
		// The game can have written it a moment ago, before the watcher took
		// its snapshot, and the other device asked without knowing of it.
		if kept, err := e.Store.IsContentCaptured(gameID, root, relPath, entry.Hash); err != nil || !kept {
			if _, err := e.Snapshots.CreateBeforeReplacing(gameID, "before files were deleted for another device"); err != nil {
				e.Log("warn", fmt.Sprintf("not deleting %s, which another device asked for: no snapshot holds it, and none could be taken: %v", relPath, err))
				return true
			}
		}
	}
	if info.IsDir() {
		delta.ClearLeft(full)
	}
	// Empty dirs only, for a folder, like rmdirSync.
	// A change made at a peer's request, not by the game (owntouch).
	owntouch.MarkRemoved(full)
	if os.Remove(full) == nil && (info.IsDir() || entry.Hash != "") {
		e.Sync.NotePeerDeletion(gameID, root, relPath, entry, info.IsDir())
		if peer.ID != "" && !info.IsDir() {
			e.Sync.DeletionsShared(gameID, root, peer, map[string]string{relPath: entry.Hash})
		}
	}
	deleted()
	e.Log("info", fmt.Sprintf("peer-requested deletion applied: %s", relPath))
	asker := "another device"
	if peer.ID != "" {
		asker = peer.Name
	}
	e.Sync.NoteEmptiedByPeer(gameID, asker, deleting)

	// This side just changed without running a sync, so nothing has
	// updated its merge-base — it still describes a state that contains
	// the file that was removed. A base behind both sides does not merely
	// go stale, it manufactures conflicts: the next ordinary one-sided
	// edit here reads as a two-way divergence and prompts on a save the
	// peer never touched. Re-derive it now rather than waiting for some
	// later sync to happen along and put it right.
	if peer.ID != "" {
		e.refreshLineageAfterDeletion(gameID, peer)
	}
	return true
}

// notSharedMessage answers a deletion refused as MistakenDeletion.
const notSharedMessage = "This device was switched to another branch, whose save the two have not shared yet."

// refreshLineageAfterDeletion re-reads the peer's manifest and re-records the
// shared lineage, ratcheting the merge-base when both sides now match. Run in
// the background: the peer is waiting on the delete response, and a deletion
// that reported failure because the follow-up fetch was slow would be worse
// than the stale bookkeeping this exists to prevent.
func (e *Engine) refreshLineageAfterDeletion(gameID string, peer syncengine.Peer) {
	key := gameID + "\x00" + peer.ID
	e.deleteRefreshMu.Lock()
	if e.deleteRefresh == nil {
		e.deleteRefresh = map[string]bool{}
	}
	if _, running := e.deleteRefresh[key]; running {
		// Coalesce, but do not drop: the refresh already in flight may have
		// read the peer's manifest before this deletion was applied, so
		// letting it stand would leave the base describing a file that is now
		// gone — the very thing this exists to prevent. Ask it to run once
		// more instead.
		e.deleteRefresh[key] = true
		e.deleteRefreshMu.Unlock()
		return
	}
	e.deleteRefresh[key] = false
	e.deleteRefreshMu.Unlock()

	e.GoSync(func(whole context.Context) {
		ctx, cancel := context.WithTimeout(whole, 2*time.Minute)
		defer cancel()
		for {
			e.Sync.RefreshLineage(ctx, gameID, peer)
			e.passDeletionsOn(whole, gameID, key, peer)

			e.deleteRefreshMu.Lock()
			again := e.deleteRefresh[key]
			if !again {
				delete(e.deleteRefresh, key)
				e.deleteRefreshMu.Unlock()
				return
			}
			e.deleteRefresh[key] = false // consume the request and go round again
			e.deleteRefreshMu.Unlock()
		}
	})
}

// passDeletionsOn syncs a game with the other devices once the one that asked
// for deletions here has no more to ask. They may not sync with that device,
// and nothing else would tell them before the next routine check: the watcher
// takes no notice of what OpenSave removed itself.
func (e *Engine) passDeletionsOn(ctx context.Context, gameID, key string, asker syncengine.Peer) {
	if !slices.ContainsFunc(e.OnlinePeers(), func(p syncengine.Peer) bool { return p.ID != asker.ID }) {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(time.Second): // they come one request at a time
	}
	e.deleteRefreshMu.Lock()
	more := e.deleteRefresh[key]
	e.deleteRefreshMu.Unlock()
	if more {
		return // asked again after the next refresh
	}
	ctx, cancel := context.WithTimeout(syncengine.Automatic(ctx), 10*time.Minute)
	defer cancel()
	_, _ = e.SyncGame(ctx, gameID) // what stops it says so, or is not a failure
}

func (e *Engine) handleSyncEvent(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	var body struct {
		EventType string         `json:"eventType"`
		Data      map[string]any `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid body")
		return
	}

	ev := progressEventFromMap(body.Data)
	switch body.EventType {
	case "sync-start":
		if e.Sync.Progress.OnSyncStart != nil {
			e.Sync.Progress.OnSyncStart(gameID, ev)
		}
	case "sync-progress":
		if e.Sync.Progress.OnSyncProgress != nil {
			e.Sync.Progress.OnSyncProgress(gameID, ev)
		}
	case "sync-complete":
		if e.Sync.Progress.OnSyncComplete != nil {
			e.Sync.Progress.OnSyncComplete(gameID, ev)
		}
		// Answered first, recorded after: what it records waits for the
		// database, which a snapshot or sync here can hold for seconds, and
		// the peer gives up on an answer long before that (see
		// ReportSyncEvent). Still recorded before this returns.
		answerNow(w)
		e.reports.once(body.Data, func() {
			if peer, ok := e.requestPeer(r); ok {
				e.peerFinishedPulling(gameID, peer, body.Data, true)
			}
		})
		return
	case "in-sync":
		// The peer verified both sides hold identical content; confirm on
		// our side (hash re-check) before recording lineage + last-synced.
		// Answered first, as above.
		claimedHash, _ := body.Data["manifestHash"].(string)
		answerNow(w)
		e.reports.once(body.Data, func() {
			if peer, ok := e.requestPeer(r); ok {
				e.GoSync(func(ctx context.Context) {
					ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
					defer cancel()
					e.Sync.ConfirmInSync(ctx, gameID, peer, claimedHash)
				})
			}
		})
		return
	case "sync-error":
		if e.Sync.Progress.OnSyncError != nil {
			e.Sync.Progress.OnSyncError(gameID, ev)
		}
	}
	jsonOK(w, map[string]any{"success": true})
}

// peerByAddress finds a paired peer by its request IP, as a sync-engine
// peer descriptor.
// requestPeer is the paired device a request came from: the one its
// signature proved, or, for a build that does not sign, the one at its
// address. By address alone, two devices behind one address (two installs on
// one machine, a shared VPN exit) were the same device: one's "in sync"
// report stamped the other as synced with a game it does not even hold.
func (e *Engine) requestPeer(r *http.Request) (syncengine.Peer, bool) {
	if id := lanPeerID(r); id != "" {
		if p, err := e.Store.GetPeer(id); err == nil {
			return syncengine.Peer{ID: p.ID, Name: p.Name, Address: p.Address, Port: p.Port, IsWan: p.Address == "relay"}, true
		}
	}
	return e.peerByAddress(clientIP(r))
}

func (e *Engine) peerByAddress(ip string) (syncengine.Peer, bool) {
	peers, err := e.Store.ListPeers()
	if err != nil {
		return syncengine.Peer{}, false
	}
	for _, p := range peers {
		if p.Address == ip {
			return syncengine.Peer{ID: p.ID, Name: p.Name, Address: p.Address, Port: p.Port, IsWan: p.Address == "relay"}, true
		}
	}
	return syncengine.Peer{}, false
}

// handleSyncTrigger is the reverse-sync endpoint a peer calls when it has
// newer content for us to pull.
func (e *Engine) handleSyncTrigger(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	e.Sync.NoteTriggered(gameID, lanPeerID(r)) // syncengine/pushloop.go
	e.GoSync(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		if _, err := e.SyncGame(ctx, gameID); err != nil && !errors.Is(err, syncengine.ErrHeld) {
			e.Log("warn", fmt.Sprintf("triggered sync for %s: %v", gameID, err))
		}
	})
	jsonOK(w, map[string]any{"status": "triggered"})
}

// settleNewFolder has this device sync a game whose save it has just withheld
// from a peer, in another folder as it is now (syncengine/newfolder.go), or
// put back after it was emptied (syncengine/putback.go): that sync is what
// settles it, and the peer has nothing until it has run.
//
// Once in a while, not at every request. A sync here ends by telling the peer
// that the main save is the same, which has the peer read the game again: with
// another location waiting for an answer, and so withheld each time, the two
// went round without a pause.
func (e *Engine) settleNewFolder(gameID string) {
	e.newFolderMu.Lock()
	if e.newFolderAt == nil {
		e.newFolderAt = map[string]time.Time{}
	}
	if time.Since(e.newFolderAt[gameID]) < settleNewFolderEvery {
		e.newFolderMu.Unlock()
		return
	}
	e.newFolderAt[gameID] = time.Now()
	e.newFolderMu.Unlock()
	e.GoSync(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		_, err := e.SyncGame(ctx, gameID)
		for _, waiting := range []error{syncengine.ErrHeld, syncengine.ErrPaused, syncengine.ErrSyncQueued, syncengine.ErrPlayingHere} {
			if errors.Is(err, waiting) {
				return
			}
		}
		if err != nil {
			e.Log("warn", fmt.Sprintf("settling what is held back of %s: %v", gameID, err))
		}
	})
}

// settleNewFolderEvery is how long settleNewFolder leaves a game alone between
// two syncs. The reconcile comes round by itself every minute.
const settleNewFolderEvery = 20 * time.Second

func progressEventFromMap(data map[string]any) syncengine.ProgressEvent {
	raw, _ := json.Marshal(data)
	var ev syncengine.ProgressEvent
	_ = json.Unmarshal(raw, &ev)
	return ev
}

func jsonOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(v)
}

func jsonError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// resolveServeRoot maps a root name from a peer request to this device's
// path for it, defaulting to the game's primary location.
//
// An unknown or unmapped name is an error rather than a fallback to the
// primary path. Falling back would mean serving — or worse, deleting — a
// file in the save folder because a peer asked about a location this device
// does not have, which is precisely the "files end up somewhere they should
// not" failure the root name exists to prevent.
func (e *Engine) resolveServeRoot(gameID string, game store.Game, root string) (string, bool) {
	if root == delta.PrimaryRoot {
		return game.SavePath, true
	}
	paths, err := e.Store.GameRootPaths(gameID)
	if err != nil {
		return "", false
	}
	path, ok := paths[root]
	return path, ok
}

// servedProto is the sync protocol revision this device advertises.
//
// Atomic, not a plain var: it is read on request goroutines while a test
// writes it, and the race detector is right to object. The value is only ever
// changed by tests, but "only tests write it" is not a synchronisation
// argument — the read still happens concurrently.
var servedProto atomic.Int64

func init() { servedProto.Store(syncengine.ProtoMultiRoot) }

// ServedProto reports the protocol revision advertised to peers.
func ServedProto() int { return int(servedProto.Load()) }

// SetServedProto overrides the advertised revision and returns the previous
// value, so a test can restore it.
//
// This exists for one reason: lowering it to 0 makes a real daemon answer
// exactly as a build that predates multi-root does, which is the only way to
// get an older peer into an end-to-end test. Nothing in the product calls it.
func SetServedProto(v int) int {
	return int(servedProto.Swap(int64(v)))
}

// peerFinishedPulling handles a peer's report that it finished pulling from
// this device, over the LAN or the relay alike: whatever was pushed is now on
// both sides, so the shared lineage is brought up to date. Until it is,
// freshly-pushed files deliberately stay out of it (see persistLineage), so
// deleting one here would pull it back instead of propagating the delete.
//
// proven says that the report is known to be the peer's, and of now. One that
// is not has the two saves compared, and the files it names are not recorded
// (openSyncEvent).
func (e *Engine) peerFinishedPulling(gameID string, peer syncengine.Peer, data map[string]any, proven bool) {
	// Recorded first, and synchronously: the peer said exactly which files it
	// wrote, so the lineage can be updated now rather than after a manifest
	// round trip. That round trip is what left a window in which deleting a
	// just-synced file pulled it back instead of propagating the delete.
	//
	// Against the location it names. A report without one is from a version
	// that did not say, and means the main save folder, as it always has.
	took := stringsFromEventData(data, "pulledFiles")
	if len(took) > 0 {
		e.Sync.RecordActivity(store.ActivityEvent{GameID: e.localGameID(gameID), Kind: store.ActivitySent, Device: peer.Name, Files: len(took)})
	}
	if !proven {
		refreshAfterPull(e, gameID, peer)
		return
	}
	root, _ := data["root"].(string)
	branch, _ := data["branch"].(string)
	if root != delta.PrimaryRoot {
		reported, ok := data["mappedMs"].(float64)
		generations, err := e.Store.GameRootsMappedSince(gameID)
		current, mapped := generations[root]
		if err != nil || !ok || !mapped || current == 0 || int64(reported) != current {
			refreshAfterPull(e, gameID, peer)
			return
		}
		e.Sync.AddConfirmedLineageForMappedRoot(gameID, peer.ID, root, branch, current, took)
	} else {
		e.Sync.AddConfirmedLineageForRoot(gameID, peer.ID, root, branch, took)
	}
	refreshAfterPull(e, gameID, peer)
}

// refreshAfterPull re-checks the lineage against the peer's manifest after a
// report, in the background so the report is answered at once. A variable so
// a test can run it in line and look at the result without racing it.
var refreshAfterPull = func(e *Engine, gameID string, peer syncengine.Peer) {
	e.GoSync(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		e.Sync.RefreshLineage(ctx, gameID, peer)
	})
}

// stringsFromEventData pulls a []string out of a sync-event payload, which
// arrives as []any after a JSON round trip.
func stringsFromEventData(data map[string]any, key string) []string {
	raw, ok := data[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// holdingBack says whether this device holds a game back from its peers
// because its save was emptied here (syncengine/hold.go). A peer asking for
// its manifest is exactly the moment an emptied folder would be read as
// every file deleted, so this is checked here and not only when this device
// starts a sync.
func (e *Engine) holdingBack(game store.Game) bool {
	if e.Sync == nil {
		return false
	}
	held, err := e.Sync.CheckHold(game.ID, true)
	return err == nil && held
}

// reconfirmWithoutHandshake answers an approve-confirm from a device that is
// already paired, when this device started no handshake for it to confirm.
//
// That message proves nothing about who sent it. It is unauthenticated by
// design — it is how a public key is delivered — and the peer id it names is
// published to every device in a relay room. It used to be accepted as an
// "idempotent re-confirm" that rewrote the peer's address and pinned whatever
// key it carried, so anyone who knew a paired device's id could swap in a key
// of their own, with the verified latch still set, and from then on sync with
// this device as that one: reading its saves and writing to them.
//
// It now changes nothing. A repeat of a confirm already applied carries the
// key already pinned and is answered as before; a different key is refused.
// A device that really did get a new key pairs again, through a handshake the
// user approves.
func (e *Engine) reconfirmWithoutHandshake(existing store.Peer, publicKey, from string) (int, string) {
	if publicKey != "" && existing.PublicKey != "" && publicKey != existing.PublicKey {
		e.Log("warn", fmt.Sprintf(
			"refused an approve-confirm from %s claiming to be %q with a different encryption key; pair again to change it",
			from, existing.Name))
		return http.StatusForbidden, "Pairing confirmation rejected: this device is paired with a different key. Pair again to replace it."
	}
	return http.StatusOK, "Already paired."
}
