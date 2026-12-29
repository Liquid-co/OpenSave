// Package p2p wires peer discovery, pairing, the sync engine, and the
// /api/p2p/* peer protocol routes into one engine — the Go counterpart of
// src/daemon/p2p/index.js.
package p2p

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/opensave/opensave/internal/e2ee"
	"github.com/opensave/opensave/internal/p2p/discovery"
	"github.com/opensave/opensave/internal/p2p/pairing"
	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/syncpause"
)

// resyncRetryInterval is how often the failsafe re-attempts games whose
// sync was interrupted (e.g. the network dropped mid-transfer).
const resyncRetryInterval = 20 * time.Second

// reconcileEveryNTicks controls how often (in resyncRetryInterval ticks) a
// full reconcile runs — 3 × 20s = every 60s.
const reconcileEveryNTicks = 3

// firstReconcileAfter is when the first one runs. What was changed while
// OpenSave was closed, here or on the others, is mostly seen to as it starts
// (watcher catch-up, a peer coming online). What is not waited for the first
// routine check, a minute in.
const firstReconcileAfter = 10 * time.Second

// bgSyncShutdownGrace is how long Stop waits for cancelled background syncs
// to unwind. Long enough for a transfer to notice cancellation and close its
// files, short enough that quitting the app still feels immediate.
const bgSyncShutdownGrace = 5 * time.Second

// Engine owns all P2P state for one daemon.
type Engine struct {
	Store     *store.Store
	Snapshots *snapshot.Manager
	Sync      *syncengine.Engine
	Pairing   *pairing.Manager
	Discovery *discovery.Manager
	Wan       *WanClient
	RelayHost *RelayHost
	Log       func(level, msg string)
	// Pause is whether this device has paused syncing (see pause.go).
	Pause *syncpause.State
	// FirstCheckAfter overrides firstReconcileAfter where it is set: tests that
	// count on nothing syncing by itself wait as long as they always could.
	FirstCheckAfter time.Duration

	// OnPeerUpdate fires whenever peer/pairing state changes (dashboard
	// broadcast hook). May be nil.
	OnPeerUpdate func()

	// OnGamesUpdate fires when the game list changes on this device from a
	// peer action (e.g. auto-tracking a synced game, backfilling its cover).
	// May be nil.
	OnGamesUpdate func()
	// OnLookChanged fires when a paired device's look was taken (look.go).
	OnLookChanged func(store.SharedLook)

	// OnUntrackRequest / OnRetrackRequest fire when a paired peer tells us it
	// untracked or re-tracked a game, so this device mirrors the change
	// (remove + tombstone / clear tombstone) without re-notifying. Wired by
	// the daemon. May be nil.
	OnUntrackRequest func(gameID string)
	OnRetrackRequest func(gameID string)

	// OnAutoTracked fires when a game has just been tracked here because a
	// paired device asked for it (ensureManifestGame), so the daemon can give
	// it what tracking by hand does: a watch, and a first snapshot of what is
	// already in its folder. Without it the game had neither (GitHub #16).
	// Wired by the daemon. May be nil.
	OnAutoTracked func(game store.Game)

	// SwitchSaveFolder picks where a Switch save arriving from a peer belongs
	// on this device (presets.Scanner.SwitchSaveFolder). Wired by the daemon.
	// May be nil.
	SwitchSaveFolder func(titleID, translated string) string
	// KnownSaveLocation reports whether a folder is one this device can
	// vouch for as the named game's save folder: the only kind a game
	// arriving from a peer may be tracked at without the user's say-so (see
	// ensureManifestGame). Wired by the daemon; nil knows of nothing.
	KnownSaveLocation func(name, appID, path string) bool
	// OnGameOffered runs when a peer's game is offered rather than tracked,
	// so the daemon can look for its folder now instead of at the next
	// hourly scan. Wired by the daemon; may be nil.
	OnGameOffered func()

	// Failsafe: games whose last sync was interrupted (network error mid-
	// transfer) are queued here and retried automatically, no prompt, until
	// they complete.
	pendingMu     sync.Mutex
	pendingResync map[string]bool

	// gameOpMu guards gameOpAt and gameOpLocks. gameOpAt is the sender's
	// stamp of the newest untrack or retrack applied per game; gameOpLocks
	// serialises the operations themselves per game. See applyPeerUntrack.
	gameOpMu    sync.Mutex
	gameOpAt    map[string]int64
	gameOpLocks map[string]*sync.Mutex
	stopRetry   chan struct{}

	// Replay protection for authenticated relay requests. Lazily built so a
	// zero Engine (tests construct several) needs no extra setup.
	nonceOnce  sync.Once
	nonceCache *nonceCache

	// signsReports holds the devices that have sent a signed sync report since
	// OpenSave started, by ID, with the key they signed it with: an unsigned
	// one in their name is refused from then on (openSyncEvent). Not kept
	// across a restart, or a device that went back to an older version could
	// not report again until the two were paired anew.
	signsReports sync.Map

	// Goodbyes still owed to devices this one unpaired; see farewell.go.
	farewellMu sync.Mutex
	farewells  map[string]*farewell

	// Held while a request decides whether its peer has just come online, so
	// the several requests a returning device sends at once start one sync of
	// everything between them, not one each (requirePairedPeer).
	onlineMu sync.Mutex

	// Live per-peer app build info (version + build time) learned from
	// pings/hellos, powering the "update from this device" flow.
	buildMu    sync.Mutex
	peerBuilds map[string]PeerBuild

	// Consecutive failed pings per peer. One missed probe is not evidence
	// that a device has gone away — see offlineStrikes.
	pingMu     sync.Mutex
	pingMisses map[string]int
	// probeMu serializes PingPairedPeers rounds.
	probeMu sync.Mutex
	// answered holds the peers that answered a probe during this run, and
	// startedMs is when the run began (heardThisRun).
	answered  map[string]bool
	startedMs int64

	// Lineage refreshes already running after a peer-applied deletion, keyed
	// by game+peer. Deletions arrive one file at a time, and each one leaves
	// the merge-base needing to be re-derived — so clearing a save folder of
	// a hundred files would otherwise start a hundred manifest fetches of the
	// same peer at once, over the relay. One in flight per game+peer is
	// enough: the last deletion to finish is the one whose refresh matters.
	deleteRefreshMu sync.Mutex
	deleteRefresh   map[string]bool

	// newFolderAt is when settleNewFolder last started a sync of each game.
	newFolderMu sync.Mutex
	newFolderAt map[string]time.Time

	// reports are what a peer's state-carrying reports leave to be done once
	// they are answered (see handleSyncEvent).
	reports reportsRecorded

	// Lifecycle of background work this engine starts. Syncs triggered by a
	// peer appearing, or by the retry failsafe, used to run on
	// context.Background() and so outlived Stop entirely — leaving a partly
	// written save open while the process tore down around it. Stop cancels
	// this and waits for them.
	ctx      context.Context
	cancel   context.CancelFunc
	bgSyncWG sync.WaitGroup
	stopMu   sync.Mutex
	stopping bool
}

