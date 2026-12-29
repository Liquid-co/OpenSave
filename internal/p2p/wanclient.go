package p2p

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/opensave/opensave/internal/e2ee"
	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/version"
)

const (
	wanHeartbeatInterval = 3 * time.Second
	wanReconnectDelay    = 5 * time.Second
	wanRequestTimeout    = 30 * time.Second
	wanPeerExpiry        = 20 * time.Second

	// wanPresenceWriteEvery is how often a peer that stays online has its
	// last-seen time written. Well inside wanPeerExpiry, so a peer that keeps
	// sending is never expired between two writes.
	wanPresenceWriteEvery = 5 * time.Second

	// wanReconnectMaxDelay caps the exponential backoff. A relay that is
	// genuinely down must not be hammered every 5s forever, and when it is
	// merely cycling, every client in every room would otherwise pile onto
	// the cold instance at the same instant.
	wanReconnectMaxDelay = 60 * time.Second

	// wanKeepWarmInterval is how often a connected client pokes the relay's
	// /health over plain HTTP. Hosts that idle a service out (Render's free
	// tier sleeps after ~15 quiet minutes) count inbound *requests*, and
	// frames on an already-established WebSocket don't appear to qualify —
	// so the heartbeat above keeps the socket alive while the instance
	// underneath it still goes to sleep and drops everyone. A real request
	// every few minutes is what actually resets that timer, and one online
	// client keeps the room warm for all of them.
	wanKeepWarmTimeout = 30 * time.Second

	// wanOutageReportAfter is how long the relay must stay unreachable before
	// the drop is worth telling the user about. Below this it's a blip that
	// reconnect already handled.
	wanOutageReportAfter = 45 * time.Second

	// wanColdStartGrace is that threshold for the very first connection,
	// before this client has ever reached the relay.
	//
	// A host that sleeps an idle instance — Render's free tier does, after
	// ~15 quiet minutes — takes the better part of a minute to serve its
	// first request again, and the first device to join a quiet room pays
	// that wait. At 45s the backoff has typically had three goes and the
	// warning fires seconds before the connection succeeds, so a routine
	// wake-up gets announced as a fault. Once a connection has been made,
	// a drop means something actually changed, and the shorter threshold
	// applies again.
	wanColdStartGrace = 90 * time.Second
)

// wanKeepWarmInterval is how often a live connection pokes /health.
const wanKeepWarmInterval = 4 * time.Minute

// RelayMessage is the WAN relay wire envelope, matching wan-client.js.
type RelayMessage struct {
	Type        string          `json:"type"`
	To          string          `json:"to,omitempty"`
	From        string          `json:"from,omitempty"`
	MsgID       string          `json:"msgId,omitempty"`
	Route       string          `json:"route,omitempty"`
	Method      string          `json:"method,omitempty"`
	Body        json.RawMessage `json:"body,omitempty"`
	Status      int             `json:"status,omitempty"`
	Data        json.RawMessage `json:"data,omitempty"`
	DeviceName  string          `json:"deviceName,omitempty"`
	DeviceType  string          `json:"deviceType,omitempty"`
	Port        int             `json:"port,omitempty"`
	Games       json.RawMessage `json:"games,omitempty"`
	PairedPeers []string        `json:"pairedPeers,omitempty"`
	GameID      string          `json:"gameId,omitempty"`
	EventType   string          `json:"eventType,omitempty"`
	AppVersion  string          `json:"appVersion,omitempty"`
	BuildTimeMs int64           `json:"buildTimeMs,omitempty"`
	EventData   json.RawMessage `json:"data2,omitempty"` // unused; sync-event reuses Data
	// Run is another one each time OpenSave starts on the sender (peerRestarted).
	Run string `json:"run,omitempty"`

	// Request authentication. Proves the sender holds the private half of the
	// key pinned when pairing completed, because "from" alone is whatever the
	// sender wrote and the relay does not check it.
	//
	// omitempty on all three: a build that does not send them produces the
	// same JSON as before, and one that does not understand them ignores the
	// extra fields. See internal/e2ee/auth.go.
	Nonce  string `json:"nonce,omitempty"`
	AuthMs int64  `json:"authMs,omitempty"`
	Auth   string `json:"auth,omitempty"`

	// Sealed payloads. When set, these carry what Body and Data would have,
	// encrypted so only the paired peer can read them — the relay passes every
	// frame to every room member, so anyone holding the room code receives
	// them. Empty for a pairing with no shared key, which sends plaintext as
	// it always did. See payloadseal.go.
	SealedBody []byte `json:"sealedBody,omitempty"`
	SealedData []byte `json:"sealedData,omitempty"`
}

