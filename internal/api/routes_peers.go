package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/opensave/opensave/internal/p2p"
	"github.com/opensave/opensave/internal/p2p/pairing"
	"github.com/opensave/opensave/internal/p2p/syncengine"
)

// peerRoutes: pairing lifecycle + manual sync + conflict resolution.
func (s *Server) peerRoutes(r chi.Router) {
	r.Get("/api/peers", s.handleListPeers)
	r.Post("/api/peers/pair", s.handlePair)
	r.Post("/api/peers/approve", s.handleApprovePairing)
	r.Post("/api/peers/reject", s.handleRejectPairing)
	r.Post("/api/peers/unpair", s.handleUnpairPeer)
	r.Delete("/api/peers/{peerId}", s.handleDeletePeer)
	r.Post("/api/peers/probe", s.handleProbePeer)
	r.Get("/api/peers/{peerId}/games", s.handlePeerGames)
	r.Post("/api/peers/{peerId}/choose-folders", s.handlePeerChoosesFolders)

	r.Post("/api/games/sync-all", s.handleSyncAll)
	r.Post("/api/games/{gameId}/sync", s.handleSyncGame)
	r.Post("/api/games/{gameId}/resolve-conflict", s.handleResolveConflict)
	r.Post("/api/games/{gameId}/resolve-location-conflict", s.handleResolveRootConflict)

	r.Get("/api/wan/status", s.handleWanStatus)
	r.Get("/api/relay/health", s.handleRelayHealth)
	r.Get("/api/relay/ips", s.handleRelayIPs)
	r.Post("/api/relay/reconnect", s.handleRelayReconnect)
}

// handlePeerGames lists what a paired device is tracking, so the user can
// point one of its entries at a local game when the two were tracked under
// different names and there is no App ID to match them on.
func (s *Server) handlePeerGames(w http.ResponseWriter, r *http.Request) {
	peerID := chi.URLParam(r, "peerId")
	if peerID == "" {
		writeError(w, http.StatusBadRequest, "peerId is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	games, err := s.Daemon.P2P.FetchPeerGames(ctx, peerID)
	if err != nil {
		// Offline or unreachable is the ordinary case here, not a fault: the
		// picker asks every paired device and shows whichever answered.
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, games)
}

// handleRelayReconnect forces a fresh relay connection attempt. Saving
// settings only reconnects when the code/URL changed, so the UI needs an
// explicit retry for "the relay was down/waking, try again now".
func (s *Server) handleRelayReconnect(w http.ResponseWriter, r *http.Request) {
	s.Daemon.P2P.Wan.Connect()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "wanRoom": s.Daemon.P2P.Wan.Status()})
}

// handleRelayIPs returns this machine's LAN addresses and public IP, plus
// the LAN sync PIN — the info a self-hoster shares with friends.
func (s *Server) handleRelayIPs(w http.ResponseWriter, r *http.Request) {
	lanIPs := []string{}
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := iface.Addrs()
			for _, addr := range addrs {
				if ipNet, ok := addr.(*net.IPNet); ok && ipNet.IP.To4() != nil {
					lanIPs = append(lanIPs, ipNet.IP.String())
				}
			}
		}
	}

	// Public IP is best-effort; a timeout just yields "".
	publicIP := ""
	client := http.Client{Timeout: 4 * time.Second}
	if resp, err := client.Get("https://api.ipify.org"); err == nil {
		defer resp.Body.Close()
		if body, err := io.ReadAll(io.LimitReader(resp.Body, 64)); err == nil {
			publicIP = strings.TrimSpace(string(body))
		}
	}

	settings, _ := s.Daemon.Store.GetSettings()
	writeJSON(w, http.StatusOK, map[string]any{
		"lanIps":    lanIPs,
		"publicIp":  publicIP,
		"relayPort": settings.RelayPort,
		"syncCode":  settings.SyncCode,
		// Whether a relay is being hosted here now, and on which port: the
		// Devices page says so instead of trusting the setting alone, which
		// stays ticked when the port could not be opened.
		"hosting": s.Daemon.P2P.RelayHost.Status(),
	})
}

func (s *Server) handleWanStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Daemon.P2P.Wan.Status())
}

// handleRelayHealth probes the configured relay's /health endpoint
// (converting ws(s):// to http(s):// like the JS daemon did).
func (s *Server) handleRelayHealth(w http.ResponseWriter, r *http.Request) {
	settings, err := s.Daemon.Store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpURL := strings.Replace(strings.Replace(settings.RelayURL, "wss://", "https://", 1), "ws://", "http://", 1)

	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(httpURL + "/health")
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"reachable": false, "error": err.Error()})
		return
	}
	defer resp.Body.Close()
	var health map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&health)
	writeJSON(w, http.StatusOK, map[string]any{"reachable": resp.StatusCode == http.StatusOK, "health": health})
}