// GoSync runs a background sync tied to the engine's lifecycle, so shutdown
// can cancel it and wait for it to unwind. Work requested once shutdown has
// begun is dropped: a peer-triggered sync arriving as the app closes has
// nowhere to finish, and starting it would race the wait in Stop.
func (e *Engine) GoSync(fn func(ctx context.Context)) {
	e.stopMu.Lock()
	if e.stopping || e.ctx == nil {
		e.stopMu.Unlock()
		return
	}
	e.bgSyncWG.Add(1)
	e.stopMu.Unlock()

	go func() {
		defer e.bgSyncWG.Done()
		fn(e.ctx)
	}()
}

// StartDiscovery begins UDP LAN presence broadcasting. Paired peers seen
// on the LAN flip online (triggering auto-sync when they were offline);
// unseen peers age out to offline.
func (e *Engine) StartDiscovery() error {
	identity := func() discovery.Ping {
		settings, err := e.Store.GetSettings()
		if err != nil {
			return discovery.Ping{}
		}
		return discovery.Ping{
			NodeID:     settings.NodeID,
			DeviceName: settings.DeviceName,
			DeviceType: settings.DeviceType,
			Port:       settings.Port,
		}
	}

	e.Discovery = discovery.New(identity, discovery.Callbacks{
		OnPeerSeen: func(d discovery.Discovered, isNew bool) {
			peer, err := e.Store.GetPeer(d.ID)
			if err == nil {
				wasOffline := peer.Status != "online"
				peer.Address = d.Address
				peer.Port = d.Port
				peer.DeviceType = d.DeviceType
				peer.Status = "online"
				peer.LastSeenMs = d.LastSeen
				_ = e.Store.UpdatePeer(peer)
				if wasOffline {
					e.Log("info", fmt.Sprintf("paired peer %q appeared on LAN; auto-syncing", peer.Name))
					e.GoSync(func(ctx context.Context) { e.SyncAllGames(ctx) })
					e.notifyPeerUpdate()
				}
			} else if isNew {
				e.notifyPeerUpdate()
			}
		},
		OnExpired: func(d discovery.Discovered) {
			peer, err := e.Store.GetPeer(d.ID)
			if err == nil && peer.Status == "online" && peer.Address != "relay" {
				// A peer reachable both ways has its Address rewritten to the
				// LAN one by OnPeerSeen above, which quietly moves it out of
				// the relay heartbeat's care and into this callback's. If the
				// LAN sighting expires while the relay still has it in the
				// room, it is not offline — it just left the LAN. Hand it back
				// rather than reporting a live device as gone.
				if e.Wan != nil && e.Wan.HasDiscovered(d.ID) {
					peer.Address = "relay"
					peer.LastSeenMs = time.Now().UnixMilli()
				} else {
					peer.Status = "offline"
				}
				_ = e.Store.UpdatePeer(peer)
			}
			e.notifyPeerUpdate()
		},
	})
	return e.Discovery.Start()
}

// Stop shuts down discovery, the WAN client, and any hosted relay.
func (e *Engine) Stop() {
	e.pendingMu.Lock()
	if e.stopRetry != nil {
		close(e.stopRetry)
		e.stopRetry = nil
	}
	e.pendingMu.Unlock()
	if e.Discovery != nil {
		e.Discovery.Stop()
	}
	if e.Wan != nil {
		e.Wan.Disconnect()
	}
	if e.RelayHost != nil {
		e.RelayHost.Stop()
	}

	// Cancel background syncs and let them unwind before returning. A sync
	// interrupted mid-transfer holds the partly rebuilt file open; returning
	// while that is true means shutting down with a live handle on the user's
	// save directory.
	//
	// Bounded, because correctness here must not come at the cost of a hung
	// quit: a transfer stuck in a call that ignores cancellation would
	// otherwise keep the app alive for as long as its own timeout. Giving up
	// leaves a .opensave.tmp behind, which is already handled — manifests
	// exclude those and the walk garbage-collects stale ones.
	e.stopMu.Lock()
	e.stopping = true
	e.stopMu.Unlock()
	if e.cancel != nil {
		e.cancel()
	}
	done := make(chan struct{})
	go func() {
		e.bgSyncWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(bgSyncShutdownGrace):
		e.Log("warn", "a sync was still running at shutdown; leaving it to finish on the next start")
	}
}