// pendingRequest is an outstanding request: where its answer goes, and who is
// entitled to give it.
type pendingRequest struct {
	ch     chan RelayMessage
	peerID string
	// gone is closed when the peer turns out to have restarted: it no longer
	// knows of the request.
	gone chan struct{}
}

// peerRun is a peer's RelayMessage.Run, and when it was first seen.
type peerRun struct {
	id string
	at time.Time
}

// WanPeer is a device seen in the relay room.
type WanPeer struct {
	ID         string `json:"id"`
	DeviceName string `json:"deviceName"`
	DeviceType string `json:"deviceType"`
	Address    string `json:"address"` // always "relay"
	Port       int    `json:"port"`
	IsWan      bool   `json:"isWan"`
	LastSeen   int64  `json:"lastSeen"`

	run string // its RelayMessage.Run
}

// WanClient maintains the relay room connection: presence, discovery,
// request/response RPC tunneling, and reconnection.
type WanClient struct {
	engine *Engine

	mu         sync.Mutex
	conn       *websocket.Conn
	state      string // disconnected | connecting | connected | error
	lastError  string
	discovered map[string]WanPeer
	// pending maps a request's id to where its answer goes, and to the peer
	// entitled to answer it.
	//
	// The peer is recorded because the relay broadcasts every message to the
	// whole room: the id alone identifies which request an answer belongs to,
	// not who is allowed to give it.
	pending map[string]pendingRequest

	runID string             // this device's RelayMessage.Run
	runs  map[string]peerRun // the peers'

	generation int // bumped on every (re)connect to invalidate stale loops
	stopped    bool
	cancelConn context.CancelFunc

	// failures counts consecutive failed connect attempts, driving the
	// reconnect backoff and deciding how loudly to report a drop. Reset the
	// moment a connection succeeds.
	failures int
	// downSince is when the current outage began, so a routine relay cycle
	// (back within seconds) can stay quiet while a real outage escalates.
	downSince time.Time

	// connectedTo is the relay URL this client has actually reached, and
	// targetURL the one it is dialling now. They differ before the first
	// success and after the relay is changed in settings — and in both cases
	// a slow connect is far more likely to be a sleeping instance waking up
	// than anything wrong. A plain "have we ever connected" flag would carry
	// over to a newly configured relay and lose that. See wanColdStartGrace.
	connectedTo string
	targetURL   string

	// staleWarned holds the peer IDs we have already reported as a likely
	// reinstall of a device we are still paired with, so the warning lands
	// once rather than on every hello.
	staleWarned map[string]bool
}

func newWanClient(e *Engine) *WanClient {
	return &WanClient{
		engine:      e,
		state:       "disconnected",
		discovered:  map[string]WanPeer{},
		pending:     map[string]pendingRequest{},
		staleWarned: map[string]bool{},
		runID:       fmt.Sprintf("%016x", rand.Uint64()),
		runs:        map[string]peerRun{},
	}
}