func (s *Server) handleListPeers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.peersPayload())
}

func (s *Server) handlePair(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Address string `json:"address"`
		Port    int    `json:"port"`
		PeerID  string `json:"peerId"` // WAN room member — pair through the relay
	}
	if err := readJSON(r, &body); err != nil || (body.Address == "" && body.PeerID == "") {
		writeError(w, http.StatusBadRequest, "address or peerId is required")
		return
	}

	if body.PeerID != "" && (body.Address == "" || body.Address == "relay") {
		if err := s.Daemon.P2P.InitiatePairWan(r.Context(), body.PeerID); err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "pending"})
		return
	}

	if body.Port == 0 {
		body.Port = 8383
	}
	code, err := s.Daemon.P2P.InitiatePair(r.Context(), body.Address, body.Port)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	reply := map[string]any{"status": "pending"}
	if code != "" {
		reply["checkCode"] = code
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s *Server) handleApprovePairing(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PeerID string `json:"peerId"`
		// CheckCode is the four-digit check the user saw when they approved.
		CheckCode string `json:"checkCode"`
	}
	if err := readJSON(r, &body); err != nil || body.PeerID == "" {
		writeError(w, http.StatusBadRequest, "peerId is required")
		return
	}
	if err := s.Daemon.P2P.ApprovePairing(r.Context(), body.PeerID, body.CheckCode); err != nil {
		status := http.StatusNotFound
		if errors.Is(err, pairing.ErrCheckChanged) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	s.BroadcastPeersUpdate()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *Server) handleRejectPairing(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PeerID string `json:"peerId"`
	}
	if err := readJSON(r, &body); err != nil || body.PeerID == "" {
		writeError(w, http.StatusBadRequest, "peerId is required")
		return
	}
	s.Daemon.P2P.RejectPairing(body.PeerID)
	s.BroadcastPeersUpdate()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *Server) handleUnpairPeer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PeerID string `json:"peerId"`
	}
	if err := readJSON(r, &body); err != nil || body.PeerID == "" {
		writeError(w, http.StatusBadRequest, "peerId is required")
		return
	}
	s.unpair(w, body.PeerID)
}

func (s *Server) handleDeletePeer(w http.ResponseWriter, r *http.Request) {
	s.unpair(w, chi.URLParam(r, "peerId"))
}

func (s *Server) unpair(w http.ResponseWriter, peerID string) {
	if err := s.Daemon.P2P.Unpair(peerID); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	s.BroadcastPeersUpdate()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// handleProbePeer checks whether an address:port hosts a reachable
// OpenSave daemon (used by the "add device by IP" UI flow).
func (s *Server) handleProbePeer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Address string `json:"address"`
		Port    int    `json:"port"`
	}
	if err := readJSON(r, &body); err != nil || body.Address == "" {
		writeError(w, http.StatusBadRequest, "address is required")
		return
	}
	if body.Port == 0 {
		body.Port = 8383
	}

	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + body.Address + ":" + itoa(body.Port) + "/api/p2p/ping")
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"reachable": false, "error": err.Error()})
		return
	}
	resp.Body.Close()
	writeJSON(w, http.StatusOK, map[string]any{"reachable": resp.StatusCode == http.StatusOK})
}

// syncReason names why a sync did not happen, for a client to act on rather
// than parse the message: "paused" (this device paused syncing), "playing" (the game is being played here; it syncs when the session ends), "held" (the
// game's save was emptied here and waits for an answer), "offline" (no other
// device answered), or "error" for anything else.
func syncReason(err error) string {
	switch {
	case errors.Is(err, syncengine.ErrPaused):
		return "paused"
	case errors.Is(err, syncengine.ErrPlayingHere):
		return "playing"
	case errors.Is(err, syncengine.ErrHeld):
		return "held"
	case errors.Is(err, p2p.ErrNoPeersOnline):
		return "offline"
	default:
		return "error"
	}
}