// ApplyRelayHosting starts/stops the in-process relay to match settings.
func (e *Engine) ApplyRelayHosting(enabled bool, port int) {
	if e.RelayHost != nil {
		e.RelayHost.Apply(enabled, port)
	}
}

// New assembles a P2P engine with LAN + WAN transports routed per peer.
func New(s *store.Store, snaps *snapshot.Manager, logf func(level, msg string)) *Engine {
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{
		Store:     s,
		Snapshots: snaps,
		Pairing:   pairing.New(),
		Log:       logf,
		ctx:       ctx,
		cancel:    cancel,
		startedMs: time.Now().UnixMilli(),
	}
	e.Wan = newWanClient(e)
	e.RelayHost = NewRelayHost(logf)
	e.Sync = syncengine.New(s, snaps, &routingTransport{
		lan: &lanTransport{engine: e},
		wan: &wanTransport{wan: e.Wan},
	})
	e.Sync.Log = logf
	e.Sync.GiveSyncList = e.giveSyncList
	// Lets the queued follow-up ask who is reachable at the moment it runs,
	// instead of inheriting the peer list from whichever sync it queued
	// behind.
	e.Sync.OnlinePeers = e.OnlinePeers
	e.Pause = syncpause.New()
	e.Sync.Paused = e.Pause.Paused
	return e
}

// requestAuthKey derives the key this device and one peer use to authenticate
// requests to each other.
//
// Returns an error when the peer has no pinned public key — a pairing made
// before end-to-end encryption existed, or by a build without it. That is an
// ordinary state, not a fault: callers treat it as "this pair cannot
// authenticate yet" and fall back to the behaviour that came before. It is
// resolved by re-pairing the two devices.
func (e *Engine) requestAuthKey(peerID string) ([]byte, error) {
	peer, err := e.Store.GetPeer(peerID)
	if err != nil {
		return nil, err
	}
	return e.requestAuthKeyFor(peer)
}

func (e *Engine) requestAuthKeyFor(peer store.Peer) ([]byte, error) {
	if strings.TrimSpace(peer.PublicKey) == "" {
		return nil, fmt.Errorf("peer %s has no pinned public key", peer.ID)
	}
	theirPublic, err := e2ee.DecodeKey(peer.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("peer %s has an unreadable public key: %w", peer.ID, err)
	}
	id, err := e.Store.DeviceIdentity()
	if err != nil {
		return nil, fmt.Errorf("read this device's key: %w", err)
	}
	return e2ee.AuthKey(id.Private, theirPublic)
}

// OnlinePeers returns paired peers currently marked online, as sync-engine
// peer descriptors.
func (e *Engine) OnlinePeers() []syncengine.Peer {
	peers, err := e.Store.ListPeers()
	if err != nil {
		return nil
	}
	var online []syncengine.Peer
	for _, p := range peers {
		if p.Status == "online" {
			online = append(online, syncengine.Peer{
				ID: p.ID, Name: p.Name, Address: p.Address, Port: p.Port,
				IsWan: p.Address == "relay",
			})
		}
	}
	return online
}

// offlineStrikes is how many consecutive failed pings it takes before a
// paired device is called offline.
//
// Three, against a 3-second ping timeout on a probe that runs every few
// seconds: long enough that a transient stall does not evict a device that is
// still there, short enough that one genuinely gone is noticed in well under a
// minute. Recovery is not rationed — a single successful ping restores online
// immediately.
const offlineStrikes = 3

// notePingMiss records a failed probe and returns how many have now failed in
// a row for this peer.
func (e *Engine) notePingMiss(peerID string) int {
	e.pingMu.Lock()
	defer e.pingMu.Unlock()
	if e.pingMisses == nil {
		e.pingMisses = map[string]int{}
	}
	e.pingMisses[peerID]++
	return e.pingMisses[peerID]
}

// clearPingMisses forgets a peer's failures after it answers.
func (e *Engine) clearPingMisses(peerID string) {
	e.pingMu.Lock()
	defer e.pingMu.Unlock()
	delete(e.pingMisses, peerID)
}

// noteAnswered records that a peer answered a probe during this run.
func (e *Engine) noteAnswered(peerID string) {
	e.pingMu.Lock()
	defer e.pingMu.Unlock()
	if e.answered == nil {
		e.answered = map[string]bool{}
	}
	e.answered[peerID] = true
}

// heardThisRun reports whether there is any sign of a peer since this engine
// started: a probe it answered, or a sighting (discovery, a request from it,
// the relay) recent enough to postdate the start.
func (e *Engine) heardThisRun(p store.Peer) bool {
	e.pingMu.Lock()
	answered := e.answered[p.ID]
	e.pingMu.Unlock()
	return answered || p.LastSeenMs >= e.startedMs
}

