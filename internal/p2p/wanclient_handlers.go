package p2p

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/e2ee"
	"github.com/opensave/opensave/internal/p2p/pairing"
	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/version"
)

// handleMessage dispatches one relay message, mirroring
// wan-client.js#handleRelayMessage.
func (w *WanClient) handleMessage(ctx context.Context, msg RelayMessage) {
	localID := w.localPeerID()
	if msg.To != "" && msg.To != localID {
		return
	}

	if msg.Type == "bye" {
		if msg.From != "" && msg.From != localID {
			w.peerLeft(msg)
		}
		return
	}

	// Presence tracking for any message carrying a sender.
	if msg.From != "" && msg.From != localID {
		w.trackPresence(msg)
		// A device this one unpaired, and has not heard back from since,
		// is in the room: tell it again. Any frame will do — every device
		// sends a heartbeat every few seconds, and nothing else it sends is
		// certain to come soon. Once it answers the debt is settled, so this
		// costs one exchange, not one per heartbeat.
		w.engine.remindUnpaired(msg.From, "")
	}

	switch msg.Type {
	case "hello":
		if msg.From == localID {
			return
		}
		w.recordDiscovered(msg)

		// They claim we're paired but we aren't: notify unpair (unless a
		// handshake is in flight).
		_, pairedErr := w.engine.Store.GetPeer(msg.From)
		if pairedErr != nil && contains(msg.PairedPeers, localID) && !w.engine.Pairing.HasIncoming(msg.From) {
			w.engine.Log("warn", fmt.Sprintf("WAN peer %s thinks we're paired but we unpaired — notifying", msg.From))
			// Bare, for a device on a build older than signed goodbyes. A
			// current one refuses this from a device that has authenticated;
			// it is sent a signed goodbye instead, if one is still owed (see
			// the presence handling above).
			w.send(RelayMessage{Type: "unpair-notify", To: msg.From, From: localID})
		}
		if pairedErr != nil {
			w.warnIfStalePairing(msg)
		}

		// Reply so they discover us immediately.
		settings, err := w.engine.Store.GetSettings()
		if err == nil {
			w.send(RelayMessage{
				Type: "hello-reply", To: msg.From, From: localID, Run: w.runID,
				DeviceName: settings.DeviceName, DeviceType: settings.DeviceType, Port: settings.Port,
				AppVersion: version.Version, BuildTimeMs: version.BuildTimeMs(),
			})
		}

	case "hello-reply", "ping":
		if msg.From != localID {
			w.recordDiscovered(msg)
		}

	// The three bare notify frames carry no proof of who sent them: "from"
	// is written by the sender and the relay passes every frame to every
	// device in the room, which also publishes each device's paired peer
	// IDs. Anyone holding the room code could therefore unpair two devices
	// or untrack a game on one, by writing a paired peer's ID into "from".
	//
	// Current builds send these as signed requests instead (/unpair,
	// /untrack, /retrack in routeRequest). The bare frames remain only for
	// a peer on an older build, under the same rule as every other
	// unauthenticated message: accepted from a peer that has never proved
	// itself, refused from one that has. A device claiming to be a peer
	// that authenticates its requests, while sending a frame that could not
	// be authenticated, is not that peer.
	case "unpair-notify":
		if msg.From == localID {
			return
		}
		if peer, ok := w.acceptBareNotify(msg, "unpair-notify"); ok {
			w.engine.Log("warn", fmt.Sprintf("received unpair-notify from WAN peer %s — unpairing", peer.ID))
			_ = w.engine.Store.UnpairPeer(peer.ID)
			w.engine.notifyPeerUpdate()
		}

	case "untrack-notify":
		if msg.From == localID || msg.GameID == "" {
			return
		}
		if _, ok := w.acceptBareNotify(msg, "untrack-notify"); ok {
			w.engine.applyPeerUntrack(msg.GameID, 0)
		}

	case "retrack-notify":
		if msg.From == localID || msg.GameID == "" {
			return
		}
		if _, ok := w.acceptBareNotify(msg, "retrack-notify"); ok {
			w.engine.applyPeerRetrack(msg.GameID, 0)
		}

	case "sync-event":
		// Unseal before anything reads the payload. Every branch below uses
		// msg.Data, so decrypting in place here keeps them all unchanged
		// rather than leaving one of them reading ciphertext.
		if len(msg.SealedData) > 0 {
			plain, err := w.engine.openFromPeer(msg.From, msg.SealedData)
			if err != nil {
				w.engine.Log("warn", fmt.Sprintf(
					"could not decrypt a sync update from %s: %v", msg.From, err))
				return
			}
			msg.Data = plain
		}
		var ev syncengine.ProgressEvent
		_ = json.Unmarshal(msg.Data, &ev)
		switch msg.EventType {
		case "sync-start":
			if w.engine.Sync.Progress.OnSyncStart != nil {
				w.engine.Sync.Progress.OnSyncStart(msg.GameID, ev)
			}
		case "sync-progress":
			if w.engine.Sync.Progress.OnSyncProgress != nil {
				w.engine.Sync.Progress.OnSyncProgress(msg.GameID, ev)
			}
		case "sync-complete":
			if w.engine.Sync.Progress.OnSyncComplete != nil {
				w.engine.Sync.Progress.OnSyncComplete(msg.GameID, ev)
			}
			// Peer finished pulling from us over the relay. Handled exactly as
			// on the LAN; recording the files now matters more here, since the
			// manifest round trip it saves is slower over the relay.
			if peer, err := w.engine.Store.GetPeer(msg.From); err == nil {
				sp := syncengine.Peer{ID: peer.ID, Name: peer.Name, Address: "relay", Port: peer.Port, IsWan: true}
				var raw map[string]any
				_ = json.Unmarshal(msg.Data, &raw)
				w.engine.peerFinishedPulling(msg.GameID, sp, raw)
			}
		case "in-sync":
			// Peer verified both sides match: confirm on our side (hash
			// re-check) before recording lineage + last-synced.
			var payload struct {
				ManifestHash string `json:"manifestHash"`
			}
			_ = json.Unmarshal(msg.Data, &payload)
			claimedHash := payload.ManifestHash
			if peer, err := w.engine.Store.GetPeer(msg.From); err == nil {
				sp := syncengine.Peer{ID: peer.ID, Name: peer.Name, Address: "relay", Port: peer.Port, IsWan: true}
				go func() {
					refreshCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
					defer cancel()
					w.engine.Sync.ConfirmInSync(refreshCtx, msg.GameID, sp, claimedHash)
				}()
			}
		case "sync-error":
			if w.engine.Sync.Progress.OnSyncError != nil {
				w.engine.Sync.Progress.OnSyncError(msg.GameID, ev)
			}
		}

	case "request":
		go w.serveRequest(ctx, msg)

	case "response":
		w.mu.Lock()
		pr, ok := w.pending[msg.MsgID]
		w.mu.Unlock()
		if !ok {
			return
		}
		// Only the peer this request was sent to may answer it, and it must
		// prove that the same way a request does. Checked here rather than
		// where the answer is consumed so a forgery never reaches the
		// one-slot channel and displaces the real reply.
		if msg.From != pr.peerID {
			w.engine.Log("warn", fmt.Sprintf(
				"discarded a reply to %s from %s — it was sent to %s", msg.MsgID, msg.From, pr.peerID))
			return
		}
		if !w.engine.verifyResponseAuth(pr.peerID, msg) {
			return
		}
		// Decrypt only after the reply has been shown to come from the peer
		// this request went to, and to be unaltered.
		if len(msg.SealedData) > 0 {
			plain, err := w.engine.openFromPeer(pr.peerID, msg.SealedData)
			if err != nil {
				w.engine.Log("warn", fmt.Sprintf(
					"could not decrypt a reply from %s: %v", pr.peerID, err))
				return
			}
			msg.Data = plain
		}
		select {
		case pr.ch <- msg:
		default:
		}
	}
}