// Connect (re)establishes the relay connection based on current settings.
// An empty sync code disconnects.
func (w *WanClient) Connect() {
	settings, err := w.engine.Store.GetSettings()
	if err != nil {
		return
	}
	if settings.SyncCode == "" {
		w.Disconnect()
		return
	}

	// Last line, and the only one covering OPENSAVE_RELAY_URL: the environment
	// override is applied inside GetSettings, so it never passes through the
	// settings route or the CLI where this is otherwise checked. Refusing here
	// means no configuration path can quietly put save files on the wire in
	// the clear.
	if err := store.ValidateRelayURL(settings.RelayURL); err != nil {
		w.mu.Lock()
		w.state = "error"
		w.lastError = err.Error()
		w.mu.Unlock()
		w.engine.Log("error", "refusing to use this relay: "+err.Error())
		w.engine.notifyPeerUpdate()
		return
	}

	w.mu.Lock()
	w.stopped = false
	w.generation++
	gen := w.generation
	if w.cancelConn != nil {
		w.cancelConn()
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancelConn = cancel
	w.state = "connecting"
	w.lastError = ""
	w.mu.Unlock()

	// Let dashboards show "connecting…" immediately rather than a stale
	// disconnected/error state while the dial is in flight.
	w.engine.notifyPeerUpdate()

	go w.run(ctx, gen, settings)
}

// Disconnect closes the relay connection and marks WAN peers offline.
func (w *WanClient) Disconnect() {
	w.sayBye()
	w.mu.Lock()
	w.stopped = true
	w.generation++
	if w.cancelConn != nil {
		w.cancelConn()
		w.cancelConn = nil
	}
	// Dropped here, not left to connectionLost: that ignores a generation it
	// no longer owns, which after the increment above is this one, so the
	// closing socket stayed in place. Sends went on reaching it in the moment
	// before it closed, and a request waited out its full timeout instead of
	// failing at once as offline.
	w.conn = nil
	w.state = "disconnected"
	w.lastError = ""
	w.discovered = map[string]WanPeer{}
	w.staleWarned = map[string]bool{}
	w.failures = 0
	w.downSince = time.Time{}
	w.connectedTo = ""
	w.mu.Unlock()

	w.markWanPeersOffline()
	w.engine.notifyPeerUpdate()
}

// byeTimeout is how long closing waits for the goodbye to go out.
const byeTimeout = time.Second

// sayBye tells the room that this device is leaving it. The relay does not, and
// the others found out by its silence, twenty seconds later. Whatever they
// asked it meanwhile was waited for in full (peerLeft).
func (w *WanClient) sayBye() {
	w.mu.Lock()
	conn := w.conn
	w.mu.Unlock()
	if conn == nil {
		return
	}
	raw, err := json.Marshal(RelayMessage{Type: "bye", From: w.localPeerID(), Run: w.runID})
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), byeTimeout)
	defer cancel()
	_ = conn.Write(ctx, websocket.MessageText, raw)
}

func (w *WanClient) markWanPeersOffline() {
	peers, err := w.engine.Store.ListPeers()
	if err != nil {
		return
	}
	for _, p := range peers {
		if p.Address == "relay" && p.Status != "offline" {
			p.Status = "offline"
			_ = w.engine.Store.UpdatePeer(p)
		}
	}
}