// PingPairedPeers probes every paired LAN peer and updates their
// online/offline status.
func (e *Engine) PingPairedPeers(ctx context.Context) {
	// One probe round at a time: the presence loop and a sync starting can
	// both ask, and two overlapping rounds would count one outage as two
	// misses toward offlineStrikes.
	e.probeMu.Lock()
	defer e.probeMu.Unlock()
	peers, err := e.Store.ListPeers()
	if err != nil {
		return
	}
	settings, err := e.Store.GetSettings()
	if err != nil {
		return
	}

	changed := false
	for _, p := range peers {
		if p.Address == "relay" {
			continue // WAN presence is heartbeat-driven (Phase 3)
		}
		info, ok := pingPeer(ctx, p, settings.NodeID)
		if ok && info.AppVersion != "" {
			e.recordPeerBuild(p.ID, info.AppVersion, info.BuildTimeMs)
		}

		// Quick to believe a device is back, slow to declare it gone.
		//
		// A single failed ping used to mark a peer offline outright, and one
		// ping is a 3-second HTTP round trip: a busy machine, a wifi blip or a
		// laptop that suspended for a moment all produce one. The device is
		// then reported offline while sitting on the same desk, and a sync
		// started in that window fails with "no online peers available" — for
		// a peer that never actually left.
		//
		// Holding the previous status until several probes in a row have
		// failed cannot lose anything: a device that really has gone is
		// declared offline a few probes later, and the only cost is a sync
		// attempt that fails the way it would have anyway.
		//
		// That patience is for a device seen during this run. A status
		// carried over from the previous run is not evidence of anything: a
		// PC switched off overnight came back "online" from the database on
		// every start, and stayed so until three probes had failed. A device
		// not heard from since this start goes offline on its first miss.
		newStatus := p.Status
		if ok {
			e.clearPingMisses(p.ID)
			e.noteAnswered(p.ID)
			newStatus = "online"
		} else if misses := e.notePingMiss(p.ID); misses >= offlineStrikes || !e.heardThisRun(p) {
			newStatus = "offline"
		}

		if newStatus != "" && p.Status != newStatus {
			p.Status = newStatus
			p.LastSeenMs = time.Now().UnixMilli()
			_ = e.Store.UpdatePeer(p)
			changed = true
		}
	}
	if changed {
		e.notifyPeerUpdate()
	}
}

// ErrNoPeersOnline is a sync with no other device to sync with: none of the
// paired devices answered. Not a failure of anything — the save goes over when
// one is back — which is why it is told apart from errors that are.
var ErrNoPeersOnline = errors.New("no online peers available")

// SyncGame pings peers and then syncs one game with everyone online.
func (e *Engine) SyncGame(ctx context.Context, gameID string) (map[string]syncengine.Result, error) {
	if e.Pause.Paused() {
		return nil, syncengine.ErrPaused
	}
	gameID = e.localGameID(gameID)
	e.PingPairedPeers(ctx)
	online := e.OnlinePeers()
	if len(online) == 0 {
		return nil, ErrNoPeersOnline
	}
	results, err := e.Sync.SyncGame(ctx, gameID, online)
	e.trackSyncOutcome(ctx, gameID, results)
	return results, err
}

// localGameID maps an id that may belong to a peer onto the game this device
// actually tracks. A reverse-pull trigger carries the *sender's* id, which
// differs whenever the same title was tracked under different names and
// linked — by hand or by App ID. Without this the trigger is a no-op and the
// devices only converge on the next periodic reconcile.
func (e *Engine) localGameID(gameID string) string {
	if _, err := e.Store.GetGame(gameID); err == nil {
		return gameID
	}
	if canonical, ok := e.Store.ResolveGameAlias(gameID); ok {
		return canonical
	}
	if game, ok := e.matchSwitchTitle(gameID, ""); ok {
		return game.ID
	}
	return gameID
}

// trackedGameForPeer resolves the game a peer is asking about, following an
// alias when the peer knows the title under a different id.
//
// Every peer-facing route needs this, not just the manifest one. Matching used
// to be applied when handing out a manifest and nowhere else, so two devices
// that resolved to each other by App ID agreed on what to transfer and then
// failed on the very next request: the block fetch carried the peer's id, hit
// a bare lookup, and came back "Game not found". The feature appeared to work
// right up until it moved data.
func (e *Engine) trackedGameForPeer(gameID string) (store.Game, error) {
	game, err := e.Store.GetGame(gameID)
	if err == nil {
		return game, nil
	}
	if canonical, ok := e.Store.ResolveGameAlias(gameID); ok {
		if aliased, aErr := e.Store.GetGame(canonical); aErr == nil {
			return aliased, nil
		}
	}
	if game, ok := e.matchSwitchTitle(gameID, ""); ok {
		return game, nil
	}
	return store.Game{}, err
}

// trackSyncOutcome queues a game for automatic retry if any peer's sync
// failed (a transient/network error), or clears it once the sync completes.
// ctx is the sync's: the retry is one somebody asked for if that was.
func (e *Engine) trackSyncOutcome(ctx context.Context, gameID string, results map[string]syncengine.Result) {
	failed := false
	for _, r := range results {
		if r.Status == "error" {
			failed = true
			break
		}
	}
	e.pendingMu.Lock()
	defer e.pendingMu.Unlock()
	if e.pendingResync == nil {
		e.pendingResync = map[string]bool{}
	}
	if failed {
		asked, waiting := e.pendingResync[gameID]
		if !waiting {
			e.Log("info", fmt.Sprintf("sync for %s was interrupted; will retry automatically when reachable", gameID))
		}
		e.pendingResync[gameID] = asked || !syncengine.IsAutomatic(ctx)
	} else {
		delete(e.pendingResync, gameID)
	}
}