// trackPresence flips paired peers online (routing them via relay) and
// refreshes discovered timestamps.
func (w *WanClient) trackPresence(msg RelayMessage) {
	if msg.AppVersion != "" {
		w.engine.recordPeerBuild(msg.From, msg.AppVersion, msg.BuildTimeMs)
	}
	peer, err := w.engine.Store.GetPeer(msg.From)
	if err == nil {
		restarted := w.peerRestarted(msg)
		wasOffline := peer.Status != "online" || restarted
		changed := wasOffline || peer.Address != "relay"
		now := time.Now().UnixMilli()
		// Written when something changed, and otherwise only every few
		// seconds, as the LAN does (routes.go). Every frame from the peer
		// lands here — each block of a transfer, each heartbeat — on the one
		// goroutine that reads the relay, and a synced write per frame held
		// that reading up behind the disk. The relay drops frames for a
		// client that falls behind, so a slow disk turned into lost replies.
		due := changed || (msg.Port > 0 && msg.Port != peer.Port) ||
			now-peer.LastSeenMs >= wanPresenceWriteEvery.Milliseconds()
		peer.Status = "online"
		peer.Address = "relay"
		peer.LastSeenMs = now
		if msg.Port > 0 {
			peer.Port = msg.Port
		}
		if due {
			_ = w.engine.Store.UpdatePeer(peer)
		}
		if wasOffline {
			w.engine.Log("info", fmt.Sprintf("peer %q came online via WAN; auto-syncing", peer.Name))
			w.engine.GoSync(func(ctx context.Context) { w.engine.SyncAllGames(ctx) })
		}
		if changed {
			w.engine.notifyPeerUpdate()
		}
	}

	w.mu.Lock()
	if p, ok := w.discovered[msg.From]; ok {
		p.LastSeen = time.Now().UnixMilli()
		w.discovered[msg.From] = p
	}
	w.mu.Unlock()
}