func (w *WanClient) run(ctx context.Context, gen int, settings store.Settings) {
	wsURL := fmt.Sprintf("%s/?room=%s&device=%s",
		settings.RelayURL, url.QueryEscape(settings.SyncCode), url.QueryEscape(settings.DeviceName))

	// Announce the dial only when a human action prompted it. Retries during
	// an outage would otherwise repeat this line every few seconds.
	w.mu.Lock()
	firstAttempt := w.failures == 0
	w.targetURL = settings.RelayURL
	w.mu.Unlock()
	if firstAttempt {
		w.engine.Log("info", fmt.Sprintf("connecting to WAN relay %s (room %s)", settings.RelayURL, settings.SyncCode))
	}

	dialCtx, cancelDial := context.WithTimeout(ctx, 15*time.Second)
	conn, _, err := websocket.Dial(dialCtx, wsURL, nil)
	cancelDial()
	if err != nil {
		w.connectionLost(ctx, gen, "error", err.Error())
		return
	}
	conn.SetReadLimit(16 * 1024 * 1024) // block batches are ~1.5MB of base64 + overhead

	w.mu.Lock()
	if gen != w.generation {
		w.mu.Unlock()
		conn.Close(websocket.StatusNormalClosure, "superseded")
		return
	}
	w.conn = conn
	w.state = "connected"
	w.lastError = ""
	outage := w.downSince
	wasFirstConnect := w.connectedTo != settings.RelayURL
	w.connectedTo = settings.RelayURL
	w.failures = 0
	w.downSince = time.Time{}
	w.mu.Unlock()

	// Report the gap in proportion to how much it mattered. A relay that
	// cycles and comes back in a few seconds is routine and shouldn't read
	// as an incident in the activity log.
	switch {
	case outage.IsZero():
		w.engine.Log("success", "connected to WAN relay")
	case wasFirstConnect:
		// Never been connected, so this was not a reconnection — the relay
		// was asleep and took a moment to wake. Saying "offline" about a
		// host that was only idle reads as an incident that never happened.
		w.engine.Log("success", fmt.Sprintf("connected to WAN relay (it took %s to wake up)",
			time.Since(outage).Round(time.Second)))
	case time.Since(outage) > wanOutageReportAfter:
		w.engine.Log("success", fmt.Sprintf("reconnected to WAN relay after %s offline",
			time.Since(outage).Round(time.Second)))
	default:
		w.engine.Log("info", "WAN relay reconnected after a brief drop")
	}

	// Keep the relay host from idling this instance out from under us.
	go w.keepWarm(ctx, settings.RelayURL, wanKeepWarmInterval)

	// Announce presence.
	pairedIDs := w.pairedPeerIDs()
	w.send(RelayMessage{
		Type: "hello", From: w.localPeerID(),
		DeviceName: settings.DeviceName, DeviceType: settings.DeviceType, Port: settings.Port,
		PairedPeers: pairedIDs, Run: w.runID,
		AppVersion: version.Version, BuildTimeMs: version.BuildTimeMs(),
	})
	w.engine.notifyPeerUpdate()

	// Heartbeat + expiry sweeps.
	go func() {
		ticker := time.NewTicker(wanHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s, err := w.engine.Store.GetSettings()
				if err != nil {
					continue
				}
				w.send(RelayMessage{
					Type: "ping", From: w.localPeerID(), Run: w.runID,
					DeviceName: s.DeviceName, DeviceType: s.DeviceType, Port: s.Port,
					AppVersion: version.Version, BuildTimeMs: version.BuildTimeMs(),
				})
				w.expireStalePeers()
			}
		}
	}()

	// Read loop.
	for {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			w.connectionLost(ctx, gen, "disconnected", "")
			return
		}
		var msg RelayMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		w.handleMessage(ctx, msg)
	}
}

// keepWarmURL turns the relay's WebSocket URL into the http(s) origin its
// /health endpoint lives on.
func keepWarmURL(relayURL string) string {
	base := strings.TrimSuffix(relayURL, "/")
	switch {
	case strings.HasPrefix(base, "wss://"):
		base = "https://" + strings.TrimPrefix(base, "wss://")
	case strings.HasPrefix(base, "ws://"):
		base = "http://" + strings.TrimPrefix(base, "ws://")
	}
	return base + "/health"
}