// StartResyncLoop runs two background safeties on one ticker:
//
//   - Every tick: retry any game whose sync was interrupted (network blip
//     mid-transfer) until it completes.
//   - Every reconcileEveryNTicks ticks: a full reconcile — sync every game
//     with online peers. This is the eventual-consistency backstop that
//     catches changes no event delivered (a missed watcher event, a dropped
//     fire-and-forget push trigger, or briefly stale peer status), which is
//     why cross-device changes could occasionally go undetected.
func (e *Engine) StartResyncLoop() {
	e.pendingMu.Lock()
	if e.stopRetry != nil { // already running
		e.pendingMu.Unlock()
		return
	}
	e.stopRetry = make(chan struct{})
	stop := e.stopRetry
	e.pendingMu.Unlock()

	e.startPresenceLoop(stop)

	// Tracked on the engine's lifecycle so a shutdown lands between ticks
	// rather than half-way through a transfer.
	e.GoSync(func(ctx context.Context) {
		ticker := time.NewTicker(resyncRetryInterval)
		defer ticker.Stop()
		first := time.NewTimer(cmp.Or(e.FirstCheckAfter, firstReconcileAfter))
		defer first.Stop()
		ticks := 0
		for {
			select {
			case <-stop:
				return
			case <-ctx.Done():
				return
			case <-first.C:
				if !e.Pause.Paused() {
					e.reconcileAllGames(ctx)
				}
			case <-ticker.C:
				ticks++
				// Paused: nothing to retry or reconcile, and saying so on
				// every tick for every game would bury the log. Resuming
				// runs a full catch-up of its own (see daemon.go).
				if e.Pause.Paused() {
					continue
				}
				e.retryPendingResyncs(ctx)
				if ticks%reconcileEveryNTicks == 0 {
					e.reconcileAllGames(ctx)
				}
			}
		}
	})
}

// presenceInterval is how often paired LAN peers are probed just to know
// whether they are there.
//
// Probing used to happen only as a side effect: before the 60-second
// reconcile, before a retry, before a manual sync. The reconcile runs on the
// same goroutine as the sync-everything pass it starts, so while a big
// library synced the next probe waited minutes, and with offlineStrikes
// that was minutes more before a device that had gone showed as gone. Peers
// seen by UDP broadcast hid this; one reached over a VPN such as Tailscale,
// which does not carry broadcasts, depends on probes alone.
//
// 10s makes "back" show within ~10s and "gone" within ~30s. A probe is one
// small GET per peer. A var only so a test can shorten it.
var presenceInterval = 10 * time.Second

// startPresenceLoop probes paired peers on its own ticker, independent of
// whatever sync work is running. It stops with the resync loop.
func (e *Engine) startPresenceLoop(stop chan struct{}) {
	e.GoSync(func(ctx context.Context) {
		// At once, then on the ticker: until the first round, every peer
		// shows whatever the previous run left in the database.
		e.PingPairedPeers(ctx)
		ticker := time.NewTicker(presenceInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				e.PingPairedPeers(ctx)
			}
		}
	})
}

// reconcileAllGames refreshes peer status and re-syncs every game — the
// periodic backstop against missed sync triggers.
func (e *Engine) reconcileAllGames(ctx context.Context) {
	e.PingPairedPeers(ctx)
	if len(e.OnlinePeers()) == 0 {
		return
	}
	e.SyncAllGames(ctx)
}

func (e *Engine) retryPendingResyncs(ctx context.Context) {
	e.pendingMu.Lock()
	waiting := maps.Clone(e.pendingResync)
	e.pendingMu.Unlock()
	if len(waiting) == 0 {
		return
	}
	// Refresh LAN peer status first so a peer that just reconnected is seen
	// as online without waiting for the next discovery cycle.
	e.PingPairedPeers(ctx)
	online := e.OnlinePeers()
	if len(online) == 0 {
		return // no one to sync with yet; keep waiting
	}
	for id, asked := range waiting {
		if ctx.Err() != nil {
			return // shutting down; the failsafe picks these up next start
		}
		e.Log("info", fmt.Sprintf("retrying interrupted sync for %s", id))
		syncCtx := ctx
		if !asked {
			syncCtx = syncengine.Automatic(ctx)
		}
		results, err := e.Sync.SyncGame(syncCtx, id, online)
		if errors.Is(err, syncengine.ErrAutoSyncOff) {
			e.ClearPendingResync(id) // turned off since, and nobody asked for it
			continue
		}
		if err == nil {
			e.trackSyncOutcome(syncCtx, id, results) // clears on success
			e.pendingMu.Lock()
			_, again := e.pendingResync[id]
			e.pendingMu.Unlock()
			if !again {
				e.Log("success", fmt.Sprintf("re-synced %s after an earlier interruption", id))
			}
		}
	}
}

// SyncAllGames syncs every game that syncs by itself (used when a peer comes
// online).
func (e *Engine) SyncAllGames(ctx context.Context) {
	ctx = syncengine.Automatic(ctx)
	if e.Pause.Paused() {
		return // resuming catches up; see syncpause
	}
	games, err := e.Store.ListGames()
	if err != nil {
		return
	}
	online := e.OnlinePeers()
	if len(online) == 0 {
		return
	}
	for _, g := range games {
		if !g.AutoSync {
			continue
		}
		results, err := e.Sync.SyncGame(ctx, g.ID, online)
		if errors.Is(err, syncengine.ErrHeld) {
			continue // said once, when it was held; asked about on screen
		}
		if errors.Is(err, syncengine.ErrAutoSyncOff) {
			continue // turned off since the list was read
		}
		if err != nil {
			e.Log("warn", fmt.Sprintf("auto-sync %s: %v", g.ID, err))
			continue
		}
		e.trackSyncOutcome(ctx, g.ID, results)
	}
}