// handleSyncAll triggers a sync of every tracked game (used by the Steam
// Deck plugin's one-button flow).
func (s *Server) handleSyncAll(w http.ResponseWriter, r *http.Request) {
	games, err := s.Daemon.Store.ListGames()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	results := map[string]any{}
	skipped := map[string]string{"status": "skipped", "reason": "autoSync disabled"}
	for _, g := range games {
		if !g.AutoSync {
			results[g.ID] = skipped
			continue
		}
		res, err := s.Daemon.P2P.SyncGame(syncengine.Automatic(r.Context()), g.ID)
		if autoSyncOff(res, err) {
			results[g.ID] = skipped // turned off on another device, as it now turns out
			continue
		}
		if errors.Is(err, syncengine.ErrSyncQueued) {
			results[g.ID] = map[string]string{"status": "queued"}
			continue
		}
		if err != nil {
			results[g.ID] = map[string]string{"status": "error", "error": err.Error(), "reason": syncReason(err)}
			continue
		}
		results[g.ID] = res
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

// autoSyncOff reports whether a sync ended because the game is set not to sync
// by itself (syncengine/autosync.go).
func autoSyncOff(results map[string]syncengine.Result, err error) bool {
	for _, res := range results {
		if res.Status == "auto_sync_off" {
			return true
		}
	}
	return errors.Is(err, syncengine.ErrAutoSyncOff)
}

func (s *Server) handleSyncGame(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	// "automatic" is a sync nobody pressed anything for, as the Steam Deck
	// plugin's when a game starts: it leaves alone a game that is set not to
	// sync by itself.
	var body struct {
		Automatic bool `json:"automatic"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body) // the body is optional
	ctx := r.Context()
	if body.Automatic {
		ctx = syncengine.Automatic(ctx)
	}
	results, err := s.Daemon.P2P.SyncGame(ctx, gameID)
	if autoSyncOff(results, err) {
		writeJSON(w, http.StatusOK, map[string]any{"skipped": true, "reason": "autoSync disabled"})
		return
	}
	if errors.Is(err, syncengine.ErrSyncQueued) {
		// Not a failure: the running sync finishes, then a queued pass
		// picks up this request's changes automatically.
		writeJSON(w, http.StatusOK, map[string]any{"queued": true})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "reason": syncReason(err)})
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) handleResolveConflict(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	var body struct {
		PeerID     string `json:"peerId"`
		Resolution string `json:"resolution"`
	}
	if err := readJSON(r, &body); err != nil || body.Resolution == "" {
		writeError(w, http.StatusBadRequest, "peerId and resolution are required")
		return
	}
	switch body.Resolution {
	case "keep-local", "keep-remote", "merge-branch":
	default:
		writeError(w, http.StatusBadRequest, "invalid conflict resolution "+body.Resolution)
		return
	}
	if s.Daemon.P2P.Sync.Answering(gameID, "") {
		writeError(w, http.StatusConflict, syncengine.ErrAnswering.Error())
		return
	}

	// Applying a resolution can pull the peer's whole save over the relay —
	// minutes of transfer. Run it in the background and report the outcome
	// via the "conflict-resolved" WS broadcast, so the modal's button click
	// returns instantly instead of freezing the UI until the pull finishes.
	// As a sync, which quitting the app stops and waits for (GoSync).
	s.Daemon.P2P.GoSync(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		branchName, err := s.Daemon.P2P.Sync.ResolveConflict(ctx, gameID, body.PeerID, body.Resolution)

		payload := map[string]any{"gameId": gameID, "resolution": body.Resolution}
		if branchName != "" {
			payload["branchName"] = branchName
		}
		if err != nil {
			payload["error"] = err.Error()
		}
		s.Hub.Broadcast("conflict-resolved", payload)
		s.BroadcastGamesUpdate()
		s.BroadcastPeersUpdate()
		if err == nil {
			s.syncAfterAnswer(ctx, gameID)
		}
	})

	writeJSON(w, http.StatusOK, map[string]any{"success": true, "status": "applying", "resolution": body.Resolution})
}

// syncAfterAnswer goes on with a game whose question has just been answered.
// It synced with nobody while it waited, and the answer itself is told only to
// the device it was about: any others would hear of it at the next check, up
// to a minute later. A game set not to sync by itself is left alone.
func (s *Server) syncAfterAnswer(ctx context.Context, gameID string) {
	_, _ = s.Daemon.P2P.SyncGame(syncengine.Automatic(ctx), gameID)
}

func itoa(n int) string {
	if n <= 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// handlePeerChoosesFolders lets a paired device choose the folders of games it
// syncs to this one, or stops it: {"allowed": true|false}. Off, a game from
// that device is tracked by itself only at a folder this one can vouch for as
// its save, and offered otherwise (CVE-2026-103398).
func (s *Server) handlePeerChoosesFolders(w http.ResponseWriter, r *http.Request) {
	peerID := chi.URLParam(r, "peerId")
	var body struct {
		Allowed *bool `json:"allowed"`
	}
	if err := readJSON(r, &body); err != nil || body.Allowed == nil {
		writeError(w, http.StatusBadRequest, `send {"allowed": true} or {"allowed": false}`)
		return
	}
	if err := s.Daemon.Store.SetPeerChoosesFolders(peerID, *body.Allowed); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if peer, err := s.Daemon.Store.GetPeer(peerID); err == nil {
		if *body.Allowed {
			s.Daemon.Log.Log("info", fmt.Sprintf("%q may now choose the folders of games it syncs here", peer.Name))
		} else {
			s.Daemon.Log.Log("info", fmt.Sprintf("%q no longer chooses folders here: games it syncs are tracked only at known save folders", peer.Name))
		}
	}
	s.BroadcastPeersUpdate()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "choosesFolders": *body.Allowed})
}