// keepWarm pings the relay's /health over HTTP for as long as this
// connection lives. See wanKeepWarmInterval for why the WebSocket traffic
// alone isn't enough. Failures are ignored: the read loop is what actually
// decides the connection is gone, and a failed poke shouldn't produce a
// second, redundant error in the log.
//
// The interval is a parameter rather than read from the package var: this
// runs in its own goroutine that nothing joins, so a test overriding a
// shared var would be writing it while this goroutine reads it.
func (w *WanClient) keepWarm(ctx context.Context, relayURL string, interval time.Duration) {
	url := keepWarmURL(relayURL)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	client := &http.Client{Timeout: wanKeepWarmTimeout}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				return // malformed relay URL: retrying won't fix it
			}
			resp, err := client.Do(req)
			if err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}
		}
	}
}

// reconnectDelay backs off exponentially with jitter: ~5s, 10s, 20s, 40s,
// then capped. The jitter matters because a relay restart drops every client
// in every room simultaneously — without it they all retry in lockstep and
// stampede the instance while it is still cold.
func reconnectDelay(failures int) time.Duration {
	delay := wanReconnectDelay << min(failures, 8) // avoid overflowing the shift
	if delay > wanReconnectMaxDelay {
		delay = wanReconnectMaxDelay
	}
	jitter := time.Duration(rand.Int63n(int64(delay / 2)))
	return delay/2 + jitter
}

// connectionLost schedules a reconnect unless the client was stopped.
func (w *WanClient) connectionLost(ctx context.Context, gen int, state, errMsg string) {
	w.mu.Lock()
	if gen != w.generation {
		w.mu.Unlock()
		return
	}
	w.conn = nil
	w.state = state
	w.lastError = errMsg
	stopped := w.stopped
	if w.downSince.IsZero() {
		w.downSince = time.Now()
	}
	failures := w.failures
	w.failures++
	downFor := time.Since(w.downSince)
	reportAfter := wanOutageReportAfter
	if w.connectedTo != w.targetURL {
		reportAfter = wanColdStartGrace
	}
	w.mu.Unlock()

	w.engine.notifyPeerUpdate()
	if stopped {
		return
	}

	delay := reconnectDelay(failures)

	// Hosts that sleep an idle instance drop every client on a routine cycle,
	// so the first few drops are expected and reconnect handles them silently.
	// Escalate only once the relay has actually stayed away.
	switch {
	case errMsg != "" && strings.Contains(errMsg, "unknown authority"):
		// A certificate from nobody this device trusts: something between it
		// and the relay is answering in the relay's place — a network's
		// sign-in page, or a filter that inspects secure connections. The
		// clock is not the cause (that fails as "expired" or "not yet
		// valid"), and saying so sent people to check the wrong thing.
		w.engine.Log("warn", "WAN relay error: "+errMsg+
			" — something on this network is answering in the relay's place (a sign-in page, or a filter that inspects secure connections); retrying automatically")
	case errMsg != "" && (strings.Contains(errMsg, "x509") || strings.Contains(errMsg, "certificate")):
		// Other x509 failures against a healthy relay are almost always
		// transient (free-tier relay waking up serving a stale cert) or a
		// wrong local clock — say so instead of leaving a scary bare TLS error.
		w.engine.Log("warn", "WAN relay error: "+errMsg+
			" — the relay may still be waking up (retrying automatically); if this persists, check this device's date & time")
	case downFor > reportAfter:
		msg := fmt.Sprintf("WAN relay unreachable for %s; still retrying (every %s)",
			downFor.Round(time.Second), delay.Round(time.Second))
		if errMsg != "" {
			msg += ": " + errMsg
		}
		w.engine.Log("warn", msg)
	default:
		// Routine drop. Stay silent on the way down — the reconnect below
		// logs the outcome, so a cycle costs one line instead of three.
	}

	select {
	case <-ctx.Done():
		// canceled by a newer Connect()/Disconnect(); they own the state now
	case <-time.After(delay):
		w.Connect()
	}
}