// pairingIdentity builds the fields every handshake carries, including this
// device's public key.
//
// A failure to produce the key is not a failure to pair: the pairing goes
// ahead without one and the two devices simply sync unencrypted, which is what
// every version before this did. Refusing to pair because a key could not be
// generated would trade a working feature for one that is merely newer.
func (e *Engine) pairingIdentity(settings store.Settings) map[string]any {
	body := map[string]any{
		"peerId":     settings.NodeID,
		"deviceName": settings.DeviceName,
		"deviceType": settings.DeviceType,
		"port":       settings.Port,
	}
	id, err := e.Store.DeviceIdentity()
	if err != nil {
		e.Log("warn", fmt.Sprintf("pairing without an encryption key, so syncs with this peer stay unencrypted: %v", err))
		return body
	}
	body["publicKey"] = e2ee.EncodeKey(id.Public)
	return body
}

// InitiatePair sends a handshake to a device at address:port and opens the
// approve-confirm grace window.
//
// It returns the four digits the other device shows for this request, or ""
// when it runs a version without the check (pairing/check.go).
func (e *Engine) InitiatePair(ctx context.Context, address string, port int) (string, error) {
	settings, err := e.Store.GetSettings()
	if err != nil {
		return "", err
	}

	hostPort := fmt.Sprintf("%s:%d", address, port)
	e.Pairing.RecordSent(address, hostPort)

	body := e.pairingIdentity(settings)
	ownKey, _ := body["publicKey"].(string)
	nonce := ""
	if ownKey != "" {
		if n, err := pairing.NewNonce(); err == nil {
			nonce = n
			body["checkCommit"] = pairing.Commit(n)
		}
	}

	reply, err := postHandshake(ctx, address, port, body)
	if err != nil {
		return "", fmt.Errorf("handshake to %s:%d: %w", address, port, err)
	}
	e.Log("info", fmt.Sprintf("pairing request sent to %s:%d — waiting for their approval", address, port))

	// Pinned whether or not the codes work out: the confirm must come with
	// the key the device answered with.
	e.Pairing.ExpectKey(reply.PublicKey, address, hostPort)
	if nonce == "" || reply.PublicKey == "" || reply.CheckNonce == "" {
		return "", nil
	}
	if err := postHandshakeCheck(ctx, address, port, map[string]any{"peerId": settings.NodeID, "nonce": nonce}); err != nil {
		// The other device has no code to show, so neither do we.
		e.Log("warn", fmt.Sprintf("could not send the pairing check to %s: %v", hostPort, err))
		return "", nil
	}
	return pairing.CheckCode(ownKey, reply.PublicKey, nonce, reply.CheckNonce), nil
}

// InitiatePairWan sends a handshake to a room member through the relay.
func (e *Engine) InitiatePairWan(ctx context.Context, peerID string) error {
	settings, err := e.Store.GetSettings()
	if err != nil {
		return err
	}
	// "relay" is the JS grace-window key for WAN-initiated handshakes.
	e.Pairing.RecordSent(peerID, "relay")

	_, err = e.Wan.Request(ctx, peerID, "/handshake", "POST", e.pairingIdentity(settings))
	if err != nil {
		return fmt.Errorf("WAN handshake to %s: %w", peerID, err)
	}
	e.Log("info", fmt.Sprintf("WAN pairing request sent to %s — waiting for their approval", peerID))
	return nil
}

// ApprovePairing accepts a pending incoming handshake: persists the peer
// and sends approve-confirm back to them. shownCode is the four-digit check
// the user approved, "" if none was shown (pairing.TakeChecked).
func (e *Engine) ApprovePairing(ctx context.Context, peerID, shownCode string) error {
	req, err := e.Pairing.TakeChecked(peerID, shownCode)
	if err != nil {
		return fmt.Errorf("pairing with %q: %w", peerID, err)
	}
	settings, err := e.Store.GetSettings()
	if err != nil {
		return err
	}

	if err := e.Store.UpsertPeer(store.Peer{
		ID: req.PeerID, Name: req.DeviceName, DeviceType: orDefault(req.DeviceType, "desktop"),
		Address: req.Address, Port: req.Port, Status: "online", LastSeenMs: time.Now().UnixMilli(),
	}); err != nil {
		return err
	}
	if req.PublicKey != "" {
		if err := e.Store.SetPeerPublicKey(req.PeerID, req.PublicKey); err != nil {
			e.Log("warn", fmt.Sprintf("could not pin %q's encryption key, so syncs with it stay unencrypted: %v", req.DeviceName, err))
		}
	}

	// Same machine, fresh identity (reinstall/reset) — drop the ghost entry.
	if removed, _ := e.Store.PrunePeersAtAddress(req.Address, req.Port, req.PeerID); len(removed) > 0 {
		e.Log("info", fmt.Sprintf("removed stale pairing %v — same device re-paired with a new identity", removed))
	}

	confirmBody := e.pairingIdentity(settings)
	if req.IsWan || req.Address == "relay" {
		if _, err := e.Wan.Request(ctx, req.PeerID, "/approve-confirm", "POST", confirmBody); err != nil {
			e.Log("warn", fmt.Sprintf("WAN approve-confirm to %s failed (peer saved anyway): %v", req.DeviceName, err))
		}
	} else if err := postApproveConfirm(ctx, req.Address, req.Port, confirmBody); err != nil {
		// The peer is kept — the user did approve — but this is the half of
		// the handshake that tells the *other* device it worked. Silently
		// warning here is why "it says paired on one machine and no devices
		// on the other" is a confusing report to receive: from the approving
		// side everything looked fine.
		e.Log("error", fmt.Sprintf(
			"paired with %q here, but could not reach it back on %s:%d to confirm (%v) — "+
				"that device will still show no paired peers. Check that it allows incoming "+
				"connections on port %d (Windows Firewall blocks them by default), then pair again from it.",
			req.DeviceName, req.Address, req.Port, err, req.Port))
	}

	e.Log("success", fmt.Sprintf("paired with %q (%s:%d)", req.DeviceName, req.Address, req.Port))
	e.notifyPeerUpdate()
	// It is online already, so nothing else has them sync before the next
	// check, up to a minute from now.
	e.GoSync(func(ctx context.Context) { e.SyncAllGames(ctx) })
	return nil
}