// peerRestartsApart is how soon after another a restart of the same peer is
// believed. The run a message names is, like its sender, only what it says, and
// each new one costs a sync of every game.
const peerRestartsApart = 5 * time.Second

// peerRestarted reports whether a message is the first of a peer that has
// started again since it was last heard from, and gives up on what it was asked
// before.
//
// A device back within seconds never read as gone: a peer counts as offline
// only after twenty seconds of silence. So nothing told the others to sync with
// it, though what they sent it meanwhile was lost. And a sync that had asked it
// for its files waited fifty seconds for an answer nobody was going to give,
// with the game's syncs with every other device waiting behind it.
func (w *WanClient) peerRestarted(msg RelayMessage) bool {
	if msg.Run == "" {
		return false // an older version
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	was, known := w.runs[msg.From]
	if !known {
		was.id = w.discovered[msg.From].run // seen in the room before it was paired
	}
	if known && was.id == msg.Run || was.id != "" && time.Since(was.at) < peerRestartsApart {
		return false
	}
	if w.runs == nil {
		w.runs = map[string]peerRun{}
	}
	w.runs[msg.From] = peerRun{msg.Run, time.Now()}
	if was.id == "" || was.id == msg.Run {
		return false
	}
	w.giveUpOnLocked(msg.From)
	return true
}

// giveUpOnLocked ends the wait for what a peer was asked and will not answer.
func (w *WanClient) giveUpOnLocked(peerID string) {
	for id, pr := range w.pending {
		if pr.peerID == peerID && pr.gone != nil {
			close(pr.gone)
			delete(w.pending, id)
		}
	}
}

// peerLeft takes a device's word that it is closing (sayBye): it is offline
// now, and what it was asked is given up on. One that restarted says it as the
// run before, and that can arrive after it is back.
func (w *WanClient) peerLeft(msg RelayMessage) {
	w.mu.Lock()
	if run, known := w.runs[msg.From]; known && run.id != msg.Run {
		w.mu.Unlock()
		return
	}
	w.giveUpOnLocked(msg.From)
	delete(w.discovered, msg.From)
	w.mu.Unlock()

	if peer, err := w.engine.Store.GetPeer(msg.From); err == nil && peer.Address == "relay" && peer.Status != "offline" {
		peer.Status = "offline"
		_ = w.engine.Store.UpdatePeer(peer)
	}
	w.engine.notifyPeerUpdate()
}

// warnIfStalePairing explains the one failure this protocol cannot repair on
// its own. A device that is wiped and reinstalled generates a fresh node ID,
// so the pairing row we still hold — keyed on the old one — can never match
// its messages again: trackPresence looks the sender up by ID, misses, and
// the old row sits at "offline" forever while the device is plainly online
// and sitting in the same room. Nothing about that is visible to the user,
// who sees a live device reported as dead.
//
// Recognising it by device name and re-pointing the pairing at the new ID
// automatically would be the friendly fix, and it is the wrong one: pairing
// is this app's trust boundary, and any device that claims the right name
// would inherit it. So say what happened and let the user decide.
func (w *WanClient) warnIfStalePairing(msg RelayMessage) {
	if msg.DeviceName == "" {
		return
	}
	peers, err := w.engine.Store.ListPeers()
	if err != nil {
		return
	}
	for _, p := range peers {
		if p.ID == msg.From || !strings.EqualFold(p.Name, msg.DeviceName) {
			continue
		}
		w.mu.Lock()
		already := w.staleWarned[msg.From]
		w.staleWarned[msg.From] = true
		w.mu.Unlock()
		if !already {
			w.engine.Log("warn", fmt.Sprintf(
				"%q is online but paired under an old identity, so it shows as offline — "+
					"this happens when a device is reinstalled or its data is cleared. "+
					"Unpair it and pair again to reconnect.", p.Name))
		}
		return
	}
}

func (w *WanClient) recordDiscovered(msg RelayMessage) {
	if msg.DeviceName == "" {
		return
	}
	w.mu.Lock()
	_, existed := w.discovered[msg.From]
	w.discovered[msg.From] = WanPeer{
		ID: msg.From, DeviceName: msg.DeviceName,
		DeviceType: orDefault(msg.DeviceType, "desktop"),
		Address:    "relay", Port: msg.Port, IsWan: true,
		LastSeen: time.Now().UnixMilli(), run: msg.Run,
	}
	w.mu.Unlock()
	if !existed {
		w.engine.notifyPeerUpdate()
	}
}

// serveRequest answers an HTTP-shaped RPC from a WAN peer — the relay-side
// equivalent of the /api/p2p/* routes, with the same pairing guard.
func (w *WanClient) serveRequest(ctx context.Context, msg RelayMessage) {
	// Decrypt before routing. The request's MAC is checked in routeRequest,
	// after this, and that order is fine: the MAC covers the sealed bytes,
	// which are left in place, and the seal is itself authenticated, so a
	// body that opens at all came from the holder of this pairing's key.
	if len(msg.SealedBody) > 0 {
		plain, err := w.engine.openFromPeer(msg.From, msg.SealedBody)
		if err != nil {
			w.engine.Log("warn", fmt.Sprintf("could not decrypt a request from %s: %v", msg.From, err))
			w.send(RelayMessage{
				Type: "response", To: msg.From, From: w.localPeerID(),
				MsgID: msg.MsgID, Status: 400,
				Data: []byte(`{"error":"payload could not be decrypted"}`),
			})
			return
		}
		msg.Body = plain
	}

	status, data := w.routeRequest(ctx, msg)
	raw, err := json.Marshal(data)
	if err != nil {
		status = 500
		raw = []byte(`{"error":"response serialization failed"}`)
	}
	resp := RelayMessage{
		Type: "response", To: msg.From, From: w.localPeerID(),
		MsgID: msg.MsgID, Status: status,
	}
	// Replies carry the save data itself — manifests, blocks — so this is the
	// direction that matters most for confidentiality.
	if sealed, ok := w.engine.sealForPeer(msg.From, raw); ok {
		resp.SealedData = sealed
	} else {
		resp.Data = raw
	}
	// Authenticate the answer as well as the question. The relay broadcasts
	// to the room, so every member sees the request id and could race a reply
	// to it — and an accepted forged reply means attacker-chosen bytes
	// written into a save folder, which is worse than being read.
	if key, keyErr := w.engine.requestAuthKey(msg.From); keyErr == nil {
		if nonce, nonceErr := e2ee.NewNonce(); nonceErr == nil {
			resp.Nonce = nonce
			resp.AuthMs = time.Now().UnixMilli()
			resp.Auth = e2ee.ResponseMAC(key, resp.From, resp.To, resp.MsgID, resp.Status,
				wireBody(resp.SealedData, resp.Data), nonce, resp.AuthMs)
		}
	}
	w.send(resp)
}

func (w *WanClient) routeRequest(ctx context.Context, msg RelayMessage) (int, any) {
	route := msg.Route
	from := msg.From
	w.engine.Log("info", fmt.Sprintf("WAN API request: %s %s from %s", msg.Method, route, from))

	requiresPairing := strings.HasPrefix(route, "/manifest/") ||
		strings.HasPrefix(route, "/blocks/") ||
		strings.HasPrefix(route, "/snapshot/") ||
		strings.HasPrefix(route, "/sync/trigger/") ||
		strings.HasPrefix(route, "/delete-file/") ||
		route == "/games" ||
		route == playSessionsRoute ||
		route == lookRoute ||
		route == "/unpair" ||
		route == "/untrack" ||
		route == "/retrack" ||
		route == autoSyncRoute ||
		route == syncListRoute

	peer, pairedErr := w.engine.Store.GetPeer(from)
	isPaired := pairedErr == nil

	if requiresPairing && !isPaired {
		w.engine.Log("warn", fmt.Sprintf("blocked %s from unpaired WAN peer %s", route, from))
		return 401, map[string]string{"error": "Unauthorized: Requesting peer is not paired."}
	}

	// Being paired is a claim, not proof: "from" is written by the sender and
	// the relay does not check it, while the room publishes every device's
	// paired peer IDs. Requests that read or destroy save data have to prove
	// the sender holds the key pinned at pairing. See requestauth.go.
	if requiresPairing && isPaired {
		outcome, authErr := w.engine.verifyRequestAuth(peer, msg)
		switch outcome {
		case authRefused:
			w.engine.Log("warn", fmt.Sprintf("blocked %s from %s: %v", route, from, authErr))
			return 401, map[string]string{"error": "Unauthorized: Request failed authentication."}
		case authNotPossible:
			// Unproven: a pairing that holds no key, or one whose device has
			// not signed yet. These used to be let through, which is all an
			// attacker in the room needed: "from" is whatever the sender
			// writes, and the room tells everyone which IDs are paired
			// (CVE-2026-103398). Only unpairing still is — it gives nothing
			// away, and it is how such a pair is cleared up.
			if route != "/unpair" {
				w.engine.Log("warn", fmt.Sprintf(
					"refused %s from %q: it was not signed with the key from pairing. "+
						"Pairings made over the internet before 2.4.0 never kept one: unpair and pair the two devices again",
					route, peer.Name))
				return 401, map[string]string{"error": unsignedRefusal}
			}
		}
	}

	// Paused: no save data moves, this way or the other (see pause.go).
	if isTransferRoute(route) && w.engine.Pause.Paused() {
		return 503, pausedAnswer()
	}

	switch {
	case route == "/ping":
		settings, _ := w.engine.Store.GetSettings()
		return 200, map[string]any{"status": "ok", "deviceName": settings.DeviceName, "deviceType": settings.DeviceType}

	case route == "/handshake":
		// publicKey is decoded here for the same reason the LAN handler
		// decodes it, and its absence here was the whole of the bug: the
		// sender has always put a key in the handshake, and this struct
		// dropped it on the floor. A field the JSON decoder does not know
		// about is not an error, so nothing failed and nothing warned — the
		// pairing completed, looked identical, and had no shared secret.
		//
		// The consequence was exact and inverted: pairing on a LAN pinned a
		// key and encrypted traffic that never leaves the house, while
		// pairing over the internet pinned nothing and sent saves through
		// the relay in the clear, which is the one place sealing exists for.
		var body struct {
			PeerID     string `json:"peerId"`
			DeviceName string `json:"deviceName"`
			DeviceType string `json:"deviceType"`
			Port       int    `json:"port"`
			PublicKey  string `json:"publicKey"`
		}
		if err := json.Unmarshal(msg.Body, &body); err != nil || body.PeerID == "" {
			return 400, map[string]string{"error": "peerId is required"}
		}
		w.engine.Pairing.RecordIncoming(pairing.IncomingRequest{
			PeerID: body.PeerID, DeviceName: body.DeviceName,
			DeviceType: orDefault(body.DeviceType, "desktop"),
			Address:    "relay", Port: body.Port, IsWan: true,
			PublicKey: body.PublicKey,
		})
		w.engine.notifyPeerUpdate()
		return 200, map[string]any{"status": "pending", "message": "Pairing request received via WAN. Waiting for approval."}

	case route == "/approve-confirm":
		var body struct {
			PeerID     string `json:"peerId"`
			DeviceName string `json:"deviceName"`
			DeviceType string `json:"deviceType"`
			Port       int    `json:"port"`
			PublicKey  string `json:"publicKey"`
		}
		if err := json.Unmarshal(msg.Body, &body); err != nil || body.PeerID == "" {
			return 400, map[string]string{"error": "peerId is required"}
		}
		// Paired is decided by the id being confirmed, not the message's
		// sender field — the two are both the sender's to write, and need not
		// agree.
		existing, existingErr := w.engine.Store.GetPeer(body.PeerID)
		if !w.engine.Pairing.ValidateConfirm(body.PeerID, "relay", body.Port, false) {
			if existingErr != nil {
				w.engine.Log("warn", "blocked unsolicited WAN approve-confirm from "+body.PeerID)
				return 400, map[string]string{"error": "Pairing confirmation rejected: no matching handshake initiated."}
			}
			status, text := w.engine.reconfirmWithoutHandshake(existing, body.PublicKey, "the relay")
			if status != 200 {
				return status, map[string]string{"error": text}
			}
			return 200, map[string]any{"success": true, "message": text}
		}
		w.engine.Pairing.TakeIncoming(body.PeerID)
		if err := w.engine.Store.UpsertPeer(store.Peer{
			ID: body.PeerID, Name: body.DeviceName, DeviceType: orDefault(body.DeviceType, "desktop"),
			Address: "relay", Port: body.Port, Status: "online", LastSeenMs: time.Now().UnixMilli(),
		}); err != nil {
			return 500, map[string]string{"error": err.Error()}
		}
		// Pinned after the row exists and separately from it, matching the
		// LAN handler: a key written through UpsertPeer would be blanked by
		// the next ordinary status update.
		if body.PublicKey != "" {
			if err := w.engine.Store.SetPeerPublicKey(body.PeerID, body.PublicKey); err != nil {
				w.engine.Log("warn", fmt.Sprintf(
					"could not pin %q's encryption key, so syncs with it stay unencrypted: %v",
					body.DeviceName, err))
			} else {
				// This message arrived before there was a key to check it
				// with, so it was let through unauthenticated — correctly,
				// since the key it carries is the one needed to check it.
				// Now that the key is pinned, check it retrospectively.
				//
				// Worth the second pass for one reason: encryption only turns
				// on once a peer has proved it can decrypt, and without this
				// the proof waits for the peer's next message. That leaves the
				// first request after pairing — a manifest, which names every
				// file in the save — travelling in the clear through a room
				// that may have anyone in it. Verifying here means a pairing
				// is encrypted from its first byte instead of its second
				// exchange.
				w.engine.latchIfAuthentic(body.PeerID, msg)
			}
		}
		w.engine.notifyPeerUpdate()
		return 200, map[string]any{"success": true, "message": "Pairing confirmed."}

	case route == "/unpair":
		// The sender is unpairing ITSELF. Acted on msg.From — the identity
		// the authentication above just proved — and never on a peer ID
		// named in the body: a signed request from one paired device could
		// otherwise unpair a different one, and the body is whatever the
		// sender chose to write there.
		_ = w.engine.Store.UnpairPeer(from)
		w.engine.notifyPeerUpdate()
		return 200, map[string]any{"success": true, "message": "Unpaired successfully."}

	case route == "/untrack", route == "/retrack":
		// Signed replacements for the bare untrack-notify / retrack-notify
		// frames, which carried no proof of who sent them. Those frames are
		// still accepted from a peer that has never authenticated — an older
		// build — and refused from one that has; see the notify cases in
		// handleMessage. This is the path every current build takes.
		var body struct {
			GameID string `json:"gameId"`
			At     int64  `json:"at"`
		}
		_ = json.Unmarshal(msg.Body, &body)
		if body.GameID == "" {
			return 400, map[string]string{"error": "gameId is required"}
		}
		if route == "/untrack" {
			w.engine.applyPeerUntrack(body.GameID, body.At)
		} else {
			w.engine.applyPeerRetrack(body.GameID, body.At)
		}
		return 200, map[string]any{"success": true}

	case route == autoSyncRoute:
		var body autoSyncNotice
		if err := json.Unmarshal(msg.Body, &body); err != nil || body.GameID == "" || body.On == nil {
			return 400, map[string]string{"error": "gameId and on are required"}
		}
		w.engine.applyPeerAutoSync(from, body)
		return 200, map[string]any{"success": true}

	case route == syncListRoute:
		var body syncListNotice
		if err := json.Unmarshal(msg.Body, &body); err != nil || body.GameID == "" || body.List == nil {
			return 400, map[string]string{"error": "gameId and list are required"}
		}
		w.engine.applyPeerSyncList(from, body)
		return 200, map[string]any{"success": true}

	case route == "/games":
		return 200, w.engine.PeerGameList()

	case route == lookRoute:
		return 200, w.engine.lookForPeers()

	case route == playSessionsRoute:
		var body playSessionsRequest
		if len(msg.Body) > 0 {
			if err := json.Unmarshal(msg.Body, &body); err != nil {
				return 400, map[string]string{"error": "since is required"}
			}
		}
		reply, err := w.engine.playSessionsSince(body.Since)
		if err != nil {
			return 500, map[string]string{"error": "play sessions could not be read"}
		}
		return 200, reply

	case strings.HasPrefix(route, "/manifest/"):
		return w.serveManifest(route, msg.Body, msg.From)

	case strings.HasPrefix(route, "/blocks/"):
		return w.serveBlocks(route, msg.Body)

	case strings.HasPrefix(route, "/delete-file/"):
		return w.serveDeleteFile(route, msg.Body, msg.From)

	case strings.HasPrefix(route, "/snapshot/"):
		return w.serveSnapshotDownload(route)

	case strings.HasPrefix(route, "/app-binary"):
		if !isPaired {
			return 401, map[string]string{"error": "Unauthorized: Requesting peer is not paired."}
		}
		return serveAppBinaryChunk(route)

	case strings.HasPrefix(route, "/sync/trigger/"):
		gameID := route[strings.LastIndex(route, "/")+1:]
		w.engine.Sync.NoteTriggered(gameID, from) // syncengine/pushloop.go
		w.engine.GoSync(func(ctx context.Context) {
			syncCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
			defer cancel()
			if _, err := w.engine.SyncGame(syncCtx, gameID); err != nil && !errors.Is(err, syncengine.ErrPaused) && !errors.Is(err, syncengine.ErrHeld) {
				w.engine.Log("warn", fmt.Sprintf("WAN-triggered sync %s: %v", gameID, err))
			}
		})
		return 200, map[string]any{"success": true, "message": "Sync triggered."}

	default:
		return 404, map[string]string{"error": "Endpoint not supported over WAN."}
	}
}

// peerID is the relay sender, needed only to record who is waiting when this
// device is set to ask before tracking an unknown game.
func (w *WanClient) serveManifest(route string, body json.RawMessage, peerID string) (int, any) {
	u, err := url.Parse(route)
	if err != nil {
		return 400, map[string]string{"error": "bad route"}
	}
	gameID := u.Path[strings.LastIndex(u.Path, "/")+1:]

	// The game's details come in the sealed body. A peer on an earlier
	// build still sends them as query parameters on the route, so those are
	// read when the body carries nothing — the body is the thing this side
	// unsealed, so it is trusted first.
	query := manifestQueryFromURL(u.Query())
	if len(body) > 0 {
		var b struct {
			Name     string `json:"name"`
			SavePath string `json:"savePath"`
			IsFile   bool   `json:"isFile"`
			AppID    string `json:"appId"`
			CoverURL string `json:"coverUrl"`
			Held     string `json:"held"`

			NewFolders []string        `json:"newFolders"`
			AutoSync   *store.AutoSync `json:"autoSync"`
		}
		if json.Unmarshal(body, &b) == nil && (b.Name != "" || b.SavePath != "") {
			query = manifestGameQuery{Name: b.Name, SavePath: b.SavePath, IsFile: b.IsFile, AppID: b.AppID, CoverURL: b.CoverURL, Held: b.Held, NewFolders: b.NewFolders, AutoSync: b.AutoSync}
		}
	}

	// Same auto-track + cover-backfill behavior as the LAN route — relay
	// peers were previously auto-tracked without cover art, which is why
	// covers didn't propagate between WAN-paired devices.
	// Over the relay, the request's MAC proved the sender (routeRequest).
	game, err := w.engine.ensureManifestGame(gameID, query, peerID, peerID)
	if err != nil {
		return 404, map[string]string{"error": err.Error()}
	}
	w.engine.Sync.TakeAutoSync(game.ID, peerID, query.AutoSync) // autosync.go
	if w.engine.holdingBack(game) {
		w.engine.settleNewFolder(game.ID)
		return 404, map[string]string{"error": syncengine.HeldMessage}
	}
	if why := w.engine.Sync.WithholdFrom(game.ID, peerID, query.NewFolders); why != "" {
		w.engine.settleNewFolder(game.ID)
		return 404, map[string]string{"error": why}
	}
	if w.engine.Sync.PlayingHere(game.ID) {
		return 503, map[string]string{"error": syncengine.PlayingMessage}
	}
	// As on the LAN: a save a sync here is writing is not described
	// (syncengine/settle.go). Each request runs on its own goroutine, so the
	// wait does not hold up the relay traffic that finishes the write.
	readDone, ok := w.engine.holdForServing(context.Background(), game.ID)
	if !ok {
		return 503, map[string]string{"error": syncengine.SettlingMessage}
	}
	defer readDone()
	// And by the name of the branch it is of, as on the LAN.
	if now, err := w.engine.Store.GetGame(game.ID); err == nil {
		game = now
	}

	manifest, err := delta.BuildManifest(game.SavePath)
	if err != nil {
		return 500, map[string]string{"error": err.Error()}
	}
	// As on the LAN: a device whose save is one file is not described a
	// folder of other files here (syncengine/shape.go).
	if why := w.engine.Sync.ShapeClashForAsker(game.ID, game.SavePath, manifest, query.IsFile, query.SavePath); why != "" {
		w.engine.Log("warn", fmt.Sprintf("did not describe %q to a device that holds it as one file: %s", game.Name, why))
		return 409, map[string]string{"error": syncengine.ShapeMismatchMessage + " (" + why + ")"}
	}
	w.engine.Sync.NoteServed(game.ID, peerID, manifest) // syncengine/served.go
	resp := map[string]any{
		"gameId": gameID, "activeBranch": game.ActiveBranch, "manifest": manifest,
		"branchSince":       w.engine.Store.BranchSince(game.ID, game.ActiveBranch),
		"deletionConfirmed": w.engine.Sync.DeletionConfirmed(game.ID),
		"autoSync":          w.engine.Sync.AutoSyncOf(game.ID),
		"syncList":          w.engine.Sync.SyncListOf(game.ID),
		"undecided":         w.engine.Sync.UndecidedAbout(game.ID, peerID),
	}
	if copies := w.engine.Sync.UndecidedCopies(game.ID, peerID); len(copies) > 0 {
		resp["undecidedCopies"] = copies
	}
	if given := w.engine.Sync.GivenNewFolders(game.ID, peerID); len(given) > 0 {
		resp["newFolders"] = given
	}
	if shape := syncengine.LocalShape(game.SavePath); shape != "" {
		resp["shape"] = shape
	}
	if query.Held != "" && w.engine.Sync.HeldState(game.ID, query.Held) {
		resp["heldYours"] = true
	}
	if agreed := w.engine.Sync.AgreedWith(game.ID, peerID); len(agreed) > 0 {
		resp["agreed"] = agreed
	}
	resp["takesDeletions"] = ServedProto() >= syncengine.ProtoMultiRoot
	if gone := w.engine.Sync.ToDeleteBy(game.ID, peerID, manifest); len(gone) > 0 {
		resp["toDelete"] = gone
	}
	// The relay carries the main save folder only, so a game with others is
	// described in part.
	extra, rootsErr := w.engine.Store.GameRootPaths(game.ID)
	if rec := w.engine.Sync.SaveRecordFor(game.ID, manifest, rootsErr == nil && len(extra) == 0); rec != nil {
		resp["saveRecord"] = rec
	}
	if latest, err := w.engine.Snapshots.LatestSnapshot(gameID, ""); err == nil {
		resp["latestSnapshot"] = syncengine.SnapshotInfo{ID: latest.ID, Timestamp: latest.Timestamp, Comment: latest.Comment}
	} else {
		resp["latestSnapshot"] = nil
	}
	return 200, resp
}

func (w *WanClient) serveBlocks(route string, rawBody json.RawMessage) (int, any) {
	gameID := route[strings.LastIndex(route, "/")+1:]
	var body struct {
		RelPath      string   `json:"relPath"`
		BlockIndices []int    `json:"blockIndices"`
		BlockSize    int      `json:"blockSize"`
		Encodings    []string `json:"encodings"`
	}
	if err := json.Unmarshal(rawBody, &body); err != nil || body.RelPath == "" {
		return 400, map[string]string{"error": "relPath is required"}
	}

	game, err := w.engine.trackedGameForPeer(gameID)
	if err != nil {
		return 404, map[string]string{"error": "Game not found."}
	}
	if !delta.IsSafePath(game.SavePath, body.RelPath) {
		return 403, map[string]string{"error": "Access denied: path traversal attempt detected."}
	}

	// Resolved, not joined: this device's manifest advertises the agreed
	// (composed) spelling, while the file on this disk may be stored
	// decomposed — a macOS save. Joining the key verbatim would fail to
	// find the very file this device just offered.
	fullPath := delta.LocalNameFor(game.SavePath, body.RelPath)
	if isFile, _ := delta.ResolveLocalSaveFilePath(game.SavePath); isFile {
		fullPath = game.SavePath
	}
	blocks, err := delta.ReadBlocks(fullPath, body.BlockIndices, body.BlockSize)
	if os.IsNotExist(err) {
		return 404, map[string]string{"error": syncengine.FileGoneMessage}
	}
	if err != nil {
		return 500, map[string]string{"error": err.Error()}
	}
	out := encodeBlocks(blocks, wantsGzip(body.Encodings))
	return 200, map[string]any{"relPath": body.RelPath, "blocks": out}
}

// serveDeleteFile applies a deletion a peer asked for over the relay.
//
// fromPeerID is who asked. It is needed because applying the deletion changes
// this device without any sync having run, so the merge-base for that peer is
// left describing a state that still holds the deleted file — and a base
// behind both sides turns the next ordinary one-sided edit into a conflict on
// a save nobody else touched. The relay path matters more than the LAN one
// here: devices syncing over the internet are the ones far enough apart for
// the stale window to be noticed.
func (w *WanClient) serveDeleteFile(route string, rawBody json.RawMessage, fromPeerID string) (int, any) {
	gameID := route[strings.LastIndex(route, "/")+1:]
	var body struct {
		RelPath string `json:"relPath"`
	}
	if err := json.Unmarshal(rawBody, &body); err != nil || body.RelPath == "" {
		return 400, map[string]string{"error": "relPath is required."}
	}
	game, err := w.engine.trackedGameForPeer(gameID)
	if err != nil {
		return 404, map[string]string{"error": "Game not found."}
	}
	if w.engine.Sync.PlayingHere(game.ID) {
		return 503, map[string]string{"error": syncengine.PlayingMessage}
	}
	if !delta.IsSafePath(game.SavePath, body.RelPath) {
		return 403, map[string]string{"error": "invalid path"}
	}
	var peer syncengine.Peer
	if p, err := w.engine.Store.GetPeer(fromPeerID); err == nil {
		peer = syncengine.Peer{ID: p.ID, Name: p.Name, Address: p.Address, Port: p.Port, IsWan: p.Address == "relay"}
	}
	if !w.engine.deleteForPeer(game.ID, "", game.SavePath, body.RelPath, peer) {
		return 409, map[string]string{"error": notSharedMessage}
	}
	return 200, map[string]any{"success": true}
}

func (w *WanClient) serveSnapshotDownload(route string) (int, any) {
	parts := strings.Split(strings.Trim(route, "/"), "/")
	if len(parts) < 3 {
		return 400, map[string]string{"error": "bad route"}
	}
	snapshotID := parts[len(parts)-1]

	snap, err := w.engine.Store.GetSnapshot(snapshotID)
	if err != nil {
		return 404, map[string]string{"error": "Snapshot ZIP file not found."}
	}
	archive, done, err := snapshot.OpenArchive(snap.ZipPath)
	if err != nil {
		return 404, map[string]string{"error": "Snapshot ZIP file not found."}
	}
	raw, err := os.ReadFile(archive)
	done()
	if err != nil {
		return 404, map[string]string{"error": "Snapshot ZIP file not found."}
	}
	return 200, map[string]any{
		"snapshotId": snapshotID,
		"base64Data": base64.StdEncoding.EncodeToString(raw),
		"fileName":   snapshotID + ".zip",
	}
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

// acceptBareNotify decides whether an unsigned notify frame may act.
//
// Only from a paired peer, and only one that has never authenticated a
// request — the latch every other unauthenticated path applies. A peer that
// has proved it holds its key sends these as signed requests now, so a bare
// frame in its name is either a downgraded device or a forgery, and in
// neither case should it be able to unpair devices or untrack games.
func (w *WanClient) acceptBareNotify(msg RelayMessage, kind string) (store.Peer, bool) {
	peer, err := w.engine.Store.GetPeer(msg.From)
	if err != nil {
		return store.Peer{}, false
	}
	if peer.AuthVerifiedMs > 0 {
		w.engine.Log("warn", fmt.Sprintf(
			"refused an unsigned %s claiming to be %q, which authenticates its requests — "+
				"a current build sends this signed, so this was not it", kind, peer.Name))
		return store.Peer{}, false
	}
	return peer, true
}