func (w *WanClient) send(msg RelayMessage) {
	w.mu.Lock()
	conn := w.conn
	w.mu.Unlock()
	if conn == nil {
		return
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = conn.Write(ctx, websocket.MessageText, raw)
}

// SendRelayMessage exposes raw sends for the WAN transport / conflict
// resolution paths.
func (w *WanClient) SendRelayMessage(msg RelayMessage) { w.send(msg) }

// buildRequest assembles a request frame: payload sealed, whole thing
// authenticated, ready to go on the wire.
//
// This is a single function on purpose. It used to be inline in Request, and
// so the one caller that did not go through Request — the push trigger, which
// wants no reply and so had its own bare send — was silently exempt from both.
// The receiving side refuses an unsigned request from a peer that has
// authenticated before, which is the correct rule and made that trigger
// disappear: every push over the relay arrived only when the receiver's own
// periodic reconcile happened to come round, up to a minute later. Anything
// shaped like a request has to be built here.
//
// authKey signs with a key the caller already has; nil derives it from the
// paired peer's record, which is every caller but one — the goodbye to a
// device already unpaired, whose record is gone (see farewell.go).
func (w *WanClient) buildRequest(peerID, msgID, route, method string, rawBody json.RawMessage, authKey []byte) RelayMessage {
	msg := RelayMessage{
		Type: "request", To: peerID, From: w.localPeerID(),
		MsgID: msgID, Route: route, Method: method,
	}
	// Seal the payload if this pairing has a key, so the rest of the room
	// receives ciphertext rather than the save. The key exchange itself is
	// the one thing that cannot be sealed — see isKeyExchangeRoute.
	if sealed, ok := w.engine.sealForPeer(peerID, rawBody); ok && !isKeyExchangeRoute(route) {
		msg.SealedBody = sealed
	} else {
		msg.Body = rawBody
	}
	// Then authenticate what is actually on the wire. MAC over the sealed
	// bytes, not the plaintext, so the receiver can check a message before
	// decrypting it rather than having to touch unverified ciphertext first.
	//
	// A peer paired before key exchange existed has nothing to derive from and
	// the request goes out as it always did — the receiving side knows that
	// and does not demand a MAC that could never have been sent.
	key, keyErr := authKey, error(nil)
	if key == nil {
		key, keyErr = w.engine.requestAuthKey(peerID)
	}
	if keyErr == nil {
		if nonce, nonceErr := e2ee.NewNonce(); nonceErr == nil {
			msg.Nonce = nonce
			msg.AuthMs = time.Now().UnixMilli()
			msg.Auth = e2ee.RequestMAC(key, msg.From, msg.To, route, method,
				wireBody(msg.SealedBody, msg.Body), nonce, msg.AuthMs)
		} else {
			w.engine.Log("warn", "could not generate a request nonce: "+nonceErr.Error())
		}
	}
	return msg
}

// buildSyncEvent assembles a report of how a sync goes: built as the request
// for syncEventRoute, so it is sealed and signed as one, and then put in the
// frame every build knows reports by. A build before 2.5.1 reads it as it
// always did and passes over the signature.
func (w *WanClient) buildSyncEvent(peerID, gameID, eventType string, raw json.RawMessage) RelayMessage {
	req := w.buildRequest(peerID, "", syncEventRoute+gameID, eventType, raw, nil)
	return RelayMessage{
		Type: "sync-event", To: req.To, From: req.From,
		GameID: gameID, EventType: eventType,
		SealedData: req.SealedBody, Data: req.Body,
		Nonce: req.Nonce, AuthMs: req.AuthMs, Auth: req.Auth,
	}
}

// Notify sends a request that expects no reply.
//
// Same frame as Request builds, minus the MsgID that a response would be
// matched against — so it is sealed and authenticated like everything else.
func (w *WanClient) Notify(peerID, route, method string, body any) {
	if msg, ok := w.PrepareNotify(peerID, route, method, body); ok {
		w.send(msg)
	}
}

// PrepareNotify builds a reply-less request without sending it.
//
// For the one caller that has to sign a message and then destroy the key it
// signed with: unpairing removes the peer record, and the key lives in it. A
// goodbye built after the record is gone goes out unsigned, and a peer that
// has seen this device authenticate before refuses it — correctly, and so the
// unpair never registers there. Build first, delete, then send.
func (w *WanClient) PrepareNotify(peerID, route, method string, body any) (RelayMessage, bool) {
	var rawBody json.RawMessage
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			w.engine.Log("warn", "could not encode a notification for "+peerID+": "+err.Error())
			return RelayMessage{}, false
		}
		rawBody = raw
	}
	return w.buildRequest(peerID, "", route, method, rawBody, nil), true
}