// RejectPairing discards a pending incoming handshake.
func (e *Engine) RejectPairing(peerID string) {
	e.Pairing.TakeIncoming(peerID)
	e.notifyPeerUpdate()
}

// Unpair removes a paired peer and tells it, so the other device stops
// treating this one as paired instead of trying to sync with it and being
// turned away.
//
// For a peer with a pinned key, what is needed to sign the goodbye is kept
// first and the goodbye is repeated until the other device answers — see
// farewell.go for why sending it once was not enough.
func (e *Engine) Unpair(peerID string) error {
	peer, peerErr := e.Store.GetPeer(peerID)

	// Written before the peer's record goes, so a crash between the two
	// cannot lose the key the goodbye needs.
	owed := false
	var record store.UnpairedPeer
	if peerErr == nil && strings.TrimSpace(peer.PublicKey) != "" {
		record = unpairedRecord(peer, time.Now().UnixMilli())
		if err := e.Store.RememberUnpaired(record); err != nil {
			e.Log("warn", fmt.Sprintf("could not keep what is needed to repeat the goodbye to %q: %v", peer.Name, err))
		} else {
			owed = true
		}
	}

	// Otherwise one goodbye, built BEFORE the record goes: if the peer does
	// have a key, it lives in that record, and a goodbye built after the
	// delete goes out unsigned — which a peer that has seen this device
	// authenticate refuses.
	var once func()
	if peerErr == nil && !owed {
		once = e.oneGoodbye(peer)
	}

	if err := e.Store.UnpairPeer(peerID); err != nil {
		return err
	}
	e.notifyPeerUpdate()

	switch {
	case owed:
		// Only now, with the peer gone, is the goodbye owed in memory — and
		// owed afresh, so this first one is not held back by the retry limit.
		e.oweGoodbye(record)
		e.remindUnpaired(peerID, "")
	case once != nil:
		go once()
	}
	return nil
}

// oneGoodbye builds a single goodbye to peer, to send after its record is
// deleted, with no second attempt: the path for a peer paired before keys
// existed, which accepts an unsigned goodbye, and the fallback if the record
// needed for repeating one could not be written.
func (e *Engine) oneGoodbye(peer store.Peer) func() {
	settings, err := e.Store.GetSettings()
	if err != nil {
		return nil
	}
	payload := map[string]string{"peerId": settings.NodeID}
	if peer.Address == "relay" {
		msg, ok := e.Wan.PrepareNotify(peer.ID, "/unpair", "POST", payload)
		if !ok {
			return nil
		}
		return func() { e.Wan.SendRelayMessage(msg) }
	}
	body, _ := json.Marshal(payload)
	url := fmt.Sprintf("http://%s:%d/api/p2p/unpair", peer.Address, peer.Port)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	e.signLANRequest(req, peer.ID, body)
	return func() {
		client := &http.Client{Timeout: 5 * time.Second}
		if resp, err := client.Do(req); err == nil {
			resp.Body.Close()
		}
	}
}

// ClearPendingResync drops a game from the failsafe retry queue — called
// when it is untracked so the loop stops chasing a game we no longer hold.
func (e *Engine) ClearPendingResync(gameID string) {
	e.pendingMu.Lock()
	delete(e.pendingResync, gameID)
	e.pendingMu.Unlock()
}

// NotifyUntrack / NotifyRetrack tell every paired peer that a game was
// untracked / re-tracked here, so the change registers on their side too
// (untrack removes it there; retrack clears their tombstone so a following
// sync-on-track re-populates it). Best-effort and async — offline peers
// miss it, which is fine: the sync engine handles a one-sided state
// gracefully (peer_missing, no retry spam).
func (e *Engine) NotifyUntrack(gameID string) { e.notifyPeersGameOp("untrack", gameID) }
func (e *Engine) NotifyRetrack(gameID string) { e.notifyPeersGameOp("retrack", gameID) }