// Request performs an HTTP-shaped RPC against a peer through the relay.
func (w *WanClient) Request(ctx context.Context, peerID, route, method string, body any) (json.RawMessage, error) {
	status, data, err := w.exchange(ctx, peerID, route, method, body, nil)
	if err != nil {
		return nil, err
	}
	if status >= 200 && status < 300 {
		return data, nil
	}
	if isPausedRefusal(status, data) {
		return nil, syncengine.ErrPeerPaused
	}
	var errBody struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(data, &errBody)
	if errBody.Error == "" {
		errBody.Error = fmt.Sprintf("WAN request returned status %d", status)
	}
	return nil, fmt.Errorf("%s", errBody.Error)
}

// replyWaitKey carries how long a request may wait for its reply; see
// withReplyWait.
type replyWaitKey struct{}

// withReplyWait lets the requests made with ctx wait up to d for their reply
// instead of wanRequestTimeout: for an answer that legitimately takes longer,
// such as a payload sized to the save data it moves, or a peer that holds its
// answer while a sync is writing the save.
func withReplyWait(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, replyWaitKey{}, d)
}

// replyWait is how long a request waits for its reply: wanRequestTimeout, or
// longer when the caller asked for it with withReplyWait — and never the
// caller's whole deadline. The relay drops frames for a client that can't keep
// up (relay/server.go), and a sync runs under a 30-minute deadline: a request
// or reply that was dropped then stalled the sync for half an hour instead of
// failing it after the timeout, to be retried.
func replyWait(ctx context.Context) time.Duration {
	timeout := wanRequestTimeout
	if d, ok := ctx.Value(replyWaitKey{}).(time.Duration); ok && d > timeout {
		timeout = d
	}
	return timeout
}

// exchange sends one request and waits for its reply. err is for a reply
// that never came — the relay offline, a timeout — and a reply of any status
// is returned as one, so a caller can tell "refused" from "not delivered".
// authKey is as for buildRequest.
func (w *WanClient) exchange(ctx context.Context, peerID, route, method string, body any, authKey []byte) (int, json.RawMessage, error) {
	w.mu.Lock()
	if w.conn == nil {
		w.mu.Unlock()
		return 0, nil, fmt.Errorf("WAN relay connection is currently offline")
	}
	msgID := fmt.Sprintf("msg_%d_%06d", time.Now().UnixMilli(), rand.Intn(1_000_000))
	respCh, gone := make(chan RelayMessage, 1), make(chan struct{})
	w.pending[msgID] = pendingRequest{ch: respCh, peerID: peerID, gone: gone}
	w.mu.Unlock()

	defer func() {
		w.mu.Lock()
		delete(w.pending, msgID)
		w.mu.Unlock()
	}()

	var rawBody json.RawMessage
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rawBody = raw
	}

	w.send(w.buildRequest(peerID, msgID, route, method, rawBody, authKey))

	timeout := replyWait(ctx)

	select {
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	case <-time.After(timeout):
		return 0, nil, fmt.Errorf("WAN request timeout on route %s", route)
	case <-gone:
		return 0, nil, fmt.Errorf("the device closed before it answered %s", route)
	case resp := <-respCh:
		return resp.Status, resp.Data, nil
	}
}

// Status reports the room state for the dashboard's Internet Sync page.
func (w *WanClient) Status() map[string]any {
	settings, _ := w.engine.Store.GetSettings()

	w.mu.Lock()
	state := w.state
	lastError := w.lastError
	connected := w.conn != nil
	peers := make([]map[string]any, 0, len(w.discovered))
	now := time.Now().UnixMilli()
	for _, p := range w.discovered {
		_, pairedErr := w.engine.Store.GetPeer(p.ID)
		peers = append(peers, map[string]any{
			"id": p.ID, "deviceName": p.DeviceName, "deviceType": p.DeviceType,
			"address": p.Address, "port": p.Port, "isWan": true, "lastSeen": p.LastSeen,
			"paired": pairedErr == nil,
			"online": now-p.LastSeen < wanPeerExpiry.Milliseconds(),
		})
	}
	w.mu.Unlock()

	var errField any
	if lastError != "" {
		errField = lastError
	}
	return map[string]any{
		"enabled":     settings.SyncCode != "",
		"connected":   connected,
		"state":       state,
		"error":       errField,
		"relayUrl":    settings.RelayURL,
		"roomCode":    settings.SyncCode,
		"localPeerId": w.localPeerID(),
		"peers":       peers,
	}
}

// HasDiscovered reports whether a peer is currently present in the relay
// room — i.e. it has sent something within the expiry window. LAN discovery
// uses this to tell "this peer is gone" apart from "this peer left the LAN
// but is still reachable over the relay".
func (w *WanClient) HasDiscovered(id string) bool {
	cutoff := time.Now().Add(-wanPeerExpiry).UnixMilli()
	w.mu.Lock()
	defer w.mu.Unlock()
	p, ok := w.discovered[id]
	return ok && p.LastSeen >= cutoff
}

// DiscoveredWanPeers returns the current room members.
func (w *WanClient) DiscoveredWanPeers() []WanPeer {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]WanPeer, 0, len(w.discovered))
	for _, p := range w.discovered {
		out = append(out, p)
	}
	return out
}

func (w *WanClient) expireStalePeers() {
	cutoff := time.Now().Add(-wanPeerExpiry).UnixMilli()
	changed := false

	w.mu.Lock()
	for id, p := range w.discovered {
		if p.LastSeen < cutoff {
			delete(w.discovered, id)
			changed = true
		}
	}
	w.mu.Unlock()

	// Paired relay-routed peers go offline after silence too.
	peers, err := w.engine.Store.ListPeers()
	if err == nil {
		for _, p := range peers {
			if p.Address == "relay" && p.Status == "online" && p.LastSeenMs < cutoff {
				p.Status = "offline"
				_ = w.engine.Store.UpdatePeer(p)
				changed = true
			}
		}
	}
	if changed {
		w.engine.notifyPeerUpdate()
	}
}

func (w *WanClient) localPeerID() string {
	settings, err := w.engine.Store.GetSettings()
	if err != nil {
		return ""
	}
	return settings.NodeID
}

func (w *WanClient) pairedPeerIDs() []string {
	peers, err := w.engine.Store.ListPeers()
	if err != nil {
		return nil
	}
	ids := make([]string, len(peers))
	for i, p := range peers {
		ids[i] = p.ID
	}
	return ids
}

// Presence carries no game list.
//
// It used to: every hello and every 30-second ping broadcast, to everyone in
// the room, a map of every game this device tracks — the id (a slug of the
// name, so effectively the name), the active branch, the latest snapshot id
// and the manifest hash. Presence is the one message that cannot be sealed,
// because it is how devices find each other before any key exists. And
// nothing on the receiving side ever read it; it was carried over from the
// original JS client and consumed by no one. So the beta disclosed a full
// game library to every room member, in the clear, twice a minute, for
// nothing. The field stays in RelayMessage so an older peer's frames still
// decode; it is simply never filled.