func (e *Engine) notifyPeersGameOp(op, gameID string) {
	// Stamped once, here, so every peer sees the same ordering between this
	// operation and the next one for the same game. Nanoseconds, because an
	// untrack and a retrack can be a single syscall apart and milliseconds
	// let them tie — and a tie is "neither is older", which applies both.
	// See applyPeerUntrack.
	e.notifyPeers("/"+op, map[string]any{"gameId": gameID, "at": time.Now().UnixNano()})
}

// notifyPeers sends every paired device a message, without waiting for any of
// them to answer.
func (e *Engine) notifyPeers(route string, message map[string]any) {
	peers, err := e.Store.ListPeers()
	if err != nil {
		return
	}
	settings, err := e.Store.GetSettings()
	if err != nil {
		return
	}
	// Signed, on both transports. These used to be bare frames and bare
	// HTTP posts with no proof of origin. Over a relay that meant anyone
	// holding the room code could untrack a game on a device, or unpair
	// two devices, by writing a paired peer's ID into the frame — the room
	// publishes every device's paired IDs, so there was nothing to guess.
	// On a LAN it meant the opposite failure: a peer that had authenticated
	// before correctly refused the unsigned post, and the untrack simply
	// never registered there.
	onLAN := map[string]any{"peerId": settings.NodeID}
	for k, v := range message {
		onLAN[k] = v
	}
	body, err := json.Marshal(onLAN)
	if err != nil {
		return
	}
	for _, peer := range peers {
		peer := peer
		go func() {
			if peer.Address == "relay" {
				e.Wan.Notify(peer.ID, route, "POST", message)
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			url := fmt.Sprintf("http://%s:%d/api/p2p%s", peer.Address, peer.Port, route)
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
			if err != nil {
				return
			}
			req.Header.Set("Content-Type", "application/json")
			e.signLANRequest(req, peer.ID, body)
			if resp, err := http.DefaultClient.Do(req); err == nil {
				resp.Body.Close()
			}
		}()
	}
}

// applyPeerUntrack / applyPeerRetrack mirror a peer's game op locally.
// applyPeerUntrack and applyPeerRetrack apply a peer's game operation,
// unless a newer one for the same game has already been applied — and never
// at the same time as another operation on the same game.
//
// The two are sent as independent requests, and a request is served on its
// own goroutine, so an untrack and a retrack fired close together are applied
// concurrently in whichever order they land. Both halves of that went wrong.
// Landing backwards, an untrack undid the retrack that came after it; the
// sender's stamp settles which is newer. Landing in the right order but
// overlapping, the retrack looked for the folder the untrack remembers —
// while the untrack was still writing it — found nothing, and returned; the
// untrack then finished, and the device ended with no game and a tombstone
// that refuses to take it back, while the other device believed it had
// re-shared it. Reproduced under the race detector, where the two arrive
// milliseconds apart; by hand they are seconds apart, which is why it was
// never seen.
//
// So the operation is held under a per-game lock from the staleness check
// through to the end of its side effects. The retrack then either waits for
// the untrack to finish (and finds the remembered folder), or goes first and
// leaves the stale untrack to be refused.
//
// at is the SENDER's clock at the moment of the operation, in nanoseconds,
// so the comparison is between two stamps from the same clock and skew does
// not enter into it. Zero means an older build that sends no stamp; those are
// applied as they always were.
func (e *Engine) applyPeerUntrack(gameID string, at int64) {
	unlock := e.lockGameOp(gameID)
	defer unlock()
	if e.staleGameOpLocked(gameID, at, "untrack") {
		return
	}
	if e.OnUntrackRequest != nil {
		e.OnUntrackRequest(gameID)
	}
	e.notifyGamesUpdate()
}

func (e *Engine) applyPeerRetrack(gameID string, at int64) {
	unlock := e.lockGameOp(gameID)
	defer unlock()
	if e.staleGameOpLocked(gameID, at, "retrack") {
		return
	}
	if e.OnRetrackRequest != nil {
		e.OnRetrackRequest(gameID)
	}
}

// lockGameOp takes the per-game operation lock and returns its release.
//
// One mutex per game rather than one for all: an untrack of one game must
// not wait behind a restore of another, and the restore does real work —
// database writes, a watcher start, a sync.
func (e *Engine) lockGameOp(gameID string) func() {
	e.gameOpMu.Lock()
	if e.gameOpLocks == nil {
		e.gameOpLocks = map[string]*sync.Mutex{}
	}
	mu, ok := e.gameOpLocks[gameID]
	if !ok {
		mu = &sync.Mutex{}
		e.gameOpLocks[gameID] = mu
	}
	e.gameOpMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

// staleGameOpLocked records at as the newest operation seen for the game and
// reports whether it was in fact older than one already applied. The caller
// holds the game's operation lock.
func (e *Engine) staleGameOpLocked(gameID string, at int64, op string) bool {
	if at == 0 {
		return false
	}
	e.gameOpMu.Lock()
	defer e.gameOpMu.Unlock()
	if e.gameOpAt == nil {
		e.gameOpAt = map[string]int64{}
	}
	if newest, ok := e.gameOpAt[gameID]; ok && at < newest {
		if e.Log != nil {
			e.Log("info", fmt.Sprintf("ignored a %s of %q that arrived after a newer change to it", op, gameID))
		}
		return true
	}
	e.gameOpAt[gameID] = at
	return false
}

func (e *Engine) notifyPeerUpdate() {
	if e.OnPeerUpdate != nil {
		e.OnPeerUpdate()
	}
}

func (e *Engine) notifyGamesUpdate() {
	if e.OnGamesUpdate != nil {
		e.OnGamesUpdate()
	}
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
