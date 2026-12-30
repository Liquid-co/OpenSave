package syncengine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/owntouch"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/syncpause"
)

// Conflict is a diverged-save state awaiting user resolution.
type Conflict struct {
	Peer       Peer         `json:"peer"`
	LocalSnap  SnapshotInfo `json:"localSnap"`
	RemoteSnap SnapshotInfo `json:"remoteSnap"`
	// Comparison data so the user can make an informed choice.
	LocalStats  SideStats  `json:"localStats"`
	RemoteStats SideStats  `json:"remoteStats"`
	DiffFiles   []DiffFile `json:"diffFiles"` // capped; DiffTotal is the real count
	DiffTotal   int        `json:"diffTotal"`
	// The uncapped counts by kind. DiffFiles stops at 100, and counting from
	// it told someone choosing "keep theirs" on a save of a quarter-million
	// files that it would remove a few dozen, when it removed tens of
	// thousands: every OnlyLocal file goes.
	OnlyLocalTotal  int `json:"onlyLocalTotal"`
	OnlyRemoteTotal int `json:"onlyRemoteTotal"`
	ChangedTotal    int `json:"changedTotal"`
	// remoteHash is the peer's save as the conflict found it: what "Keep
	// mine" declines (choices.go).
	remoteHash string
	// localHash is this device's own, as compared with it.
	localHash string
	// fromPeer: asked here because the peer is asking (undecided.go), and for
	// as long as it is.
	fromPeer bool
}

// SideStats summarises one side's save state for the conflict UI.
type SideStats struct {
	Files         int   `json:"files"`
	TotalBytes    int64 `json:"totalBytes"`
	LatestMtimeMs int64 `json:"latestMtimeMs"`
}

// DiffFile is one path that differs between the two sides. Sizes are -1
// when the file doesn't exist on that side.
type DiffFile struct {
	Path       string `json:"path"`
	Status     string `json:"status"` // changed | only-local | only-remote
	LocalSize  int64  `json:"localSize"`
	RemoteSize int64  `json:"remoteSize"`
	// When the file was last written on each side, by that side's clock; 0
	// where the side has no such file. Shown, never used to pick a side.
	LocalMtimeMs  int64 `json:"localMtimeMs,omitempty"`
	RemoteMtimeMs int64 `json:"remoteMtimeMs,omitempty"`
}

// ErrSyncQueued means a sync was already running for this game, so the
// request was queued: a follow-up pass runs automatically when the active
// sync finishes. Callers should treat this as success-in-progress, not a
// failure.
var ErrSyncQueued = errors.New("a sync is already running for this game — your change is queued and will sync right after")

// ErrPaused means this device has paused syncing (see package syncpause):
// nothing is fetched until it resumes, and it catches up then.
var ErrPaused = syncpause.ErrPaused

// ErrPeerPaused means the other device has paused syncing and turned the
// request away. Not a failure: that device catches up when it resumes, and
// this one tries again then or on its next sync.
var ErrPeerPaused = errors.New("the other device has paused syncing")

// perPeerSyncTimeout caps one game/peer sync pass. Generous (large saves
// on slow links) but finite — a hung transport must never wedge the
// engine. Var so tests can shrink it.
var perPeerSyncTimeout = 30 * time.Minute

// Result summarizes one game/peer sync run.
type Result struct {
	// peer_missing: the peer does not track this game. peer_awaiting_folder:
	// the peer knows about it but is waiting for someone to choose a folder.
	// peer_holding: the peer's save was emptied and it is holding the game
	// back until told whether that was meant (hold.go). peer_new_folder: the
	// peer gave the game another save folder, and its own next sync settles
	// what that holds (newfolder.go). peer_busy: the peer was
	// still writing the game for a sync of its own; this one runs again when it
	// has finished (settle.go). shape_mismatch: the save is one file on one
	// device and a folder holding other files on the other, so nothing was
	// synced (shape.go). auto_sync_off: the peer has the game set not to sync
	// by itself, so a sync nobody asked for ended there (autosync.go).
	// peer_asking: its user is being asked about the very save this device
	// has, seen on another one (undecided.go).
	Status    string `json:"status"` // in_sync | updated | updated_bidirectional | deletions_synced | triggered_peer_pull | conflict | peer_missing | peer_awaiting_folder | peer_holding | peer_new_folder | peer_busy | shape_mismatch | auto_sync_off | peer_asking
	Direction string `json:"direction"`
	PeerID    string `json:"peerId,omitempty"`
	PeerName  string `json:"peerName,omitempty"`

	// same is that this device saw the two hold the same save when the sync
	// ended, in every location they share.
	same bool
}

// Engine orchestrates sync runs. Construct with New.
type Engine struct {
	Store     *store.Store
	Snapshots *snapshot.Manager
	Transport Transport
	Progress  ProgressCallbacks
	Log       func(level, msg string)

	// OnlinePeers resolves who is reachable right now. Only the queued
	// follow-up uses it: every other caller passes the list it just looked
	// up. Optional — without it the follow-up falls back to the list the
	// sync it queued behind was started with.
	OnlinePeers func() []Peer

	// Paused reports whether this device has paused syncing. Optional; nil
	// means never paused.
	Paused func() bool

	// OnHoldChanged fires when a game is held back because its save was
	// emptied, or lets go of that (see hold.go). Optional.
	OnHoldChanged func(gameID string)
	// OnAutoSyncTaken fires when a game's "Sync automatically" switch was
	// turned on or off here, as it is on that device (autosync.go). Called
	// while the device waits for an answer, so not to be held up. Optional.
	OnAutoSyncTaken func(gameID, peerID string, on bool)
	// ReplaceSyncList puts another device's list of files that shouldn't sync
	// in the place of this one's (synclist.go), and GiveSyncList gives a
	// device this one's, returning once it has it. Without them lists stay as
	// they are.
	ReplaceSyncList func(gameID, peerID string, theirs store.SyncList) error
	GiveSyncList    func(ctx context.Context, peer Peer, gameID string, list store.SyncList) error
	// OnActivity fires for every event kept in the activity history
	// (activity.go). Optional.
	OnActivity func(ev store.ActivityEvent)
	// holdMu serialises deciding holds, so two syncs starting together
	// notice an emptied folder once.
	holdMu sync.Mutex
	// puttingBack is the games whose emptied save is being put back.
	puttingBack map[string]bool
	// noting is the games with a NoteEmptiedByPeer waiting to run, and when
	// the first deletion it covers began.
	noteMu sync.Mutex
	noting map[string]*peerDeletions
	// peerDeleted is what other devices lately asked this one to delete, by
	// game and save location (peerdeleted.go).
	peerDelMu   sync.Mutex
	peerDeleted map[string]map[string]peerDeletion

	// settleMu guards gates: per game, the syncs reading and writing its save
	// on this device right now (settle.go).
	settleMu sync.Mutex
	gates    map[string]*saveGate
	// Protected by mu, alongside activeSyncs/pendingSyncs/followUps.
	topologyMutations map[string]bool
	// writtenAt is when a sync last stopped writing each game (BeingWritten).
	writtenAt map[string]time.Time
	// servedMu guards served: the save states this device recently handed
	// each peer, per game (served.go).
	servedMu sync.Mutex
	served   map[string][]servedState
	// loopMu guards the push-loop watch: per game and peer, when the peer last
	// asked this device to pull, and the push this device last answered with
	// (pushloop.go).
	loopMu    sync.Mutex
	triggered map[string]time.Time
	pushBacks map[string]pushBack
	// timesAsked counts how often a peer asked this device to pull a game, and
	// standoffs what bothDeclined watches. Both under loopMu.
	timesAsked map[string]int
	standoffs  map[string]standoff
	// left is what pulls that broke off have fetched and left in the save
	// folder for the next one, by game and location: temporary file to the peer
	// it is from. Under mu.
	left map[string]map[string]string
	// handed is what each peer is to delete when it comes for a save
	// (handover.go). Under mu.
	handed map[string]handedOver
	// notAsking is what noteAsking remembers. Under mu.
	notAsking map[string]bool
	// unwritableMu guards unwritable: per game whose save folder refused a
	// pull, until when pulls into it wait (unwritable.go).
	unwritableMu sync.Mutex
	unwritable   map[string]time.Time

	// placesMu guards places, one lock per game (Placing).
	placesMu sync.Mutex
	places   map[string]*sync.Mutex
	// switchedInSync is the games switched to another branch while a sync of
	// them ran (branches.go). Under mu.
	switchedInSync map[string]bool

	mu           sync.Mutex
	activeSyncs  map[string]bool
	pendingSyncs map[string]bool // a sync was requested while one ran
	// askedSyncs is the games in pendingSyncs that somebody asked for a sync
	// of, rather than OpenSave by itself (autosync.go).
	askedSyncs map[string]bool
	// busyFollowUps counts, per game, the re-runs in a row made because a peer
	// was still writing (settle.go, maxBusyFollowUps).
	busyFollowUps map[string]int
	// takings counts, per game, how often a sync changed the save here
	// (noteTaking).
	takings map[string]int
	// held is the state noted last, per game and location (behind.go).
	heldMu sync.Mutex
	held   map[string]*heldFiles
	// followUps counts follow-ups scheduled and not yet finished (SyncBusy).
	followUps       map[string]int
	activeConflicts map[string]*Conflict
	// rootConflicts holds divergences in a game's EXTRA save locations, keyed
	// by game and location so several can wait on a decision at once.
	rootConflicts map[string]*RootConflict
	// answers are the questions being answered (answering.go).
	answers answers
	// switches counts how often a game was switched to another branch
	// (newfolder.go, whereSaveIs).
	switches map[string]int
	// datesSwitches is the peers read a manifest of since OpenSave started,
	// and whether they say when a game came to its branch (branches.go).
	datesSwitches map[string]bool

	// TakeSaveRecord is told that the save here was found to be the one a peer
	// describes, replacing the record of the snapshot it was (saverecord.go).
	// both says it is still that snapshot too: the same files, two names.
	// ForgetSaveRecord is told that the save here was replaced by one nobody
	// described. Set by the daemon, which keeps the records; optional.
	TakeSaveRecord   func(gameID, was string, theirs SaveRecord, both bool)
	ForgetSaveRecord func(gameID, was string)
	// saveIsMu guards saveIsKnown, the last match saveIs found per game, and
	// samePairs, the last two snapshots noteSameSave found alike.
	saveIsMu    sync.Mutex
	saveIsKnown map[string]string
	samePairs   map[string]string

	// DeviceSettingsFor returns the exclusion patterns for a game's device
	// settings (presets/devicesettings.go), set by the daemon; nil leaves
	// them syncing. See IgnoreText.
	DeviceSettingsFor func(store.Game) []string
	// Playing reports whether a game is being played on this device
	// (playing.go). Set by the daemon from its play sessions.
	Playing func(gameID string) bool
	// playingMu guards playingSaid: per game and peer, whether its "playing"
	// answer was said already this session (playing.go).
	playingMu   sync.Mutex
	playingSaid map[string]bool
}

// New creates an Engine.
func New(s *store.Store, snaps *snapshot.Manager, transport Transport) *Engine {
	return &Engine{
		Store:           s,
		Snapshots:       snaps,
		Transport:       transport,
		Log:             func(string, string) {},
		activeSyncs:     map[string]bool{},
		pendingSyncs:    map[string]bool{},
		busyFollowUps:   map[string]int{},
		activeConflicts: map[string]*Conflict{},
		rootConflicts:   map[string]*RootConflict{},
	}
}

// ActiveConflicts returns a snapshot of unresolved conflicts by game id.
func (e *Engine) ActiveConflicts() map[string]Conflict {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]Conflict, len(e.activeConflicts))
	for id, c := range e.activeConflicts {
		out[id] = *c
	}
	return out
}

// SyncGame syncs one game with every online paired peer. A concurrent
// call for the same game doesn't run twice — but it must not be LOST
// either: the in-flight sync captured its manifest before the new change
// existed, so dropping the request silently loses that change until the
// periodic reconcile. Instead, the request is queued and one follow-up
// pass runs when the active sync finishes.
// isGameNotFound reports whether a manifest-fetch error means the peer
// isn't tracking this game (as opposed to a network/transport failure).
// The serving side answers "Game not found." for both an unknown game and
// one it has tombstoned after untracking.
func isGameNotFound(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "not found")
}

// AwaitingFolderMessage is what a device says when it is set to ask before
// tracking and nobody has chosen a folder for a game yet.
//
// Defined here, next to the code that classifies it, because the two must
// agree exactly: the serving side (internal/p2p) formats this text and the
// requesting side matches on it. Two copies would drift, and the failure would
// be silent — a save waiting on one click would report as a game the peer does
// not have.
//
// It deliberately contains no "not found": that phrase is how isGameNotFound
// recognises a genuinely untracked game, and the two states must not collapse
// into one.
const AwaitingFolderMessage = "This device has not been given a folder for this game yet"

// isAwaitingFolder reports whether the peer is holding this game until someone
// chooses where it lives there — as opposed to not tracking it at all.
func isAwaitingFolder(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), AwaitingFolderMessage)
}

// SyncBusy reports whether a sync for this game is running, or queued behind
// one that is.
//
// It exists for tests, which otherwise have no way to know when a sync has
// finished and resort to sleeping for a duration that looked long enough on
// the machine it was written on. That duration is not a property of anything:
// under the race detector the same work takes several times longer, the sleep
// does not grow with it, and the next step begins while the previous one is
// still running. The failure then lands somewhere unrelated — a file that
// "never arrived" because it was still being sent.
//
// A queued sync counts as busy. It has not started, but it is going to, and
// work that follows it would interleave with it exactly the same way.
//
// So does a follow-up between being scheduled and starting. The sync that
// schedules one lets go of the game first, and the follow-up takes it again a
// moment later on a goroutine of its own; without counting that moment, a
// test waiting here was let through while a sync was about to run.
func (e *Engine) SyncBusy(gameID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.activeSyncs[gameID] || e.pendingSyncs[gameID] || e.followUps[gameID] > 0
}

// WaitSyncIdle waits until no sync of the game is running, at most for d: so
// that a game being untracked leaves behind what its last sync did record.
func (e *Engine) WaitSyncIdle(gameID string, d time.Duration) {
	for end := time.Now().Add(d); e.SyncBusy(gameID) && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
}

// queueLocked has the game synced again once what it is busy with now is done.
// e.mu is held.
func (e *Engine) queueLocked(ctx context.Context, gameID string) {
	if e.pendingSyncs == nil {
		e.pendingSyncs = map[string]bool{}
	}
	e.pendingSyncs[gameID] = true
	if !IsAutomatic(ctx) {
		if e.askedSyncs == nil {
			e.askedSyncs = map[string]bool{}
		}
		e.askedSyncs[gameID] = true
	}
}

// takeQueuedLocked takes a queued sync of the game off the queue, and counts
// it as a follow-up until it has run (SyncBusy). asked is whether any of the
// requests it stands for was somebody's. e.mu is held.
func (e *Engine) takeQueuedLocked(gameID string) (rerun, asked bool) {
	rerun, asked = e.pendingSyncs[gameID], e.askedSyncs[gameID]
	delete(e.pendingSyncs, gameID)
	delete(e.askedSyncs, gameID)
	if rerun {
		if e.followUps == nil {
			e.followUps = map[string]int{}
		}
		e.followUps[gameID]++
	}
	return rerun, asked
}

func (e *Engine) launchQueuedSync(gameID string, peers []Peer, asked bool) {
	e.Log("info", fmt.Sprintf("running queued follow-up sync for %s", gameID))
	go func() {
		defer func() {
			e.mu.Lock()
			if e.followUps[gameID]--; e.followUps[gameID] <= 0 {
				delete(e.followUps, gameID)
			}
			e.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if !asked {
			ctx = Automatic(ctx)
		}
		if e.OnlinePeers != nil {
			peers = e.OnlinePeers()
		}
		if len(peers) == 0 {
			e.Log("warn", fmt.Sprintf(
				"queued follow-up sync for %s found no reachable devices — "+
					"it will go out on the next sync", gameID))
			return
		}
		if _, err := e.SyncGame(ctx, gameID, peers); err != nil && !errors.Is(err, ErrAutoSyncOff) {
			e.Log("warn", fmt.Sprintf("queued follow-up sync for %s: %v", gameID, err))
		}
	}()
}

func (e *Engine) SyncGame(ctx context.Context, gameID string, onlinePeers []Peer) (map[string]Result, error) {
	// Every sync this device starts comes through here — a watched change, a
	// peer coming online, the periodic reconcile, a sync asked for by hand or
	// by a peer — so this is the one place a pause has to stop them.
	if e.Paused != nil && e.Paused() {
		return nil, ErrPaused
	}
	// Only the syncs somebody asks for, of a game that does not sync by
	// itself (autosync.go).
	if IsAutomatic(ctx) && !e.syncsAutomatically(gameID) {
		return nil, ErrAutoSyncOff
	}
	// A topology reservation excludes new syncs; queue their intent
	// before checking hold state to avoid waiting behind the write gate.
	e.mu.Lock()
	topologyChanging := e.topologyMutations[gameID]
	if topologyChanging {
		e.queueLocked(ctx, gameID)
	}
	e.mu.Unlock()
	if topologyChanging {
		return nil, ErrSyncQueued
	}
	// A game being played here is synced when the session ends (playing.go).
	if e.PlayingHere(gameID) {
		return nil, ErrPlayingHere
	}
	// A save emptied here is not synced until someone says whether that was
	// meant (hold.go).
	held, err := e.checkHoldSettled(ctx, gameID)
	if err != nil && errors.Is(err, ErrSettling) {
		// Topology may have started AFTER the early admission check and
		// blocked the hold reader. Preserve the sync request for replay.
		e.mu.Lock()
		changing := e.topologyMutations[gameID]
		if changing {
			e.queueLocked(ctx, gameID)
		}
		e.mu.Unlock()
		if changing {
			return nil, ErrSyncQueued
		}
		return nil, err
	}
	if err == nil && held {
		return nil, ErrHeld
	}
	e.mu.Lock()
	if e.topologyMutations[gameID] {
		e.queueLocked(ctx, gameID)
		e.mu.Unlock()
		return nil, ErrSyncQueued
	}
	if e.activeSyncs[gameID] {
		e.queueLocked(ctx, gameID)
		e.mu.Unlock()
		return nil, ErrSyncQueued
	}
	e.activeSyncs[gameID] = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.activeSyncs, gameID)
		rerun, asked := e.takeQueuedLocked(gameID)
		e.mu.Unlock()
		if rerun {
			e.launchQueuedSync(gameID, onlinePeers, asked)
		}
	}()

	results := map[string]Result{}
	busy := false
	taken, passOn := e.takingsOf(gameID), false
	for i, peer := range onlinePeers {
		// Hard per-peer cap: a wedged transport must never hold
		// activeSyncs forever (which would silently block every future
		// sync of this game until an app restart).
		peerCtx, cancel := context.WithTimeout(ctx, perPeerSyncTimeout)
		res, err := e.SyncWithPeer(peerCtx, gameID, peer)
		cancel()
		e.forgetIfSwitched(gameID)
		if now := e.takingsOf(gameID); now != taken {
			// The save here is another one now, and the devices before this one
			// have compared theirs with the one it was. Nothing else would tell
			// them before the next routine check: the watcher takes no notice of
			// what a sync writes. A device they don't sync with could be the
			// only other one that has it.
			taken, passOn = now, i > 0
		}
		if err == nil && res.Status == "peer_busy" {
			// Nothing was compared, so nothing is stamped, and it is not a
			// failure: the peer was writing this game for a sync of its own.
			// The follow-up below asks again.
			results[peer.ID] = res
			busy = true
			continue
		}
		if err == nil && res.Status == "auto_sync_off" {
			// Turned off on that device, and so here now: nor is the game
			// synced with the others.
			results[peer.ID] = res
			break
		}
		if errors.Is(err, errSaveUnwritable) {
			// Said once when it was found (unwritable.go); waiting meanwhile.
			results[peer.ID] = Result{Status: "unwritable", PeerID: peer.ID, PeerName: peer.Name}
			continue
		}
		if errors.Is(err, ErrPeerPaused) {
			e.Log("info", fmt.Sprintf("%s has paused syncing; %s will sync with it when it resumes", peer.Name, gameID))
			results[peer.ID] = Result{Status: "peer_paused", PeerID: peer.ID, PeerName: peer.Name}
			continue
		}
		if err != nil {
			e.Log("error", fmt.Sprintf("sync %s with %s failed: %v", gameID, peer.Name, err))
			results[peer.ID] = Result{Status: "error", PeerID: peer.ID, PeerName: peer.Name}
			continue
		}
		results[peer.ID] = res
		// Only a genuinely completed sync advances the "last synced" baseline.
		// Advancing it on a conflict (or error) would hide the still-unresolved
		// divergence from the NEXT sync, causing the peer to silently overwrite
		// its own changes instead of detecting the conflict and asking.
		switch res.Status {
		case "conflict", "peer_asking", "error", "unwritable", "peer_playing", "shape_mismatch":
		default:
			if res.same {
				e.recordSynced(gameID, peer.ID)
				continue
			}
			// The two devices talked and finished, which is what the
			// per-device stamp has always recorded. But the two do not hold
			// the same save of THIS game, as far as this device has seen, so
			// the per-game stamp stays where it was. The peer does not track
			// it, or is still waiting to be told where to keep it — "Synced
			// with Deck just now" on a game the Deck does not hold would be
			// the exact wrong answer to the question the stamp exists to
			// answer. Or it was asked to take this device's save, or to
			// delete files, and has not yet: it may be asking its own user
			// about it, or never get to it. Its report says when it has
			// (RefreshLineage), and so does the next sync that finds the two
			// the same.
			_ = e.Store.UpdatePeerLastSynced(peer.ID, syncedNow())
		}
	}

	// A peer still writing is asked again straight after this pass, through
	// the same follow-up a queued request takes. No pause is needed between:
	// the peer waits for its own writes to finish before it answers, so the
	// next request returns the moment it has. Bounded, so a device that never
	// finishes cannot keep this one asking.
	gaveUp := false
	e.mu.Lock()
	if e.busyFollowUps == nil {
		e.busyFollowUps = map[string]int{}
	}
	if busy {
		e.busyFollowUps[gameID]++
		if e.busyFollowUps[gameID] <= maxBusyFollowUps {
			e.queueLocked(ctx, gameID)
		} else {
			delete(e.busyFollowUps, gameID)
			gaveUp = true
		}
	} else {
		delete(e.busyFollowUps, gameID)
	}
	if passOn {
		e.queueLocked(ctx, gameID)
	}
	e.mu.Unlock()
	if gaveUp {
		e.Log("warn", fmt.Sprintf("another device has been applying a sync of %s for a while; this one will go out on the next sync", gameID))
	}
	return results, nil
}

// takingsOf is how often a sync has changed the save of a game here, or the
// branch it is on.
func (e *Engine) takingsOf(gameID string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.takings[gameID]
}

// noteTaking counts one more.
func (e *Engine) noteTaking(gameID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.takings == nil {
		e.takings = map[string]int{}
	}
	e.takings[gameID]++
}

// syncedNow is the timestamp format peers.last_synced has always used.
func syncedNow() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

// recordSynced stamps the moment a game was confirmed the same on this
// device and one peer: per device, which the conflict guard's legacy fallback
// reads, and per game and device, which is what a person asking "is my Deck
// up to date with this save?" needs. The two are written together so they
// cannot disagree about when.
func (e *Engine) recordSynced(gameID, peerID string) {
	e.recordSyncedAt(gameID, peerID, syncedNow())
}

// recordSyncedAt is recordSynced for a comparison that began at ts. The stamp
// says the two devices were the same as of that time, and a location with no
// merge base yet counts only the edits made after it as new. Stamped with the
// time the comparison ended instead, it reached past edits made while it ran
// — on a slow disk that is seconds — and an edit made on both devices then
// read as neither having changed: one quietly replaced the other.
func (e *Engine) recordSyncedAt(gameID, peerID, ts string) {
	_ = e.Store.UpdatePeerLastSynced(peerID, ts)
	_ = e.Store.UpdateGamePeerLastSynced(gameID, peerID, ts)
}

// SyncWithPeer runs the full state machine against a single peer.
func (e *Engine) SyncWithPeer(ctx context.Context, gameID string, peer Peer) (Result, error) {
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return Result{}, err
	}
	e.Log("info", fmt.Sprintf("syncing %q with %q (%s)", game.Name, peer.Name,
		map[bool]string{true: "WAN relay", false: "direct LAN"}[peer.Wan()]))

	// 1. Fetch remote manifest + branch info.
	isFile, _ := delta.ResolveLocalSaveFilePath(game.SavePath)
	query := ManifestQuery{
		Name: game.Name, SavePath: game.SavePath, IsFile: isFile,
		AppID: game.AppID, CoverURL: game.CoverURL,
	}
	remoteData, err := e.fetchManifest(ctx, peer, gameID, query)
	if err == nil && e.shareSyncList(ctx, gameID, peer, remoteData.SyncList) {
		remoteData, err = e.fetchManifest(ctx, peer, gameID, query)
	}
	if err != nil {
		// The peer simply isn't tracking this game (they untracked it, or
		// never had it). That's a stable state, not a transient network
		// interruption — surface it as "peer_missing" so the resync loop
		// stops hammering it every tick instead of retrying forever.
		// Checked first: this is a narrower, more informative case than
		// "the peer does not track this game", and reporting it as
		// peer_missing would tell the user nothing is wrong while their
		// save waits on a click at the other end.
		if isAwaitingFolder(err) {
			return Result{Status: "peer_awaiting_folder", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		// Being played there: its save comes when the session ends, sent by
		// that device. Before isSettling, whose message this one contains.
		if isPlaying(err) {
			e.notePeerPlaying(gameID, peer, game.Name)
			return Result{Status: "peer_playing", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		// The peer is still writing this game for a sync of its own, and
		// would otherwise have described a save half-way between two states
		// (settle.go). SyncGame asks again once it has finished.
		if isSettling(err) {
			e.Log("info", fmt.Sprintf("%s is still applying a sync of %q; asking again when it has finished", peer.Name, game.Name))
			return Result{Status: "peer_busy", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		// In another folder there, which it settles in a sync of its own.
		// Before isHeld, whose message this one contains.
		if isNewFolder(err) {
			return Result{Status: "peer_new_folder", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		// The peer's save was emptied there and it is waiting to be told
		// whether that was meant; nothing to take from it meanwhile.
		if isHeld(err) {
			return Result{Status: "peer_holding", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		// Held there as a folder of other files, while it is one file here
		// (shape.go). Nothing to take; said here too.
		if isShapeMismatch(err) {
			e.noteShapeClash(gameID, game.Name, peer, fmt.Sprintf(
				"it is the single file %s here, and a folder holding other files on that device", FileName(game.SavePath)))
			return Result{Status: "shape_mismatch", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		if isGameNotFound(err) {
			return Result{Status: "peer_missing", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		return Result{}, fmt.Errorf("fetch remote manifest: %w", err)
	}
	e.peerNotPlaying(gameID, peer.ID)
	// The answer can take a while, and somebody can have switched the branch
	// here meanwhile.
	if game, err = e.Store.GetGame(gameID); err != nil {
		return Result{}, err
	}
	// Which branch the peer is on, for the game page to say so. Only ever
	// shown as "at the last sync"; a failure to note it changes nothing.
	_ = e.Store.NotePeerBranch(gameID, peer.ID, remoteData.ActiveBranch, time.Now().UnixMilli())

	// The answer may have been that the game does not sync by itself any more
	// (autosync.go): then no save moves, unless somebody asked for this sync.
	if IsAutomatic(ctx) && !e.syncsAutomatically(gameID) {
		return Result{Status: "auto_sync_off", PeerID: peer.ID, PeerName: peer.Name}, nil
	}

	// One file here and a folder holding other files there, or the other way
	// round: nothing is followed, compared or written, and it is said
	// (shape.go). Before the branch below is followed, which empties this
	// save for the peer's files.
	if why := e.mainShapeClash(ctx, gameID, game, remoteData); why != "" {
		e.noteShapeClash(gameID, game.Name, peer, why)
		return Result{Status: "shape_mismatch", PeerID: peer.ID, PeerName: peer.Name}, nil
	}

	// 2. Branch alignment: local follows the remote's active branch.
	//
	// From the switch until the peer's save has been pulled into the branch,
	// this device's save is a folder emptied for a branch not yet filled —
	// held throughout, so nothing reads that as the save (settle.go): not the
	// peer asking for it, and not this device's own check for a save deleted
	// here. Let go once the pull is done, or on the way out.
	//
	// The switch also forgets what the two devices shared of the old branch
	// (store.SwitchActiveBranch). That is what makes following safe: the folder
	// is empty, and read against the old record of shared files it said every
	// file had been deleted here — which this sync then passed on, deleting
	// them on the device being followed. With no record, what the peer holds is
	// simply fetched.
	releaseAligned := func() {}
	defer func() { releaseAligned() }()
	aligned := false
	// Unless this device's is the later choice: then the peer is asked to
	// follow (branches.go).
	if remoteData.ActiveBranch != "" && game.ActiveBranch != remoteData.ActiveBranch &&
		e.peerIsToFollow(game, peer, remoteData) {
		e.Log("info", fmt.Sprintf("%s is still on the branch %q of %q — asking it to follow to %q",
			peer.Name, remoteData.ActiveBranch, game.Name, game.ActiveBranch))
		e.Transport.TriggerPeerPull(peer, gameID)
		return Result{Status: "triggered_peer_pull", Direction: "push", PeerID: peer.ID, PeerName: peer.Name}, nil
	}
	if remoteData.ActiveBranch == game.ActiveBranch {
		e.onSameBranch(game, peer, remoteData)
	}
	if remoteData.ActiveBranch != "" && game.ActiveBranch != remoteData.ActiveBranch {
		e.Log("warn", fmt.Sprintf("branch mismatch on %q: local %q vs remote %q — switching local",
			game.Name, game.ActiveBranch, remoteData.ActiveBranch))
		// Not seeded: this branch is being created to receive the peer's
		// state, which the rest of this sync pulls in. The local save is
		// preserved by the safety snapshot the switch takes.
		if _, err := e.Snapshots.CreateBranch(gameID, remoteData.ActiveBranch, false); err != nil &&
			!strings.Contains(err.Error(), "already exists") {
			return Result{}, err
		}
		releaseAligned = e.Writing(gameID)
		aligned = true
		if followed, err := e.followBranch(game, peer, remoteData); err != nil {
			return Result{}, err
		} else if !followed {
			return Result{Status: "peer_busy", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		game, err = e.Store.GetGame(gameID)
		if err != nil {
			return Result{}, err
		}
	}

	// Nothing is decided on a save part-way through being written here — a
	// conflict resolution taking the other side's files, say (settle.go).
	// Straight from disk after a switch above: this sync is the one writing
	// it, and waiting on itself would never end.
	ignoreRules := e.rulesFor(gameID)
	var localManifest delta.Manifest
	if aligned {
		localManifest, err = delta.BuildManifest(game.SavePath)
	} else {
		localManifest, err = e.readHeld(ctx, gameID, delta.PrimaryRoot, game.SavePath, ignoreRules) // behind.go
	}
	if err != nil {
		return Result{}, fmt.Errorf("build local manifest: %w", err)
	}

	// Apply this game's exclusion rules to BOTH sides, before anything is
	// compared, hashed or decided. From here on an excluded path simply does
	// not exist: it cannot be pulled, pushed, deleted, or counted into a merge
	// base. See ignore.go for why filtering the manifest at build time instead
	// would propagate a deletion of the very file being protected.
	unfilteredLocal, unfilteredRemote := localManifest, remoteData.Manifest
	// Filtered always, not only with rules: launcher files (delta.NeverSynced)
	// are left out the same way.
	localManifest = filterManifest(localManifest, ignoreRules)
	remoteData.unfiltered = unfilteredRemote
	remoteData.Manifest = filterManifest(remoteData.Manifest, ignoreRules)

	// 3. Existing unresolved conflict blocks further syncing — while there is
	// still something to decide. The two can come to hold the same save by
	// another way: one of them took the other's from the cloud, or somebody
	// copied it across. The question then stayed up for good, over two saves
	// with nothing between them.
	e.mu.Lock()
	existing := e.activeConflicts[gameID]
	e.mu.Unlock()
	if existing != nil {
		switch {
		case existing.Peer.ID == peer.ID && sameFiles(localManifest, remoteData.Manifest):
			e.Log("info", fmt.Sprintf("%q is the same on this device and %q now — the conflict is over", game.Name, peer.Name))
		case existing.Peer.ID == peer.ID && existing.fromPeer && !remoteData.asks(delta.PrimaryRoot):
			// It was that device's question, and it has been answered there.
			e.Log("info", fmt.Sprintf("%s is no longer asking which save of %q to keep", peer.Name, game.Name))
		case answeredElsewhere(existing.Peer.ID, existing.remoteHash, peer, e.Store.GetAgreedHash(gameID, peer.ID), localManifest.ManifestHash(), remoteData.Manifest.ManifestHash()):
			e.Log("info", fmt.Sprintf("%s has gone on with %s's save of %q — so does this device", peer.Name, existing.Peer.Name, game.Name))
			e.forgetDeletionsOf(gameID, delta.PrimaryRoot, pathsOf(remoteData.Manifest))
		case existing.Peer.ID == peer.ID && remoteData.askedAlready(delta.PrimaryRoot, localManifest.ManifestHash()):
			e.Log("info", fmt.Sprintf("%s is asking about this save of %q on another device — not here as well", peer.Name, game.Name))
		default:
			e.askThereOnly(gameID, peer, delta.PrimaryRoot, existing.Peer.ID, existing.remoteHash, remoteData.Manifest.ManifestHash(), remoteData)
			e.refreshConflict(gameID, existing, peer, localManifest, remoteData)
			return Result{Status: "conflict", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		e.clearConflict(gameID)
	}

	// The peer still holds the version "Keep mine" declined here: not a
	// change to take, but a choice it hasn't acted on yet (choices.go). It is
	// asked again; this device takes nothing from it meanwhile. Before the
	// repairs below, which would read the peer's save as agreed or changed.
	if localHash, remoteHash := localManifest.ManifestHash(), remoteData.Manifest.ManifestHash(); e.stillDeclined(gameID, peer, delta.PrimaryRoot, localHash, remoteHash) {
		end := notYet
		if !remoteData.asks(delta.PrimaryRoot) {
			end = e.bothDeclined(gameID, peer, delta.PrimaryRoot, localHash, remoteHash)
		}
		switch end {
		case askAgain:
			e.Log("warn", fmt.Sprintf("%q and %q were each told to keep their own save of %q — asking again",
				e.deviceName(), peer.Name, game.Name))
			e.Store.ClearPeerNote(gameID, peer.ID, store.NoteDeclined)
			e.registerConflict(gameID, peer, localManifest, remoteData)
			return Result{Status: "conflict", PeerID: peer.ID, PeerName: peer.Name}, nil
		case takeTheirs:
			// The ordinary sync below takes it: this device's save is the
			// agreed one here, so that the peer's reads as carried on.
			e.Log("info", fmt.Sprintf("%s keeps its own save of %q — going on with that one here, and this device's stays in its history",
				peer.Name, game.Name))
			e.Store.ClearPeerNote(gameID, peer.ID, store.NoteDeclined)
			e.questionsChanged(gameID)
		default:
			e.noteAsking(gameID, peer, delta.PrimaryRoot, remoteData)
			e.Log("info", fmt.Sprintf("%s still holds the version of %q declined with \"Keep mine\" — asking it again to take this device's",
				peer.Name, game.Name))
			e.Transport.TriggerPeerPull(peer, gameID)
			return Result{Status: "triggered_peer_pull", Direction: "push", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
	}

	// 4. Conflict detection (lineage + skew-tolerant mtimes).
	lastSyncMs := e.lastSyncMsOf(gameID, peer.ID, delta.PrimaryRoot)
	if slices.Contains(remoteData.NewFolders, delta.PrimaryRoot) {
		lastSyncMs = 0 // the peer's is in another folder since
	}
	newFolder := e.Store.NewFolder(gameID, peer.ID, delta.PrimaryRoot)      // newfolder.go
	storedBase := e.Store.AgreementWith(gameID, peer.ID, delta.PrimaryRoot) // as recorded, before any repair below
	agreedHash := storedBase.Hash

	// Self-heal a stale merge-base before judging anything against it.
	//
	// After a push this side deliberately leaves the base behind (see the
	// ratchet at the end of this function): the peer is the one that ends up
	// holding the new state, so convergence is recorded when it reports back
	// via sync-complete. That report travels the network, and if it is lost
	// the base stays frozen at a state neither side holds any more.
	//
	// A frozen base does not merely delay a conflict, it manufactures one.
	// DetectConflict asks whether BOTH sides moved off the base; once the
	// base is behind both of them, the answer is yes forever — so the next
	// ordinary one-sided edit reads as a two-way divergence and prompts on a
	// save the peer never touched.
	//
	// When the two sides hold the same files, that is a convergence provable
	// right here from data we already have, without waiting to be told. Bank
	// it. Directory-only differences count: they are not disagreements about
	// save content, and the sync creates the missing folder anyway.
	if agreedHash != "" && agreedHash != localManifest.ManifestHash() &&
		sameFiles(localManifest, remoteData.Manifest) {
		_ = e.Store.SetAgreedHash(gameID, peer.ID, localManifest.ManifestHash())
		agreedHash = localManifest.ManifestHash()
	}
	// The same repair for the case the one above cannot reach: the sides no
	// longer hold the same files, because this device carried on and changed
	// something after the push. That is the ordinary case — the user played
	// the game — and it is precisely when a stranded base bites, because
	// sameFiles is false and nothing else ever advances it.
	//
	// The push itself is still provable though. If the peer is holding
	// exactly the state we handed it, it applied that push, whatever became
	// of its report. Both sides verifiably held that hash, which is the
	// definition of a merge-base, so bank it and judge the divergence from
	// there instead of from a state neither side has held for hours.
	//
	// The record is cleared the moment any convergence is recorded (see
	// SetAgreedHash), so a non-empty one here means a push really is still
	// outstanding rather than merely having happened at some point. Without
	// that, a record left over from an earlier push would match again if the
	// peer ever returned to that state, dragging the base backwards onto it
	// and skipping a conflict that a later agreement had earned.
	//
	// The record of which files both sides hold is repaired with it: the
	// report is also what records that, so a lost one left a file this device
	// had just handed over out of it. Deleted here before the watcher noted
	// the deletion, that file read as one the peer had and this device never
	// did, and it was fetched straight back — the deletion undone, on Windows
	// CI as TestWatchAutoSyncChain's "deletion never auto-synced to B". Both
	// held exactly the pushed state, so its files are what was shared — the
	// repair extra locations make too (multiroot.go).
	//
	// Not while the game is held as emptied (hold.go). That record is then
	// kept on purpose: "put them back" with no snapshot to restore takes the
	// files out of it, so that the next sync fetches them from the peer.
	// Written back here, they read as deleted on this device instead, and the
	// deletions went to the peer — both devices lost the save
	// (TestEmptiedFolder_PutBackWithoutASnapshotFetchesThem on Linux CI).
	if pushed := e.Store.GetPushedHash(gameID, peer.ID); pushed != "" {
		if remoteHash := remoteData.Manifest.ManifestHash(); agreedHash != remoteHash && remoteHash == pushed {
			if !e.puttingBackWith(gameID, peer.ID) {
				e.persistLineage(gameID, peer.ID, remoteData.Manifest, remoteData.Manifest)
			}
			_ = e.Store.StartFrom(gameID, peer.ID, delta.PrimaryRoot, remoteHash)
			agreedHash = remoteHash
		}
	}
	// And the same proof from the other direction: the peer pulled a state this
	// device served it, and holds it still — both held it, so it is a base.
	// Matched on the peer's save as served, before this side's exclusion rules
	// filtered it, which is how it was recorded; banked in today's filtered
	// terms. Only against the base it was served under (served.go).
	//
	// The record of which files both hold is repaired with it, as the push
	// proof above does and for the same reason: without it, a file the peer
	// took from what was served and this device deleted before the watcher
	// noted it read as one the peer had and this device never did, and was
	// fetched back. And not while the game is held as emptied, for the same
	// reason as above. Safe since untracking forgets what was served
	// (ForgetServed): a re-tracked game no longer banks a state served before.
	if remoteHash := remoteData.Manifest.ManifestHash(); agreedHash != remoteHash && !newFolder &&
		e.servedUnderBase(gameID, peer.ID, unfilteredRemote.ManifestHash(), storedBase) {
		if !e.puttingBackWith(gameID, peer.ID) {
			e.persistLineage(gameID, peer.ID, remoteData.Manifest, remoteData.Manifest)
		}
		_ = e.Store.StartFrom(gameID, peer.ID, delta.PrimaryRoot, remoteHash)
		agreedHash = remoteHash
	}

	// A merge base recorded before the exclusion rules existed was hashed over
	// the whole save, so it cannot equal either side's filtered hash — and a
	// base that matches neither side reads as both having moved: a conflict on
	// the first sync after anyone adds a rule.
	//
	// So is one recorded under the rules the game had before (formerrules.go).
	agreedHash, neverAgreed := e.inTodaysTerms(gameID, agreedHash, localManifest, remoteData.Manifest, unfilteredLocal, unfilteredRemote)

	if !aligned && !neverAgreed {
		agreedHash = e.sincePutBack(gameID, game.Name, peer, delta.PrimaryRoot, agreedHash, localManifest, remoteData.Manifest,
			remoteData.Agreed[delta.PrimaryRoot].Agreement) // putback.go
	}

	// Nothing agreed yet, and both hold a save: one of them may have held the
	// other's before, which makes it a base like any other (heldstate.go). The
	// record of shared files is what that state held, as for the push proof;
	// not while the game is held as emptied, for the same reason.
	if agreedHash == "" {
		if base := e.heldBase(ctx, gameID, peer, query, localManifest, remoteData.Manifest); base != "" {
			shared, whose := localManifest, peer.Name+" has held this device's save"
			if base == remoteData.Manifest.ManifestHash() {
				shared, whose = remoteData.Manifest, "this device has held "+peer.Name+"'s save"
			}
			if !e.puttingBackWith(gameID, peer.ID) {
				e.persistLineage(gameID, peer.ID, shared, shared)
			}
			_ = e.Store.StartFrom(gameID, peer.ID, delta.PrimaryRoot, base)
			agreedHash = base
			e.Log("info", fmt.Sprintf("first sync of %q with %q: %s before, so it is not asked which to keep", game.Name, peer.Name, whose))
		}
	}

	// The states the two have held say which carries on from the other, if they
	// know it (behind.go).
	side := unknownBehind
	if !aligned && !neverAgreed {
		side = e.whoIsBehind(ctx, gameID, peer, delta.PrimaryRoot, agreedHash, localManifest, remoteData.Manifest, remoteData)
	}
	if side != unknownBehind {
		agreedHash = e.bankBehind(gameID, peer, delta.PrimaryRoot, side, localManifest, remoteData.Manifest)
		e.Log("info", fmt.Sprintf("%q: %s", game.Name, map[sideBehind]string{
			peerBehind: "this device has had the save " + peer.Name + " has, and gone on from it",
			thisBehind: peer.Name + " has had the save here, and gone on from it",
		}[side]))
	}

	// Both moved off the base, as far as it says. But a save can also have gone
	// between the two through the cloud, which no direct sync was there to
	// record: then one of them is at a save the other carried on from, and only
	// behind (saverecord.go). Looked at first where the game has other
	// locations, whose bases are judged on their own after this one is settled.
	//
	// Only when the states held do not know. The record names snapshots, and a
	// save put back is the same files as one from before: a save on its way to
	// the restored one read as made after it, and the restore was undone.
	//
	// Not after switching branch above: the save here is a folder emptied for a
	// branch not yet filled, and no record is about it.
	//
	// Which folders the other locations are in is noted before the record is
	// read: one changed after that does not get what was found for the folder
	// it replaced (CommitRefreshedRootLineage). One changed before took the
	// record with it.
	rootGenerations, generationsErr := e.Store.GameRootsMappedSince(gameID)
	if shared := e.sharedRoots(gameID, remoteData); !aligned && !neverAgreed && side == unknownBehind && generationsErr == nil &&
		(len(shared) > 0 || DetectConflict(localManifest, remoteData.Manifest, lastSyncMs, agreedHash)) {
		if base, whose, ok := e.carriedOn(ctx, game, localManifest, remoteData.Manifest, peer, remoteData.SaveRecord); ok {
			was := agreedHash
			agreedHash = e.bankCarriedOn(gameID, peer, localManifest, remoteData.Manifest, base, shared, rootGenerations)
			if agreedHash != was {
				e.Log("info", fmt.Sprintf("%q: %s", game.Name, map[string]string{
					"theirs": "this device's save carries on from the one " + peer.Name + " has",
					"ours":   peer.Name + "'s save carries on from the one here",
				}[whose]))
			}
		}
	}

	// A save that differs from the agreed state only by deletions the other
	// device asked for, arriving while this runs, has not changed of its own
	// accord (peerdeleted.go).
	judged := localManifest
	if side == unknownBehind {
		judged = e.unchangedButForPeerDeletions(gameID, peer.ID, delta.PrimaryRoot, localManifest, agreedHash)
	}

	// The lineage: which files both sides have held. Read before the conflict
	// check, which needs it to tell a side that is behind from one that moved.
	lineageFiles, lineageDirs, err := e.lineageSets(gameID, peer.ID)
	if err != nil {
		return Result{}, err
	}
	// The lineage is filtered too, and this is the half that is easy to
	// forget: on a game that synced BEFORE the rule was written, the excluded
	// path is still recorded as shared. Leave it there and the decision reads
	// "we both had this and now I do not" — and propagates a deletion of the
	// file the rule exists to protect.
	lineageFiles = filterLineage(lineageFiles, ignoreRules)
	lineageDirs = filterLineage(lineageDirs, ignoreRules)

	// A side that is merely behind the other has not diverged from it, whatever
	// the clocks and the base say (OnlyBehind).
	if DetectConflict(judged, remoteData.Manifest, lastSyncMs, agreedHash) &&
		!OnlyBehind(judged, remoteData.Manifest, lineageFiles) {
		if !aligned && e.declineAsBefore(gameID, peer, delta.PrimaryRoot, localManifest, remoteData.Manifest, remoteData) {
			return Result{Status: "triggered_peer_pull", Direction: "push", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		if remoteData.askedAlready(delta.PrimaryRoot, localManifest.ManifestHash()) {
			e.Log("info", fmt.Sprintf("%s is already asking about this version of %q", peer.Name, game.Name))
			return Result{Status: "peer_asking", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		e.registerConflict(gameID, peer, localManifest, remoteData)
		return Result{Status: "conflict", PeerID: peer.ID, PeerName: peer.Name}, nil
	}

	// The peer took the save of a third device, one that "Keep mine" declined
	// here. Against what the two last agreed on it reads as a newer save, and
	// taken as one it replaced the save that was kept. Unless the peer had this
	// device's save and went on from it: then that is the later choice.
	if side == unknownBehind && !aligned && !sameFiles(localManifest, remoteData.Manifest) &&
		e.declineAsBefore(gameID, peer, delta.PrimaryRoot, localManifest, remoteData.Manifest, remoteData) {
		return Result{Status: "triggered_peer_pull", Direction: "push", PeerID: peer.ID, PeerName: peer.Name}, nil
	}

	// 5. Classification.
	// The agreed base goes in too: it is what lets an mtime tie be settled by
	// which side actually moved, rather than always going to the remote.
	//
	// And the deletions this device recorded. The lineage above is rebuilt from
	// the intersection of the two manifests, so it stops proving a file was
	// ever shared the moment that file is deleted here — which is how a deleted
	// save came back. A recorded deletion does not depend on the lineage
	// surviving, and is only acted on when the peer's copy still hashes to
	// exactly what was deleted; see ComputeWithDeletions.
	//
	// Excluded paths are filtered out for the same reason the lineage is: a
	// rule change must never be able to reach across and remove a peer's file.
	deleted := e.deletionsToPassOn(gameID, delta.PrimaryRoot, peer, localManifest, remoteData.Manifest, agreedHash, remoteData.asked)
	for path := range deleted {
		if excluded(ignoreRules, path) {
			delete(deleted, path)
		}
	}
	//
	// The base goes in as the conflict check above read it: a save here that
	// differs from it only by the deletions the peer asked for is the side
	// that has not moved (directionBase).
	lineageFiles, lineageDirs = e.withToDelete(gameID, delta.PrimaryRoot, peer, localManifest, remoteData, lineageFiles, lineageDirs) // handover.go
	decision := compute(localManifest, remoteData.Manifest, lineageFiles, lineageDirs, agreedHash, directionBase(agreedHash, judged, localManifest), deleted)

	// The peer asked this device to pull, and this device would answer by
	// asking it to pull again, with neither side changed since: the two
	// disagree about which save is newer, and would go on asking each other
	// forever (pushloop.go). Both versions stay; the user decides.
	if e.pushLoop(gameID, peer.ID, decision, localManifest.ManifestHash(), remoteData.Manifest.ManifestHash()) {
		e.Log("warn", fmt.Sprintf("%q and %q each hold %q as newer than the other's and keep asking each other to take it — holding it for a decision instead",
			e.deviceName(), peer.Name, game.Name))
		e.registerConflict(gameID, peer, localManifest, remoteData)
		return Result{Status: "conflict", PeerID: peer.ID, PeerName: peer.Name}, nil
	}

	// The peer is waiting for its user to choose between the two, and would
	// not take what this sync is about to send it (undecided.go).
	if peerWantsAnAnswer(remoteData, delta.PrimaryRoot, decision) {
		if !aligned && e.declineAsBefore(gameID, peer, delta.PrimaryRoot, localManifest, remoteData.Manifest, remoteData) {
			return Result{Status: "triggered_peer_pull", Direction: "push", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		e.Log("info", fmt.Sprintf("%s is asking which save of %q to keep — asking here too", peer.Name, game.Name))
		e.registerPeersConflict(gameID, peer, localManifest, remoteData)
		return Result{Status: "conflict", PeerID: peer.ID, PeerName: peer.Name}, nil
	}

	if !decision.HasChanges() {
		e.Log("success", fmt.Sprintf("%q already in sync with %q", game.Name, peer.Name))
		e.persistLineage(gameID, peer.ID, localManifest, remoteData.Manifest)
		e.clearLeft(gameID, delta.PrimaryRoot, peer.ID)
		// How the peer came to this save leads to the save here too, as when
		// it is taken: a file the peer got and deleted again must not be
		// fetched from a third device that still has it.
		e.noteTaken(gameID, delta.PrimaryRoot, agreedHash, remoteData.Manifest, remoteData)
		// Both sides verifiably identical: this is a convergence point.
		_ = e.Store.SetAgreedHash(gameID, peer.ID, localManifest.ManifestHash())
		// The peer must record this state too: it took no part in this
		// exchange beyond serving its manifest, and without lineage or a
		// last-synced time on its side, its NEXT pull from us misreads its
		// own (identical) copy as a divergent change — a false conflict.
		// The event carries the verified hash so the peer can safely
		// re-confirm identity against its own current files (see
		// ConfirmInSync).
		e.Transport.ReportSyncEvent(peer, gameID, "in-sync", map[string]any{
			"peerName":     e.deviceName(),
			"manifestHash": localManifest.ManifestHash(),
		})
		// The primary location agreeing says nothing about the others, which
		// are read through the gate — so the branch hold goes first.
		releaseAligned()
		rootsAgree := e.syncExtraRoots(ctx, gameID, game, peer, remoteData)
		e.noteSameSave(ctx, gameID, peer, remoteData, false)
		return Result{Status: "in_sync", Direction: "none", same: rootsAgree}, nil
	}

	if emptiedUnconfirmed(remoteData.Manifest.Files, decision, remoteData.DeletionConfirmed) {
		e.Log("info", fmt.Sprintf("%q holds none of %q's save files now, and has not confirmed deleting them — keeping this device's copies",
			peer.Name, game.Name))
		return Result{Status: "peer_holding", PeerID: peer.ID, PeerName: peer.Name}, nil
	}
	e.keepHeldFiles(gameID, "", game.Name, peer, &decision)
	handedOverDeletion := e.handOverEmptying(gameID, peer, localManifest.Files, &decision)

	// A sync about to delete a large part of a save — here or on the peer —
	// stops and asks instead. emptiedUnconfirmed above covers a save emptied
	// completely; this covers one gutted partly, which is what a partial copy
	// on one device turns into once it is read as the other's deletions. Two
	// waves of that took tens of thousands of files out of a save before
	// anyone was asked. A deletion someone confirmed on purpose
	// (handedOverDeletion, DeletionConfirmed) is not second-guessed.
	if !handedOverDeletion && !remoteData.DeletionConfirmed {
		if n, total := massDeletion(localManifest, remoteData.Manifest, decision); n > 0 {
			e.Log("warn", fmt.Sprintf("syncing %q with %q would delete %d of %d files — holding it for a decision instead",
				game.Name, peer.Name, n, total))
			e.registerConflict(gameID, peer, localManifest, remoteData)
			return Result{Status: "conflict", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
	}

	// Deleting here what the peer no longer has: only if it still does not
	// (peermoved.go). Nothing has been changed yet; SyncGame runs it again.
	if e.peerRegainedDeletions(ctx, gameID, peer, query, ignoreRules, decision) {
		return Result{Status: "peer_busy", PeerID: peer.ID, PeerName: peer.Name}, nil
	}

	e.handOver(gameID, delta.PrimaryRoot, peer, remoteData.Manifest, remoteData, &decision)

	// Nothing below is about files arriving, only about local files leaving.
	// A pull that brings files this device never held destroys nothing.
	atRisk := filesAtRisk(localManifest, decision)

	// Take the copy before doing the damage, rather than reasoning about
	// whether the damage is survivable.
	//
	// The check underneath used to stand alone: it asked whether the save held
	// anything no snapshot captured and, if so, refused to sync and raised a
	// conflict. That protects the files but it answers a whole-save question
	// about a per-file danger — one edit anywhere blocked every sync for the
	// game — and it leans on a record that only the watcher's automatic
	// snapshot ever wrote, so it was as likely to be stale as accurate.
	//
	// A snapshot here removes the question. Whatever these files hold now is
	// recoverable from this moment on, so the sync can proceed on its merits.
	//
	// And if it cannot be taken, the sync stops. There used to be a fallback
	// that consulted Game.LastManifestHash to guess whether overwriting
	// unprotected files was survivable, which is the wrong shape of answer
	// twice over: that value is maintained by other subsystems and goes stale
	// without anyone noticing, and guessing is not what to do when the honest
	// statement is "your save could not be backed up". Refusing is visible and
	// fixable — a full disk, a missing backups folder — where overwriting a
	// save with no copy behind it is neither.
	var kept store.Snapshot
	if len(atRisk) > 0 {
		var err error
		if kept, err = e.Snapshots.CreateBeforeReplacing(gameID, "before sync replaced local files"); err != nil {
			e.Log("error", fmt.Sprintf(
				"not syncing %q with %q: %d local file(s) would be replaced and they could not be snapshotted first: %v",
				game.Name, peer.Name, len(atRisk), err))
			return Result{}, fmt.Errorf(
				"refusing to replace %d local file(s) for %q: they could not be snapshotted first: %w",
				len(atRisk), game.Name, err)
		}
	}

	// 6-8 change this device's save, and from the first deletion to the last
	// file pulled it is a mixture of before and after that nobody holds. Held
	// across all three rather than per step: the gap between deleting and
	// pulling is as much a mixture as the middle of a pull (settle.go).
	// Released before step 9, which asks the peer to come and read it.
	applied := e.Writing(gameID)

	var (
		remoteLeft    delta.Manifest
		afterDeleting *delta.Manifest
		change        replacing
	)
	apply := func() error {
		if err := e.waitUntilFree(primaryRootOf(game), decision.FilesToPull, decision.FilesToDeleteLocally); err != nil {
			return err
		}
		// Not over what the game has written since the save was read: no
		// snapshot holds it. The sync runs again, and sees it.
		if e.movedHere(primaryRootOf(game), localManifest, decision) {
			return errSaveMoved
		}
		change = e.replacing(gameID, delta.PrimaryRoot, kept.ID, remoteData.Manifest, decision.FilesToPull, decision.DirsToPull)
		// 6. Apply deletions (propagate to peer + locally).
		e.noteLeavesPeerAt(gameID, delta.PrimaryRoot, decision, localManifest, remoteData.Manifest)
		remoteLeft, afterDeleting = e.propagateDeletions(ctx, peer, gameID, primaryRootOf(game), decision, query, remoteData.Manifest)
		deleting := time.Now()
		if err := e.applyLocalDeletions(gameID, primaryRootOf(game), localManifest, decision); err != nil {
			return err
		}
		if n := len(decision.FilesToDeleteLocally); n > 0 {
			e.RecordActivity(store.ActivityEvent{GameID: gameID, Kind: store.ActivityDeleted, Device: peer.Name, Files: n})
			e.DeletionsShared(gameID, delta.PrimaryRoot, peer, hashesOf(localManifest, decision.FilesToDeleteLocally))
			e.noteEmptiedByPeer(gameID, deleting)
		}

		// 7. Create pulled directories (parents first).
		e.createPulledDirs(gameID, game, decision.DirsToPull)
		return nil
	}

	// 8. Pull changed files, and do 6 and 7 once they are all here.
	//
	// The copy kept of the save that arrives is of every location, and the
	// others come last: then it is made after them.
	given := remoteData
	copyLater := len(decision.FilesToPull) > 0 && len(e.sharedRoots(gameID, remoteData)) > 0
	if copyLater {
		given.LatestSnapshot, given.SaveRecord = nil, nil
	}
	if len(decision.FilesToPull) > 0 {
		err = e.pullFiles(ctx, peer, gameID, game, primaryRootOf(game), localManifest, given, decision.FilesToPull, apply, decision.pullIntent()...)
	} else {
		err = e.placeNow(game, apply)
	}
	change.over(err)
	if err != nil {
		applied()
		if errors.Is(err, errSaveMoved) {
			e.Log("info", fmt.Sprintf("%q changed while it was being synced with %s — comparing again", game.Name, peer.Name))
			return Result{Status: "peer_busy", PeerID: peer.ID, PeerName: peer.Name}, nil
		}
		return Result{}, err
	}
	if decision.OnlyPulls() {
		// Before anybody can read the save again: a game, or a restore, can
		// change it in the next moment, and the device told of that has to be
		// told that it goes on from this (behind.go).
		e.noteTaken(gameID, delta.PrimaryRoot, agreedHash, remoteData.Manifest, remoteData)
	}
	applied()
	// The branch this sync switched to (step 2) now holds the peer's save.
	releaseAligned()

	// 9. Trigger a reciprocal pull when we hold newer content.
	//
	// handedOver is the state the peer is about to take, captured BEFORE it is
	// told to pull. It becomes the push record, and it has to be read here
	// rather than after the sync: the whole point of that record is to be a
	// hash the peer can later be observed holding, and a save re-read at the
	// end of the sync has already moved on for any game that writes while it
	// is running — which is the case the record exists for. A hash this device
	// reached after the peer had pulled names a state nobody else ever held,
	// so the repair that looks for it can never fire.
	//
	// It costs one extra walk of the save folder, on push syncs only. Reading
	// it is the only way to be accurate: local files changed in steps 6-8, so
	// neither the decision-time manifest nor the post-sync one describes what
	// the peer is being offered.
	//
	// Still an approximation — the peer pulls asynchronously and could take a
	// newer state than this. That direction is safe: a push record that no
	// longer matches simply fails to redeem the base, whereas the repair only
	// ever acts on an exact match with what the peer reports holding.
	var handedOver string
	if decision.HasPush() {
		// Less what is excluded here: that is how the peer's save is read when
		// it is looked for.
		if m, err := e.ReadManifest(ctx, gameID, game.SavePath); err == nil {
			handedOver = filterManifest(m, ignoreRules).ManifestHash()
		}
		e.Log("info", fmt.Sprintf("local has newer content; triggering %q to pull", peer.Name))
		// Everything the peer has is here by now, or its files would have been
		// pulled or asked about. It may come and read this (newfolder.go).
		e.Store.SettleNewFolder(gameID, peer.ID, delta.PrimaryRoot)
		e.Transport.TriggerPeerPull(peer, gameID)
	}

	// 10. Record the post-sync lineage. The fresh manifest captures files
	// we just pulled — but it must be MERGED with the decision-time
	// manifest: a file deleted locally while this sync ran was still
	// verifiably on both sides, and dropping it from the lineage here
	// would make the next pass misread the peer's copy as a brand-new
	// remote file and resurrect it, instead of propagating the deletion.
	//
	// And with what this sync pulled: see withPulled.
	freshManifest, freshErr := e.readHeld(ctx, gameID, delta.PrimaryRoot, game.SavePath, ignoreRules)
	if freshErr == nil {
		e.persistLineage(gameID, peer.ID,
			withPulled(mergeManifestPaths(freshManifest, localManifest), remoteData.Manifest, decision.FilesToPull, decision.DirsToPull),
			remoteLeft)
	}

	// Convergence ratchet: after a pure pull (no push, no peer-side
	// deletions) we now hold exactly the remote's state — record it as the
	// agreed merge-base.
	//
	// Pushes and peer-deletions cannot ratchet here, because this side does
	// not yet know the peer applied anything; they converge when the peer
	// reports back (sync-complete → RefreshLineage) or the next in_sync pass
	// confirms. That was long assumed harmless on the grounds that a stale
	// base only ever errs toward an extra conflict prompt rather than toward
	// overwriting anything. Safe, but not harmless: if the report is lost the
	// base never advances at all, and a base stranded behind both sides turns
	// every subsequent one-sided edit into a false conflict. So record what
	// was handed over, and let the next sync prove the push landed by
	// observing the peer holding exactly it.
	same := false
	switch {
	case handedOverDeletion:
		// The peer was asked to delete in a sync of its own; nothing has been
		// agreed until it has, which its report or the next sync shows.
	case !decision.HasPush() &&
		len(decision.FilesToDeleteOnPeer) == 0 && len(decision.DirsToDeleteOnPeer) == 0:
		_ = e.Store.SetAgreedHash(gameID, peer.ID, remoteData.Manifest.ManifestHash())
		same = true
	case handedOver != "":
		// What the peer was actually offered, from step 9.
		_ = e.Store.SetPushedHash(gameID, peer.ID, handedOver)
	case freshErr == nil && afterDeleting != nil && afterDeleting.ManifestHash() == filterManifest(freshManifest, ignoreRules).ManifestHash():
		// The peer has been seen to hold the same as this device, now that it
		// deleted what it was asked to. Left to the push record below, that was
		// only found out if the next sync came before the peer's next change:
		// a save played on there, or restored, within a minute or so read as
		// changed on both, this device's own deletion being the second change.
		_ = e.Store.SetAgreedHash(gameID, peer.ID, afterDeleting.ManifestHash())
		same = true
	case freshErr == nil:
		// Peer-side deletions with no push: nothing was handed over, so the
		// state after this sync is the best description of where the peer is
		// being asked to end up.
		_ = e.Store.SetPushedHash(gameID, peer.ID, filterManifest(freshManifest, ignoreRules).ManifestHash())
	}

	// Extra locations sync last and on their own terms, so the primary save —
	// the thing anyone actually opened the app about — is already settled and
	// recorded before any of them is touched.
	rootsAgree := e.syncExtraRoots(ctx, gameID, game, peer, remoteData)
	if copyLater {
		// Made in the middle of the sync it held the other locations as they
		// were before it: going back to it put old settings beside a new save.
		if done, err := e.Reading(context.WithoutCancel(ctx), gameID); err == nil {
			e.mirrorSnapshot(gameID, game, peer, remoteData)
			done()
		}
		e.notifySyncConfirmed(gameID) // the history has changed since the sync was announced
	}
	if !decision.HasPush() {
		e.noteSameSave(ctx, gameID, peer, remoteData, false)
	}

	res := e.classifyResult(decision)
	res.same = same && rootsAgree
	return res, nil
}

func (e *Engine) classifyResult(d Decision) Result {
	switch {
	case d.HasPull() && d.HasPush():
		return Result{Status: "updated_bidirectional", Direction: "bidirectional"}
	case d.HasPull():
		return Result{Status: "updated", Direction: "pull"}
	case d.HasDeletions() && !d.HasPush():
		return Result{Status: "deletions_synced", Direction: "none"}
	default:
		return Result{Status: "triggered_peer_pull", Direction: "push"}
	}
}

// lastSyncMsOf is when this device last synced with a peer, for judging a
// location of a game the two have nothing agreed on — or 0 if they have never
// synced that location, whatever else they have.
//
// The time is kept per device. A game added on two devices that already synced
// others, each with progress of its own in it, was judged by when those had
// synced: neither save had changed since, so nothing was asked, and the older
// of the two was replaced.
func (e *Engine) lastSyncMsOf(gameID, peerID, root string) int64 {
	switch {
	case e.Store.HasSynced(gameID, peerID, root):
		return e.lastSyncTimeMs(peerID)
	case root == delta.PrimaryRoot:
		// Not since it was tracked again. Before that, perhaps.
		return e.Store.SyncedUntil(gameID, peerID)
	}
	return 0
}

func (e *Engine) lastSyncTimeMs(peerID string) int64 {
	peer, err := e.Store.GetPeer(peerID)
	if err != nil || !peer.LastSynced.Valid || peer.LastSynced.String == "" {
		return 0
	}
	t, err := time.Parse("2006-01-02T15:04:05.000Z", peer.LastSynced.String)
	if err != nil {
		if t2, err2 := time.Parse(time.RFC3339, peer.LastSynced.String); err2 == nil {
			return t2.UnixMilli()
		}
		return 0
	}
	return t.UnixMilli()
}

func (e *Engine) lineageSets(gameID, peerID string) (files, dirs map[string]struct{}, err error) {
	fileList, dirList, err := e.Store.GetSyncState(gameID, peerID)
	if err != nil {
		return nil, nil, err
	}
	return toSet(fileList), toSet(dirList), nil
}

// persistLineage records the paths BOTH sides verifiably had at the end of
// a successful sync — strictly the intersection of the two manifests.
//
// Recording local-only paths (as this once did) is how a user's file got
// deleted: after a push-trigger sync we recorded "the peer has this file"
// before the peer had actually pulled it. The peer's pull kept failing (AV
// lock on a fresh .exe), so on the next run "in lineage but missing on
// peer" was misread as "the peer deleted it" — and the local original was
// removed. Unconfirmed pushes must never enter the lineage; they join it
// on the first sync after the peer's manifest actually contains them.
//
// And the mirror of that, learned the same way: a path that IS in the lineage
// must not leave it while either side still holds the file. The intersection
// alone drops it the moment one side lacks it — but "in the lineage and
// missing on one side" is precisely the evidence that side deleted it, and it
// is the only evidence the next sync has. This is rebuilt from a fresh walk by
// three separate paths that all run asynchronously after a transfer (the end
// of a pull, RefreshLineage on the peer's sync-complete, ConfirmInSync on an
// in-sync report), so a file deleted right after it arrived was reliably
// erased from the record before any sync could act on it. The next sync then
// read the peer's copy as something new, pulled it back, and the deletion
// undid itself. Roughly five runs in six on Linux.
//
// So an entry is dropped only once BOTH sides lack it — a deletion that has
// propagated — and entries that at least one side still has survive every
// rebuild. Nothing new enters by this rule: a path has to have been in the
// intersection once already, which is the confirmation the paragraph above
// insists on.
func (e *Engine) persistLineage(gameID, peerID string, local, remote delta.Manifest) {
	files, dirs := IntersectLineage(local, remote)
	oldFiles, oldDirs, err := e.Store.GetSyncState(gameID, peerID)
	if err == nil {
		files = keepPendingDeletions(files, oldFiles, local.Files, remote.Files)
		dirs = keepPendingDirDeletions(dirs, oldDirs, local.Dirs, remote.Dirs)
	}
	// Excluded paths must never re-enter the record of what both sides hold.
	// Without a filter here a caller that forgot its own would write an
	// excluded file back in — and the next sync would read it as shared, then
	// as deleted, and propagate that.
	rules := e.rulesFor(gameID)
	files = filterPathList(files, rules)
	dirs = filterPathList(dirs, rules)
	if err := e.Store.SetSyncState(gameID, peerID, files, dirs); err != nil {
		e.Log("warn", fmt.Sprintf("persist sync lineage failed: %v", err))
	}
}

// keepPendingDeletions adds back the previously recorded paths that exactly
// one side still holds. Those are deletions in flight, and the record of them
// is what lets the next sync propagate rather than reverse them. Paths neither
// side has any more are converged and stay dropped. Sorted, so the stored
// lineage stays deterministic whichever rebuild wrote it.
func keepPendingDeletions(fresh, previous []string, local, remote map[string]delta.FileEntry) []string {
	if len(previous) == 0 {
		return fresh
	}
	seen := make(map[string]struct{}, len(fresh)+len(previous))
	out := make([]string, 0, len(fresh)+len(previous))
	for _, p := range fresh {
		seen[p] = struct{}{}
		out = append(out, p)
	}
	for _, p := range previous {
		if _, dup := seen[p]; dup {
			continue
		}
		_, onLocal := local[p]
		_, onRemote := remote[p]
		if onLocal || onRemote {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// keepPendingDirDeletions is keepPendingDeletions for directories.
func keepPendingDirDeletions(fresh, previous, localDirs, remoteDirs []string) []string {
	if len(previous) == 0 {
		return fresh
	}
	local, remote := toSet(localDirs), toSet(remoteDirs)
	seen := make(map[string]struct{}, len(fresh)+len(previous))
	out := make([]string, 0, len(fresh)+len(previous))
	for _, d := range fresh {
		seen[d] = struct{}{}
		out = append(out, d)
	}
	for _, d := range previous {
		if _, dup := seen[d]; dup {
			continue
		}
		if _, ok := local[d]; ok {
			seen[d] = struct{}{}
			out = append(out, d)
			continue
		}
		if _, ok := remote[d]; ok {
			seen[d] = struct{}{}
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}

// AddConfirmedLineage records paths a peer has told us it just pulled from us.
//
// Those files are confirmed present on both sides — the peer wrote them and
// said so — which is exactly the bar persistLineage sets for entering the
// lineage. Recording them here, from the peer's own report, closes the window
// where a file exists on both machines but neither has written it down: delete
// one in that window and the next sync reads it as "new on the peer" and pulls
// it back instead of propagating the delete.
//
// RefreshLineage already handled this, but by re-fetching the peer's whole
// manifest and re-walking the local disk. Both are slow, and slowest under the
// load that widens the window in the first place. This needs neither, so it
// lands while the round trip is still in flight; RefreshLineage still runs
// afterwards and remains the authority — this only ever ADDS paths, so if the
// two disagree the refresh corrects it.
//
// Merged, never replacing: this report describes one transfer, not the whole
// shared set, and overwriting the lineage with it would drop every other file
// the two devices agree on — which would then look like a mass deletion.
func (e *Engine) AddConfirmedLineage(gameID, peerID string, files []string) {
	e.AddConfirmedLineageForRoot(gameID, peerID, delta.PrimaryRoot, "", files)
}

// AddConfirmedLineageForRoot is AddConfirmedLineage for one save location.
//
// Every location reported into the main folder's record once, because the
// report did not say which it was. A second folder's settings.ini was then
// "shared" in the main save folder too — and the record keeps a path for as
// long as either device holds it there, so the first settings.ini the game
// wrote into its main folder read as one the other device had deleted, and
// was deleted.
//
// A location this device does not have is ignored rather than recorded
// against the main folder, which is the mistake this exists to stop.
//
// So is a report about another branch than the game is on here now. branch is
// "" from a peer that does not say.
func (e *Engine) AddConfirmedLineageForRoot(gameID, peerID, root, branch string, files []string) {
	e.addConfirmedLineageForRoot(gameID, peerID, root, branch, 0, files)
}

// AddConfirmedLineageForMappedRoot binds fast-path acknowledgement to the
// recipient's current root incarnation, including the SQLite write.
func (e *Engine) AddConfirmedLineageForMappedRoot(gameID, peerID, root, branch string, mappedMs int64, files []string) {
	e.addConfirmedLineageForRoot(gameID, peerID, root, branch, mappedMs, files)
}

func (e *Engine) addConfirmedLineageForRoot(gameID, peerID, root, branch string, mappedMs int64, files []string) {
	if len(files) == 0 {
		return
	}
	on := e.branchOf(gameID)
	if branch != "" && branch != on {
		return
	}
	// What it pulled was in the folder before this one: until this one is
	// settled with it, it is not served (newfolder.go).
	if e.Store.NewFolder(gameID, peerID, root) {
		return
	}
	if root != delta.PrimaryRoot {
		paths, err := e.Store.GameRootPaths(gameID)
		if err != nil {
			return
		}
		if _, ok := paths[root]; !ok {
			return
		}
	}
	existingFiles, existingDirs, err := e.Store.GetSyncStateForRoot(gameID, peerID, root)
	if err != nil {
		return
	}
	seen := make(map[string]struct{}, len(existingFiles)+len(files))
	merged := make([]string, 0, len(existingFiles)+len(files))
	for _, p := range append(append([]string{}, existingFiles...), files...) {
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		merged = append(merged, p)
	}
	// Excluded paths must not enter the record of what both sides hold, for
	// the same reason persistLineage filters them: the next sync would read an
	// excluded file as shared, then as deleted, and propagate that.
	merged = filterPathList(merged, e.rulesFor(gameID))
	sort.Strings(merged)
	if mappedMs > 0 {
		if _, err := e.Store.SetSyncStateForRootIfMapped(gameID, peerID, root, on, mappedMs, merged, existingDirs); err != nil {
			e.Log("warn", fmt.Sprintf("recording confirmed lineage failed: %v", err))
		}
	} else if root == delta.PrimaryRoot {
		if err := e.Store.SetSyncStateOnBranch(gameID, peerID, on, merged, existingDirs); err != nil {
			e.Log("warn", fmt.Sprintf("recording confirmed lineage failed: %v", err))
		}
	}
}

// mergeManifestPaths unions the path sets of two manifests (entries from a
// win on collision). Used to keep decision-time paths alive in the lineage
// even when they disappeared locally while the sync ran.
func mergeManifestPaths(a, b delta.Manifest) delta.Manifest {
	merged := delta.Manifest{Files: make(map[string]delta.FileEntry, len(a.Files)+len(b.Files))}
	for p, fe := range b.Files {
		merged.Files[p] = fe
	}
	for p, fe := range a.Files {
		merged.Files[p] = fe
	}
	seen := map[string]bool{}
	for _, d := range append(append([]string{}, a.Dirs...), b.Dirs...) {
		if !seen[d] {
			seen[d] = true
			merged.Dirs = append(merged.Dirs, d)
		}
	}
	return merged
}

// withPulled is m with the files and folders a sync has just taken from the
// peer added. When the pull finished they were on both sides, so they belong
// in the record of what the two share, whatever a read of the folder a
// moment later finds.
//
// The record used to come only from that later read and from the one the
// sync began with, and a file taken from the peer is in neither if it is
// deleted here in between: it was not here yet at the start, and gone again
// by the end. Left out of the record, the deletion was then read as the peer
// having a new file, and the next sync fetched it back rather than passing
// the deletion on. The window is short, which is why it showed only as an
// occasional failure under load (TestReverseDeletionPropagation).
//
// A name this system cannot store is left out: pullFiles skips it, so it was
// never here, and counting it as shared would read its absence as a deletion
// and delete it on the peer.
func withPulled(m, remote delta.Manifest, files, dirs []string) delta.Manifest {
	if len(files) == 0 && len(dirs) == 0 {
		return m
	}
	pulled := delta.Manifest{Files: make(map[string]delta.FileEntry, len(files))}
	for _, p := range files {
		fe, ok := remote.Files[p]
		if !ok || delta.UnrepresentableName(p) != "" {
			continue
		}
		pulled.Files[p] = fe
	}
	for _, d := range dirs {
		if delta.UnrepresentableName(d) == "" {
			pulled.Dirs = append(pulled.Dirs, d)
		}
	}
	return mergeManifestPaths(m, pulled)
}

// IntersectLineage returns the sorted file and dir paths present in both
// manifests — the only paths that may count as "synced on both sides".
func IntersectLineage(local, remote delta.Manifest) (files, dirs []string) {
	files = make([]string, 0, len(local.Files))
	for p := range local.Files {
		if _, ok := remote.Files[p]; ok {
			files = append(files, p)
		}
	}
	sort.Strings(files)

	remoteDirs := toSet(remote.Dirs)
	dirs = make([]string, 0, len(local.Dirs))
	for _, d := range local.Dirs {
		if _, ok := remoteDirs[d]; ok {
			dirs = append(dirs, d)
		}
	}
	sort.Strings(dirs)
	return files, dirs
}

// ConfirmInSync handles a peer's "in-sync" report: the peer verified both
// sides held identical content (claimedHash). If OUR current files still
// hash to that value, identity is re-proven right now on our own clock —
// so recording the lineage and last-synced time is safe (no clock-skew or
// stale-timestamp risk). If anything changed in the window, fall back to a
// plain lineage refresh and record no timestamp: the conflict guard's
// window must never shrink on unverified state.
func (e *Engine) ConfirmInSync(ctx context.Context, gameID string, peer Peer, claimedHash string) {
	at := e.whereSaveIs(gameID)
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return
	}
	// What is recorded here is what both devices hold, so it is read from a
	// save no sync is writing (settle.go).
	rules := e.rulesFor(gameID)
	local, err := e.readHeld(ctx, gameID, delta.PrimaryRoot, game.SavePath, rules)
	if err != nil {
		return
	}
	// The claim covers the main save folder only: the peer sends it before it
	// compares the other locations. A game that has others takes the long way,
	// which looks at them too, rather than being stamped as synced on the
	// strength of one folder (see RefreshLineage).
	//
	// Less what never syncs, here and below: a file of Steam's own beside the
	// save, or one excluded, is another on each device, and the two never read
	// as agreed.
	local = filterManifest(local, rules)
	paths, _ := e.Store.GameRootPaths(gameID)
	if claimedHash != "" && local.ManifestHash() == claimedHash && len(paths) == 0 {
		if e.inPlace(ctx, gameID, at, func() {
			e.persistLineage(gameID, peer.ID, local, local) // identical sides: lineage = our own paths
			_ = e.Store.SetAgreedHash(gameID, peer.ID, claimedHash)
			e.recordSynced(gameID, peer.ID)
			e.foundSame(gameID, peer, delta.PrimaryRoot, claimedHash)
		}) {
			e.notifySyncConfirmed(gameID)
		}
		return
	}
	e.RefreshLineage(ctx, gameID, peer)
}

// RefreshLineage re-fetches the peer's manifest and re-persists the shared
// lineage. Called when a peer reports it finished pulling from us: the
// files we pushed are now really on both sides, so they can safely enter
// the lineage (making future local deletions of them propagate instead of
// the file being pulled back).
func (e *Engine) RefreshLineage(ctx context.Context, gameID string, peer Peer) {
	// Taken before either side is read: whatever the comparison below finds,
	// it found as of no earlier than this, and an edit made while it runs —
	// after the peer's manifest was fetched, or after ours was read — must
	// still count as made after the time it stamps (recordSyncedAt).
	checkedAt := syncedNow()
	// And which save was read, for the same reason as the generations below.
	at := e.whereSaveIs(gameID)
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return
	}
	isFile, _ := delta.ResolveLocalSaveFilePath(game.SavePath)
	// Capture the LOCAL root generations before the remote manifest request.
	// A root remapped during that asynchronous request must not inherit its
	// predecessor's lineage or agreed hash.
	rootGenerations, err := e.Store.GameRootsMappedSince(gameID)
	if err != nil {
		return
	}
	remoteData, err := e.fetchManifest(ctx, peer, gameID, ManifestQuery{
		Name: game.Name, SavePath: game.SavePath, IsFile: isFile,
		AppID: game.AppID, CoverURL: game.CoverURL,
	})
	if err != nil {
		return
	}
	if remoteData.ActiveBranch != "" && remoteData.ActiveBranch != at.branch {
		return // another save: nothing the two share
	}
	// The lineage is what both sides hold, so neither side may be mid-write:
	// theirs is seen to by the manifest they served, ours by this (settle.go).
	rules := e.rulesFor(gameID) // as in ConfirmInSync
	local, err := e.readHeld(ctx, gameID, delta.PrimaryRoot, game.SavePath, rules)
	if err != nil {
		return
	}
	local, remoteData.Manifest = filterManifest(local, rules), filterManifest(remoteData.Manifest, rules)
	same := local.ManifestHash() == remoteData.Manifest.ManifestHash()
	if !e.inPlace(ctx, gameID, at, func() {
		// Two saves never synced share no file by having one of the same
		// name each. Written down as shared, it made them two that had been
		// synced (HasSynced), and one then replaced the other unasked.
		if same || e.Store.HasSynced(gameID, peer.ID, delta.PrimaryRoot) {
			e.persistLineage(gameID, peer.ID, local, remoteData.Manifest)
		}
	}) {
		return
	}
	rootsAgree := e.refreshRootLineage(ctx, gameID, at, remoteData, peer, rootGenerations)
	// Peer finished pulling: if both sides now hash identically, that's a
	// verified convergence — ratchet the merge-base. It is also the moment
	// the sync this side started actually finished, on both sides, checked
	// here against our own files and clock — the same footing ConfirmInSync
	// stamps on. The push itself said nothing of the game (SyncGame): this is
	// when the peer is known to hold it.
	//
	// Stamped only if the game's other locations agree as well. The time says
	// the game was confirmed the same on both devices, and it is what a
	// location with no merge base yet is judged against: stamping it while
	// that location differs moved the clock past edits nobody had compared,
	// and a change made on both devices then read as neither having changed.
	// One side's edit was overwritten with no conflict raised. It took a
	// report arriving late — after both edits — which under load it does.
	if same && e.inPlace(ctx, gameID, at, func() {
		_ = e.Store.SetAgreedHash(gameID, peer.ID, local.ManifestHash())
		e.foundSame(gameID, peer, delta.PrimaryRoot, local.ManifestHash())
		if rootsAgree {
			e.recordSyncedAt(gameID, peer.ID, checkedAt)
		}
	}) && rootsAgree {
		e.notifySyncConfirmed(gameID)
	}
}

func (e *Engine) notifySyncConfirmed(gameID string) {
	if e.Progress.OnSyncConfirmed != nil {
		e.Progress.OnSyncConfirmed(gameID)
	}
}

// refreshRootLineage does the same for a game's extra save locations.
//
// Without it those locations only ever get lineage on the side that STARTED a
// sync. The receiving side stays blank, and a blank lineage cannot tell "the
// other device deleted this file" from "the other device has never had it" —
// so it reads a deletion as a file it ought to push, and sends it straight
// back. The deletion undoes itself, on the very device that made it.
//
// That went unnoticed until extra locations became watched: before that,
// nothing ever prompted the receiving side to start a sync of one, so its
// empty lineage was never consulted.
//
// It reports whether every shared location holds the same on both sides; one
// that could not be read does not count as agreeing.
func (e *Engine) refreshRootLineage(ctx context.Context, gameID string, at saveAt, remoteData ManifestResponse, peer Peer, expected map[string]int64) bool {
	agree := true
	for _, sr := range e.sharedRoots(gameID, remoteData) {
		rules := e.rulesFor(gameID) // as in ConfirmInSync
		local, err := e.readHeld(ctx, gameID, sr.root.Name, sr.root.Path, rules)
		if err != nil {
			agree = false
			continue
		}
		// Missing in the snapshot is either an unmapped root or a legacy root
		// without a timestamp. The conditional Store write distinguishes these
		// atomically using the current root row and generation (zero for legacy).
		version := expected[sr.root.Name]
		local, sr.remote = filterManifest(local, rules), filterManifest(sr.remote, rules)
		files, dirs := e.rootLineagePaths(gameID, peer.ID, sr.root.Name, local, sr.remote)
		hash := ""
		if local.RootHash(delta.PrimaryRoot) == sr.remote.RootHash(delta.PrimaryRoot) {
			hash = local.RootHash(delta.PrimaryRoot)
			e.foundSame(gameID, peer, sr.root.Name, hash)
		} else {
			agree = false
			if !e.Store.HasSynced(gameID, peer.ID, sr.root.Name) {
				continue // as for the main folder in RefreshLineage
			}
		}
		committed := false
		e.inPlace(ctx, gameID, at, func() {
			committed, err = e.Store.CommitRefreshedRootLineage(gameID, peer.ID, sr.root.Name, version, files, dirs, hash)
		})
		if err != nil {
			e.Log("warn", fmt.Sprintf("refresh lineage for the %q location failed: %v", sr.root.Name, err))
			agree = false
		} else if !committed {
			// Root removed/re-added (or remapped), or the branch switched, while
			// this asynchronous request was in flight: the old manifests cannot authorize lineage.
			agree = false
		}
	}
	return agree
}

// registerConflict asks which save to go on with. registerPeersConflict does
// the same because the peer is asking.
func (e *Engine) registerConflict(gameID string, peer Peer, localManifest delta.Manifest, remoteData ManifestResponse) {
	e.addConflict(gameID, peer, localManifest, remoteData, false)
}

func (e *Engine) registerPeersConflict(gameID string, peer Peer, localManifest delta.Manifest, remoteData ManifestResponse) {
	e.addConflict(gameID, peer, localManifest, remoteData, true)
}

func (e *Engine) addConflict(gameID string, peer Peer, localManifest delta.Manifest, remoteData ManifestResponse, fromPeer bool) {
	e.mu.Lock()
	_, already := e.activeConflicts[gameID]
	e.mu.Unlock()
	if !already {
		e.RecordActivity(store.ActivityEvent{GameID: gameID, Kind: store.ActivityConflict, Device: peer.Name})
	}
	e.setConflict(gameID, peer, localManifest, remoteData, fromPeer)

	e.Log("warn", fmt.Sprintf("sync conflict on %q with %q: both sides modified since last sync", gameID, peer.Name))
	if e.Progress.OnConflict != nil {
		e.Progress.OnConflict(gameID)
	}
}

// refreshConflict brings a question that has waited up to date: either device
// can have been played on since it came up, and what is compared, and what
// "Keep mine" declines, is the save each has now.
func (e *Engine) refreshConflict(gameID string, c *Conflict, peer Peer, localManifest delta.Manifest, remoteData ManifestResponse) {
	if c.Peer.ID != peer.ID || (c.localHash == localManifest.ManifestHash() && c.remoteHash == remoteData.Manifest.ManifestHash()) {
		return
	}
	e.setConflict(gameID, peer, localManifest, remoteData, c.fromPeer)
	e.questionsChanged(gameID)
}

func (e *Engine) setConflict(gameID string, peer Peer, localManifest delta.Manifest, remoteData ManifestResponse, fromPeer bool) {
	localSnap := SnapshotInfo{ID: "current", Timestamp: time.UnixMilli(int64(localManifest.LatestMtime)).UTC().Format(time.RFC3339), Comment: "Current active saves"}
	if latest, err := e.Snapshots.LatestSnapshot(gameID, ""); err == nil {
		localSnap = SnapshotInfo{ID: latest.ID, Timestamp: latest.Timestamp, Comment: latest.Comment}
	}
	remoteSnap := SnapshotInfo{ID: "remote-current", Timestamp: time.UnixMilli(int64(remoteData.Manifest.LatestMtime)).UTC().Format(time.RFC3339), Comment: "Current peer saves"}
	if remoteData.LatestSnapshot != nil {
		remoteSnap = *remoteData.LatestSnapshot
	}

	// Capture comparison data while we hold both manifests, so the UI can
	// show which side is further along and exactly what differs.
	diffs := diffManifests(localManifest, remoteData.Manifest)
	counts := map[string]int{}
	for _, d := range diffs {
		counts[d.Status]++
	}
	const maxDiffFiles = 100
	total := len(diffs)
	if len(diffs) > maxDiffFiles {
		diffs = diffs[:maxDiffFiles]
	}

	e.mu.Lock()
	e.activeConflicts[gameID] = &Conflict{
		Peer: peer, LocalSnap: localSnap, RemoteSnap: remoteSnap,
		LocalStats:     manifestStats(localManifest),
		RemoteStats:    manifestStats(remoteData.Manifest),
		DiffFiles:      diffs,
		DiffTotal:      total,
		OnlyLocalTotal: counts["only-local"], OnlyRemoteTotal: counts["only-remote"], ChangedTotal: counts["changed"],
		localHash:  localManifest.ManifestHash(),
		remoteHash: remoteData.Manifest.ManifestHash(),
		fromPeer:   fromPeer,
	}
	e.mu.Unlock()
}

// manifestStats summarises a manifest for the conflict comparison UI.
func manifestStats(m delta.Manifest) SideStats {
	s := SideStats{Files: len(m.Files), LatestMtimeMs: int64(m.LatestMtime)}
	for _, f := range m.Files {
		s.TotalBytes += f.Size
	}
	return s
}

// diffManifests lists every path that differs between the two sides,
// sorted by path.
func diffManifests(local, remote delta.Manifest) []DiffFile {
	var out []DiffFile
	for p, lf := range local.Files {
		if rf, ok := remote.Files[p]; ok {
			if lf.Hash != rf.Hash {
				out = append(out, DiffFile{Path: p, Status: "changed", LocalSize: lf.Size, RemoteSize: rf.Size,
					LocalMtimeMs: int64(lf.MtimeMs), RemoteMtimeMs: int64(rf.MtimeMs)})
			}
		} else {
			out = append(out, DiffFile{Path: p, Status: "only-local", LocalSize: lf.Size, RemoteSize: -1,
				LocalMtimeMs: int64(lf.MtimeMs)})
		}
	}
	for p, rf := range remote.Files {
		if _, ok := local.Files[p]; !ok {
			out = append(out, DiffFile{Path: p, Status: "only-remote", LocalSize: -1, RemoteSize: rf.Size,
				RemoteMtimeMs: int64(rf.MtimeMs)})
		}
	}

	// Directories count towards the manifest hash, so a conflict can involve
	// them; listing only files left the modal unable to account for part of
	// what it was asking about. Sizes stay -1 — a folder has none — which
	// the UI already renders as "—". One with something in it goes unmentioned:
	// it is only there where its files are, and those are listed, so it would
	// count as one more file that differs.
	localDirs := make(map[string]struct{}, len(local.Dirs))
	for _, d := range local.Dirs {
		localDirs[d] = struct{}{}
	}
	remoteDirs := make(map[string]struct{}, len(remote.Dirs))
	for _, d := range remote.Dirs {
		remoteDirs[d] = struct{}{}
	}
	for _, d := range emptyDirs(local) {
		if _, ok := remoteDirs[d]; !ok {
			out = append(out, DiffFile{Path: d + "/", Status: "only-local", LocalSize: -1, RemoteSize: -1})
		}
	}
	for _, d := range emptyDirs(remote) {
		if _, ok := localDirs[d]; !ok {
			out = append(out, DiffFile{Path: d + "/", Status: "only-remote", LocalSize: -1, RemoteSize: -1})
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// emptyDirs is the folders of a manifest with nothing in them.
func emptyDirs(m delta.Manifest) (empty []string) {
	filled := make(map[string]struct{}, len(m.Dirs))
	fill := func(p string) {
		if i := strings.LastIndexByte(p, '/'); i > 0 {
			filled[p[:i]] = struct{}{}
		}
	}
	for p := range m.Files {
		fill(p)
	}
	for _, d := range m.Dirs {
		fill(d)
	}
	for _, d := range m.Dirs {
		if _, ok := filled[d]; !ok {
			empty = append(empty, d)
		}
	}
	return empty
}

// syncRoot is one save location taking part in a sync: the name both devices
// know it by, and where it lives on this device. The two always travel
// together — a name with no local path cannot be written to, and a path with
// no name cannot be matched against what the peer sent.
type syncRoot struct {
	Name string // "" is the primary location, i.e. game.SavePath
	Path string
}

// primaryRootOf is the single-location view every existing game has.
func primaryRootOf(game store.Game) syncRoot {
	return syncRoot{Name: delta.PrimaryRoot, Path: game.SavePath}
}

// applyLocalDeletions deletes here what a peer deleted of a save location.
// was is the location as it was read.
//
// A file that stays all the same is an error. The save is part-way then, and
// those that did go are remembered as deleted for the peer (peerdeleted.go),
// so that the next sync does not take their absence for a change made here.
func (e *Engine) applyLocalDeletions(gameID string, root syncRoot, was delta.Manifest, d Decision) error {
	// Every writer holds the game's write gate, so a caller cannot forget to
	// (settle.go). Taken first so it is let go last, after the invalidation
	// below: a reader let in before it could hash from a stale cache.
	defer e.Writing(gameID)()
	// Defence in depth. A removed file is not walked on the next pass, so no
	// cached entry for it can be served; this keeps the rule "every writer
	// invalidates" true without exception, which is cheaper to maintain than
	// a list of which writers are exempt and why.
	defer delta.InvalidateRoot(root.Path)

	var gone []string
	var stays error
	for _, relPath := range d.FilesToDeleteLocally {
		if !delta.IsSafePath(root.Path, relPath) {
			e.Log("warn", "path traversal deletion denied: "+relPath)
			continue
		}
		// Same resolution as the pull path: the file to delete is whichever
		// spelling this disk actually holds.
		full := delta.LocalNameFor(root.Path, relPath)
		_ = os.Chmod(full, 0o666)
		owntouch.MarkRemoved(full)
		if err := os.Remove(full); err == nil {
			e.Log("info", "deleted locally (peer deleted): "+relPath)
			e.noteTaking(gameID)
			gone = append(gone, relPath)
		} else if !os.IsNotExist(err) {
			stays = fmt.Errorf("%s could not be deleted: %w", relPath, err)
		}
	}
	if stays != nil {
		for _, relPath := range gone {
			e.NotePeerDeletion(gameID, root.Name, relPath, was.Files[relPath], false)
		}
		return stays
	}

	// Deepest first so children go before parents.
	dirs := append([]string{}, d.DirsToDeleteLocally...)
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, relDir := range dirs {
		if !delta.IsSafePath(root.Path, relDir) {
			continue
		}
		full := delta.LocalNameFor(root.Path, relDir)
		if info, err := os.Stat(full); err == nil && info.IsDir() {
			delta.ClearLeft(full)
			owntouch.MarkRemoved(full)
			if err := os.Remove(full); err == nil { // only removes empty dirs, matching rmdirSync
				e.Log("info", "deleted directory locally (peer deleted): "+relDir)
			}
		}
	}
	return nil
}

// propagateDeletions asks the peer to delete what was deleted here of a save
// location, and returns what it holds of it then: remote, without the files it
// has been seen to have deleted. That it answered is not enough — a file open
// in a game stays, and it says nothing of it. Until it is seen, the deletion
// stays owed, and the next sync asks again.
//
// after is the location as the peer held it once it had been asked, less what
// is excluded here; nil when it was asked for nothing or did not answer.
func (e *Engine) propagateDeletions(ctx context.Context, peer Peer, gameID string, root syncRoot, d Decision, q ManifestQuery, remote delta.Manifest) (left delta.Manifest, after *delta.Manifest) {
	var asked []string
	for _, relPath := range d.FilesToDeleteOnPeer {
		if !delta.IsSafePath(root.Path, relPath) {
			continue
		}
		ref := FileRef{GameID: gameID, Root: root.Name, RelPath: relPath}
		if err := e.Transport.DeleteRemote(ctx, peer, ref); err != nil {
			e.Log("warn", fmt.Sprintf("could not propagate deletion of %s: %v", relPath, err))
			continue
		}
		asked = append(asked, relPath)
	}
	dirs := append([]string{}, d.DirsToDeleteOnPeer...)
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, relDir := range dirs {
		if !delta.IsSafePath(root.Path, relDir) {
			continue
		}
		ref := FileRef{GameID: gameID, Root: root.Name, RelPath: relDir}
		if err := e.Transport.DeleteRemote(ctx, peer, ref); err != nil {
			e.Log("warn", fmt.Sprintf("could not propagate dir deletion of %s: %v", relDir, err))
		}
	}
	if len(asked) == 0 && len(dirs) == 0 {
		return remote, nil
	}
	now, err := e.fetchManifest(ctx, peer, gameID, q)
	if err != nil {
		return remote, nil
	}
	there := now.Manifest
	if root.Name != delta.PrimaryRoot {
		r, still := now.Manifest.Extra[root.Name]
		if !still {
			return remote, nil
		}
		there = manifestOfRoot(r)
	}
	held := there.Files
	there = filterManifest(there, e.rulesFor(gameID))
	gone := map[string]string{}
	left = remote
	left.Files = maps.Clone(remote.Files)
	for _, p := range asked {
		if _, still := held[p]; !still {
			gone[p] = remote.Files[p].Hash
			delete(left.Files, p)
		}
	}
	e.DeletionsShared(gameID, root.Name, peer, gone)
	return left, &there
}

func (e *Engine) createPulledDirs(gameID string, game store.Game, dirsToPull []string) {
	e.createPulledDirsIn(gameID, primaryRootOf(game), dirsToPull)
}

func (e *Engine) createPulledDirsIn(gameID string, root syncRoot, dirsToPull []string, intent ...pullIntent) {
	defer e.Writing(gameID)() // settle.go
	dirs := append([]string{}, dirsToPull...)
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) < len(dirs[j]) }) // parents first
	for _, relDir := range dirs {
		if !delta.IsSafePath(root.Path, relDir) {
			continue
		}
		full := filepath.Join(root.Path, filepath.FromSlash(relDir))
		if adoptingRemote(intent) {
			full = delta.LocalNameFor(root.Path, relDir)
		}
		owntouch.Mark(full)
		_ = os.MkdirAll(full, 0o777)
	}
}

// pullIntent selects how one pull treats recorded deletions and success
// reporting. The zero value is ordinary bidirectional sync.
type pullIntent int

const (
	// pullOrdinary is every sync except an explicit keep-remote adoption.
	pullOrdinary pullIntent = iota
	// pullAdoptRemote restores the selected peer's bytes even when this
	// device recorded those bytes as deleted, and does not tell the peer the
	// pull succeeded. The caller reports success only after the location
	// matches that peer version. One intent, not a general success-event flag:
	// the deletion override is part of adoption and must not be reusable as
	// "just delay the event".
	pullAdoptRemote
	// pullOnlyPeerMoved is a sync of a save here that is what both devices
	// last agreed on (Decision.OnlyPeerMoved).
	pullOnlyPeerMoved
)

func adoptingRemote(intent []pullIntent) bool {
	return len(intent) > 0 && intent[0] == pullAdoptRemote
}

// pullFiles downloads and patches every file in filesToPull with bounded
// concurrency, progress reporting, throttling, and a mirror snapshot at
// the end.
// pullFiles patches one save location. game is carried alongside root
// because snapshot mirroring is a game-level concern while every path
// decision belongs to the location — keeping them separate is what stops a
// second location's files being written relative to the primary save path.
func (e *Engine) pullFiles(ctx context.Context, peer Peer, gameID string, game store.Game, root syncRoot,
	localManifest delta.Manifest, remoteData ManifestResponse, filesToPull []string, before func() error, intent ...pullIntent) (retErr error) {

	// A folder that refused the last pull is left alone for a while
	// (unwritable.go).
	if until, waiting := e.unwritableUntil(gameID); waiting {
		return fmt.Errorf("%w (trying again at %s)", errSaveUnwritable, until.Format("15:04"))
	}

	// This one is load-bearing, unlike the invalidations on the snapshot
	// paths. Every pulled file is written and then stamped with the PEER'S
	// modification time (see the Chtimes below), which can be OLDER than what
	// this device had — so a size-and-mtime check can genuinely fail to
	// notice that the bytes changed. Dropping the folder is what makes the
	// cache safe here.
	//
	// Nothing reads this save for a sync until the pull is done (settle.go).
	// Taken before the invalidation is deferred, so it is let go after it.
	defer e.Writing(gameID)()
	// Deferred, so a partial pull — which has still written files —
	// invalidates too.
	defer delta.InvalidateRoot(root.Path)

	deviceName := e.deviceName()
	if e.Progress.OnSyncStart != nil {
		e.Progress.OnSyncStart(gameID, ProgressEvent{PeerName: peer.Name, Direction: "download"})
	}
	e.Transport.ReportSyncEvent(peer, gameID, "sync-start", map[string]any{"peerName": deviceName, "direction": "upload"})

	defer func() {
		if retErr != nil {
			e.Transport.ReportSyncEvent(peer, gameID, "sync-error", map[string]any{
				"peerName": deviceName, "error": retErr.Error(), "direction": "upload",
			})
			if e.Progress.OnSyncError != nil {
				e.Progress.OnSyncError(gameID, ProgressEvent{PeerName: peer.Name, Error: retErr.Error()})
			}
		}
	}()

	singleFile, _ := delta.ResolveLocalSaveFilePath(root.Path)
	if !singleFile {
		if _, err := os.Stat(root.Path); err != nil {
			owntouch.Mark(root.Path)
			_ = os.MkdirAll(root.Path, 0o777)
		}
	}

	// Resolved rather than joined: if this save already exists here under a
	// different Unicode normalisation — a decomposed name from a macOS peer
	// against a composed one here — the existing file is what must be
	// updated. Joining the agreed key blindly would create a second file
	// with a name that looks identical in the folder.
	placeOf := func(relPath string) string {
		if singleFile {
			return root.Path // single-file save mode
		}
		return delta.LocalNameFor(root.Path, relPath)
	}

	// Pre-compute per-file changed blocks, the total transfer byte count,
	// and the disk footprint: every new file whole, beside the old ones. Not
	// of those an earlier attempt has left here.
	changedBlocks := map[string][]int{}
	rebuilt := map[string]*delta.PatchWriter{}
	var totalBytes, netGrowth, maxNewSize, allNewSizes int64
	for _, relPath := range filesToPull {
		remoteFile := remoteData.Manifest.Files[relPath]
		if delta.IsSafePath(root.Path, relPath) && delta.UnrepresentableName(relPath) == "" {
			if writer := delta.Rebuilt(placeOf(relPath), remoteFile); writer != nil {
				rebuilt[relPath] = writer
				defer func() { e.noteLeft(gameID, root.Name, peer.ID, writer.Leave()) }()
				continue
			}
		}
		var localFile *delta.FileEntry
		var localSize int64
		if lf, ok := localManifest.Files[relPath]; ok {
			localFile = &lf
			localSize = lf.Size
		}
		netGrowth += remoteFile.Size - localSize
		allNewSizes += remoteFile.Size
		if remoteFile.Size > maxNewSize {
			maxNewSize = remoteFile.Size
		}
		indices := DifferentBlockIndices(localFile, remoteFile)
		changedBlocks[relPath] = indices
		for _, idx := range indices {
			if idx < len(remoteFile.Blocks) {
				totalBytes += int64(remoteFile.Blocks[idx].Length)
			}
		}
	}

	// Fail early with a clear message if the drive can't hold the incoming
	// files, instead of crashing mid-write with a raw OS "disk full" error.
	if netGrowth < 0 {
		netGrowth = 0
	}
	const diskMargin = 16 << 20 // 16 MiB headroom
	needed := netGrowth + maxNewSize + diskMargin
	spaceDir := root.Path
	if fi, err := os.Stat(spaceDir); err != nil || !fi.IsDir() {
		spaceDir = filepath.Dir(root.Path)
	}
	// Without the room for all of it at once, one file after the other, as it
	// always was: better than no sync.
	oneByOne := false
	if avail, ok := availableDiskBytes(spaceDir); ok {
		if uint64(needed) > avail {
			return fmt.Errorf("not enough free storage: this sync needs about %s but only %s is free on the drive holding your save",
				humanBytes(needed), humanBytes(int64(avail)))
		}
		oneByOne = uint64(allNewSizes+diskMargin) > avail
	}

	tracker := newProgressTracker(totalBytes)
	throttle := e.throttleFor(peer.Wan())

	// Progress reporter shared by the per-file loop and the block-group
	// loop inside each file. Without in-file reporting, a single large
	// file (e.g. an 18MB save pulled over the relay) sat at 0% for its
	// whole transfer. Throttled so relay round-trips don't spam the UI.
	// Guarded because block workers report progress concurrently.
	var reportMu sync.Mutex
	var lastReport time.Time
	reportProgress := func(force bool) {
		reportMu.Lock()
		if !force && time.Since(lastReport) < 500*time.Millisecond {
			reportMu.Unlock()
			return
		}
		lastReport = time.Now()
		reportMu.Unlock()

		bytesPulled, speed, pct := tracker.stats()
		ev := ProgressEvent{PeerName: peer.Name, BytesTransferred: bytesPulled, TotalBytes: totalBytes, SpeedBytesPerSec: speed, Percentage: pct}
		if e.Progress.OnSyncProgress != nil {
			e.Progress.OnSyncProgress(gameID, ev)
		}
		e.Transport.ReportSyncEvent(peer, gameID, "sync-progress", map[string]any{
			"peerName": deviceName, "bytesTransferred": bytesPulled, "totalBytes": totalBytes,
			"speedBytesPerSec": speed, "percentage": pct, "direction": "upload",
		})
	}

	var deletedNow map[string]DeletedRecord
	placed := func() {}
	defer func() { placed() }()
	start := func() error {
		placed = e.Placing(gameID)
		if e.switchedSince(game) {
			return errSaveMoved
		}
		if before != nil {
			if err := before(); err != nil {
				return err
			}
		}
		// Re-read at apply time, deliberately. The copy taken when the plan was
		// made is already stale by the time the files are written, and a
		// deletion made during the transfer is precisely the case this guards.
		if !slices.Contains(intent, pullOnlyPeerMoved) {
			deletedNow = e.deletionsOwed(gameID, root.Name, peer)
		}
		// Every remote directory there before a file goes in it.
		for _, dir := range remoteData.Manifest.Dirs {
			if delta.IsSafePath(root.Path, dir) {
				full := filepath.Join(root.Path, filepath.FromSlash(dir))
				if adoptingRemote(intent) {
					full = delta.LocalNameFor(root.Path, dir)
				}
				if _, err := os.Stat(full); err != nil {
					owntouch.Mark(full)
					_ = os.MkdirAll(full, 0o777)
				}
			}
		}
		return nil
	}

	var unrepresentable []string
	// The paths this device actually wrote. Reported back to the pusher so it
	// can record the lineage from confirmed fact rather than rediscovering it
	// with a manifest round trip. See the sync-complete event below.
	var pulled []string
	defer func() {
		if len(pulled) > 0 {
			e.noteTaking(gameID)
		}
	}()
	place := func(relPath, localFilePath string, writer *delta.PatchWriter) error {
		// A file this device recorded deleting must not be written back, even
		// though the plan says to pull it.
		//
		// A sync decides what to do, then does it, and a deletion can land in
		// between: the plan was made when the file still existed here, so it
		// says "pull", and applying it restores a save the user has just
		// deleted. Observed as exactly that — the file reappearing on the
		// machine it was deleted from, while a sync was still running.
		//
		// Checked against content for the same reason the decision is: if the
		// peer's copy differs from what was deleted they have edited it since,
		// and that is a genuine new version to take rather than an echo of the
		// deletion.
		//
		// Not when only the peer has moved since the two last agreed: that the
		// file is not here was agreed on, and the peer has put it back. The
		// snapshot this very sync takes before it writes notes the file as
		// deleted, if it was in the one before.
		// Explicit keep-remote restores the selected peer copy, including a file
		// this device recorded deleting. Ordinary sync must still refuse that.
		if rec, recorded := deletedNow[relPath]; !adoptingRemote(intent) &&
			recorded && rec.Hash == remoteData.Manifest.Files[relPath].Hash {
			e.Log("info", fmt.Sprintf(
				"not restoring %q: it was deleted here while this sync was running", relPath))
			writer.Abort()
			return nil
		}
		if err := writer.Place(); err != nil {
			return e.noteUnwritable(gameID, game.Name, root.Path, filepath.Dir(localFilePath), fmt.Errorf("patch %s: %w", relPath, err))
		}
		if remoteFile := remoteData.Manifest.Files[relPath]; remoteFile.MtimeMs > 0 {
			mtime := time.UnixMilli(int64(remoteFile.MtimeMs))
			// Marked again first: until Settled below, the time the rename left
			// is not the one to compare (owntouch).
			owntouch.Mark(localFilePath)
			_ = os.Chtimes(localFilePath, mtime, mtime)
			owntouch.Settled(localFilePath)
		}
		pulled = append(pulled, relPath)
		e.Log("info", "file updated: "+relPath)
		return nil
	}

	// All of it is fetched before anything here changes, and then put in place
	// at once. Each file used to replace the one here as it came, after the
	// deletions: a pull broken off half-way — the connection lost, the peer's
	// save changed under it — left a folder that was part one save and part the
	// other. No game wrote that, and to a third device it was a change of this
	// one's own.
	type fetched struct {
		relPath, localFilePath string
		writer                 *delta.PatchWriter
	}
	var ready []fetched
	defer func() {
		// Kept for the next attempt, unless the disk is full of them.
		avail, known := availableDiskBytes(spaceDir)
		// And not in the folder of another branch.
		drop := known && avail < diskMargin || e.switchedSince(game)
		for _, f := range ready {
			if drop {
				f.writer.Abort()
			}
			e.noteLeft(gameID, root.Name, peer.ID, f.writer.Leave())
		}
	}()
	if oneByOne {
		if err := start(); err != nil {
			return err
		}
	}
	for _, relPath := range filesToPull {
		if !delta.IsSafePath(root.Path, relPath) {
			return fmt.Errorf("path traversal attempt on pulled file %s", relPath)
		}
		// A name the peer's filesystem allows and this one does not. Skipped
		// rather than returned, because returning aborts the whole sync: one
		// Linux save called "what?.sav" used to stop every other file in the
		// game from transferring, on this sync and every retry after it.
		//
		// Not renamed to something writable either — a game opens its save by
		// an exact name, so a renamed save is not a save, and inventing one
		// would hide the problem behind a file that never loads.
		if reason := delta.UnrepresentableName(relPath); reason != "" {
			unrepresentable = append(unrepresentable, relPath)
			e.Log("warn", fmt.Sprintf("skipped %q: %s", relPath, reason))
			continue
		}

		localFilePath, writer := placeOf(relPath), rebuilt[relPath]
		var err error
		if writer == nil {
			writer, err = e.fetchFile(ctx, peer, FileRef{GameID: gameID, Root: root.Name, RelPath: relPath}, localFilePath,
				remoteData.Manifest.Files[relPath], changedBlocks[relPath], throttle, tracker, reportProgress)
		}
		if err != nil {
			if e.peerMoved(ctx, peer, gameID, game, root.Name, remoteData.Manifest, filesToPull) {
				return fmt.Errorf("%w: %v", errSaveMoved, err)
			}
			return e.noteUnwritable(gameID, game.Name, root.Path, filepath.Dir(localFilePath), err)
		}
		// File-boundary progress reporting (always fires).
		reportProgress(true)
		ready = append(ready, fetched{relPath, localFilePath, writer})
		if oneByOne {
			if err := place(relPath, localFilePath, writer); err != nil {
				return err
			}
		}
	}
	if !oneByOne {
		if err := start(); err != nil {
			return err
		}
		for _, f := range ready {
			if err := place(f.relPath, f.localFilePath, f.writer); err != nil {
				return err
			}
		}
	}

	e.clearLeft(gameID, root.Name, "")

	// What was deleted here once and has come back is not deleted.
	e.forgetDeletionsOf(gameID, root.Name, pulled)

	// Said once, plainly, at the end. A sync that quietly leaves files behind
	// is worse than one that fails: the save looks synced and is not, and the
	// per-file warnings above are buried in a log nobody reads during a
	// working sync.
	if len(unrepresentable) > 0 {
		e.Log("warn", fmt.Sprintf(
			"%d file(s) from %s could not be created on this system and were skipped: %s — "+
				"their names use characters this filesystem does not allow, so this save is "+
				"not fully in sync",
			len(unrepresentable), peer.Name, strings.Join(unrepresentable, ", ")))
		e.Transport.ReportSyncEvent(peer, gameID, "files-skipped", map[string]any{
			"peerName": deviceName,
			"reason":   "unrepresentable-names",
			"files":    unrepresentable,
		})
	}

	// Mirror the peer's latest snapshot locally so both sides share history.
	e.mirrorSnapshot(gameID, game, peer, remoteData)

	// pulledFiles closes the same window on the pusher's side: until it
	// records these paths, a local deletion of one of them is read as "new on
	// the peer" and pulls the file back instead of propagating the delete.
	// It used to learn them by re-fetching our whole manifest and re-walking
	// its own disk, which under load is exactly when the window is widest.
	// We already know what we wrote, so we say so.
	if !adoptingRemote(intent) {
		report := map[string]any{
			"peerName": deviceName, "direction": "upload", "pulledFiles": pulled,
			// Which save location they were written into. The paths are relative
			// to it, and recorded against the main save folder they name files
			// that are not there. Empty for the main folder; older versions leave
			// it out, which reads the same.
			"root": root.Name,
			// And which branch was on. Reported after the other device had been
			// switched, they counted as shared on a branch that never held them.
			"branch": game.ActiveBranch,
		}
		if root.Name != delta.PrimaryRoot {
			if generation := remoteData.RootMappedMs[root.Name]; generation != 0 {
				report["mappedMs"] = generation
			}
		}
		e.Transport.ReportSyncEvent(peer, gameID, "sync-complete", report)
	}
	if len(pulled) > 0 {
		e.RecordActivity(store.ActivityEvent{GameID: gameID, Kind: store.ActivityReceived, Device: peer.Name,
			Files: len(pulled), Bytes: totalBytes, Detail: locationDetail(root.Name)})
	}
	if !adoptingRemote(intent) && e.Progress.OnSyncComplete != nil {
		e.Progress.OnSyncComplete(gameID, ProgressEvent{PeerName: peer.Name, Direction: "download"})
	}
	return nil
}

// pullFile reconstructs one file, writing each batch of blocks to disk as it
// arrives rather than collecting them all first. Memory stays proportional to
// the blocks in flight instead of to the file — a 1 GB save used to need 1 GB
// of RAM before a single byte was written.
func (e *Engine) pullFile(ctx context.Context, peer Peer, ref FileRef, localFilePath string,
	remoteFile delta.FileEntry, indices []int, throttle *throttler, tracker *progressTracker,
	onProgress func(force bool)) error {
	writer, err := e.fetchFile(ctx, peer, ref, localFilePath, remoteFile, indices, throttle, tracker, onProgress)
	if err != nil {
		return err
	}
	if err := writer.Place(); err != nil {
		return fmt.Errorf("patch %s: %w", ref.RelPath, err)
	}
	return nil
}

// fetchFile is pullFile up to the file being whole and checked, but not in
// place yet.
func (e *Engine) fetchFile(ctx context.Context, peer Peer, ref FileRef, localFilePath string,
	remoteFile delta.FileEntry, indices []int, throttle *throttler, tracker *progressTracker,
	onProgress func(force bool)) (_ *delta.PatchWriter, err error) {

	relPath := ref.RelPath

	writer, err := delta.NewPatchWriter(localFilePath, remoteFile)
	if err != nil {
		return nil, fmt.Errorf("patch %s: %w", relPath, err)
	}
	defer func() {
		if err != nil {
			writer.Abort()
		}
	}()

	incoming := make(map[int]bool, len(indices))
	for _, idx := range indices {
		incoming[idx] = true
	}
	// Blocks that didn't change come straight from the copy already on disk.
	if err := writer.SeedUnchanged(localFilePath, incoming); err != nil {
		return nil, fmt.Errorf("patch %s: %w", relPath, err)
	}

	if err := e.fetchFileBlocks(ctx, peer, ref, remoteFile, indices,
		throttle, tracker, onProgress, writer); err != nil {
		return nil, err
	}

	if err := writer.Finish(); err != nil {
		return nil, fmt.Errorf("patch %s: %w", relPath, err)
	}
	return writer, nil
}

// fetchFileBlocks pulls one file's changed blocks into writer using a pool of
// workers. The previous version processed batches in fixed groups and waited
// at every group boundary, so the slowest request in each group stalled the
// rest — costly over a relay, where one slow round trip is common. A pool
// keeps every slot busy until the work runs out.
func (e *Engine) fetchFileBlocks(ctx context.Context, peer Peer, ref FileRef,
	remoteFile delta.FileEntry, indices []int, throttle *throttler, tracker *progressTracker,
	onProgress func(force bool), writer *delta.PatchWriter) error {

	relPath := ref.RelPath

	batches := BatchIndices(indices, remoteFile.BlockSize, peer.Wan())
	if len(batches) == 0 {
		return nil
	}
	concurrency := ConcurrencyFor(peer.Wan())
	if concurrency > len(batches) {
		concurrency = len(batches)
	}

	// Cancelled as soon as any worker fails, so the rest stop instead of
	// finishing transfers whose result is going to be thrown away.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		mu       sync.Mutex
		firstErr error
	)
	fail := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
			cancel()
		}
		mu.Unlock()
	}

	work := make(chan []int)
	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for batch := range work {
				blocks, err := fetchWithRetry(ctx, e.Transport, peer, ref, batch, remoteFile.BlockSize, e.Log)
				if err != nil {
					fail(fmt.Errorf("fetch blocks for %s: %w", relPath, err))
					return
				}
				var batchBytes int64
				for _, b := range blocks {
					if err := writer.WriteBlock(b.Index, b.Data); err != nil {
						fail(fmt.Errorf("patch %s: %w", relPath, err))
						return
					}
					batchBytes += int64(b.Length)
				}
				tracker.add(batchBytes)
				if onProgress != nil {
					onProgress(false) // in-file progress so big files don't sit at 0%
				}
				throttle.wait(ctx, batchBytes)
			}
		}()
	}

	for _, batch := range batches {
		select {
		case work <- batch:
		case <-ctx.Done():
			// A worker failed (or the sync was cancelled); stop feeding it.
		}
	}
	close(work)
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if firstErr != nil {
		return firstErr
	}
	// A cancelled parent context with no worker error still means the pull
	// didn't finish; Commit would otherwise fail with a confusing hash error.
	return ctx.Err()
}

func fetchWithRetry(ctx context.Context, t Transport, peer Peer, ref FileRef,
	indices []int, blockSize int, logf func(string, string)) ([]BlockData, error) {

	const maxAttempts = 3
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		blocks, err := t.FetchBlocks(ctx, peer, ref, indices, blockSize)
		if err == nil {
			return blocks, nil
		}
		if strings.Contains(err.Error(), FileGoneMessage) {
			return nil, err // however often it is asked
		}
		lastErr = err
		logf("warn", fmt.Sprintf("block fetch attempt %d/%d failed for %s: %v", attempt, maxAttempts, ref.RelPath, err))
		if attempt < maxAttempts {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second): // linear backoff
			}
		}
	}
	return nil, lastErr
}

// mirrorSnapshot keeps a copy of a save that has arrived from a peer, under
// the snapshot it is of there, if the peer said which.
func (e *Engine) mirrorSnapshot(gameID string, game store.Game, peer Peer, remoteData ManifestResponse) {
	remoteSnap, ok := mirrorOf(remoteData)
	if !ok {
		return
	}
	e.recordMirrorSnapshot(gameID, game, peer, remoteSnap, e.mirrorComment(peer, remoteSnap), remoteData, true)
}

// mirrorComment says where the save a copy is kept of came from. A copy the
// peer kept itself names the device the save was made on, and that stays, not
// the device that happened to pass it on; unless it was made here.
func (e *Engine) mirrorComment(peer Peer, remoteSnap SnapshotInfo) string {
	if strings.HasPrefix(remoteSnap.Comment, MirrorCommentPrefix) &&
		!strings.HasPrefix(remoteSnap.Comment, MirrorCommentPrefix+e.deviceName()) {
		return remoteSnap.Comment
	}
	comment := MirrorCommentPrefix + peer.Name
	if remoteSnap.Comment != "" {
		comment += " (" + remoteSnap.Comment + ")"
	}
	return comment
}

// MirrorCommentPrefix starts the comment of the snapshot a sync keeps of the
// other device's (recordMirrorSnapshot): the save as it stands after the
// sync. Read elsewhere to tell that snapshot from the rest.
const MirrorCommentPrefix = "Synced from peer: "

// recordMirrorSnapshot zips the (just-updated) local save under the peer's
// snapshot id so both devices show the same history entry.
//
// What a sync made of two saves, or could not write whole, is not that
// snapshot, and is kept under an id of its own: kept under the peer's, one
// entry stood for two saves, and the real one could not be kept here any more.
// Without orOwn it is not kept at all.
func (e *Engine) recordMirrorSnapshot(gameID string, game store.Game, peer Peer, remoteSnap SnapshotInfo, comment string, remoteData ManifestResponse, orOwn bool) {
	if _, err := e.Store.GetSnapshot(remoteSnap.ID); err == nil {
		return // already mirrored
	}

	settings, err := e.Store.GetSettings()
	if err != nil {
		return
	}
	backupsDir := settings.SyncBackupsDir
	if backupsDir == "" {
		backupsDir = settings.BackupsDir
	}
	destDir := filepath.Join(backupsDir, gameID, game.ActiveBranch)
	if err := os.MkdirAll(destDir, 0o777); err != nil {
		return
	}
	zipPath := filepath.Join(destDir, remoteSnap.ID+".zip")
	// Every save location, like any other snapshot. Archiving only the main
	// folder here would quietly put entries in the history that hold half the
	// game — and nothing about them would look different, so someone rolling
	// back to one would find their settings folder untouched and no
	// explanation for it.
	mirrorRoots, rootsErr := e.Store.GameRootPaths(gameID)
	if rootsErr != nil {
		mirrorRoots = nil
	}
	var captured []store.CapturedFile
	if e.Snapshots != nil {
		// Unchanged files copied from the newest snapshot, not compressed
		// again: seconds rather than minutes for a large save (reuse.go).
		_, captured, err = e.Snapshots.ArchiveSaveTo(gameID, game.ActiveBranch, zipPath)
	} else {
		_, captured, err = snapshot.ZipRootsCapturing(game.SavePath, mirrorRoots, zipPath)
	}
	if err != nil {
		e.Log("warn", fmt.Sprintf("mirror snapshot zip failed: %v", err))
		return
	}
	exact := e.isMirror(gameID, remoteSnap.ID, captured, remoteData)
	if !exact && !orOwn {
		os.Remove(zipPath)
		return
	}
	if !exact && e.Snapshots != nil {
		snap, err := e.Snapshots.AdoptArchive(gameID, game.ActiveBranch, destDir, zipPath, comment)
		if err != nil {
			os.Remove(zipPath)
			e.Log("warn", fmt.Sprintf("could not keep a copy of the save from %s: %v", peer.Name, err))
			return
		}
		_ = e.Store.RecordSnapshotFiles(snap.ID, captured)
		return
	}
	info, err := os.Stat(zipPath)
	if err != nil {
		return
	}

	if err := e.Store.CreateSnapshot(store.Snapshot{
		ID:           remoteSnap.ID,
		GameID:       gameID,
		BranchName:   game.ActiveBranch,
		Timestamp:    remoteSnap.Timestamp,
		Comment:      comment,
		IsSystemAuto: true,
		ZipPath:      zipPath,
		SizeBytes:    info.Size(),
		MadeBy:       peer.ID,
	}); err == nil {
		// What it holds, as for any snapshot: without it the next snapshot
		// here could not reuse this one either.
		_ = e.Store.RecordSnapshotFiles(remoteSnap.ID, captured)
		// And up to the cloud, as any new snapshot here goes — if it is that
		// snapshot. Both devices can keep their backups in the same place, and
		// what goes up under a name replaces what is there under it.
		if e.Snapshots != nil && exact {
			e.Snapshots.Mirrored(gameID, game.ActiveBranch, remoteSnap.ID, zipPath)
		}
	}
}

// humanBytes formats a byte count as a short human-readable string.
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func (e *Engine) deviceName() string {
	settings, err := e.Store.GetSettings()
	if err != nil {
		return "OpenSave"
	}
	return settings.DeviceName
}

// throttler enforces the WAN speed limit by pausing after each batch
// proportionally to the bytes just transferred (delay = bytes / limit).
//
// Blocks are fetched by several workers at once, so the pacing has to be
// shared: if each worker just slept for its own batch they would sleep in
// parallel and the link would run at concurrency x the configured limit.
// Reserving slots on a single timeline keeps the aggregate rate honest.
type throttler struct {
	limitBytesPerSec int64

	mu       sync.Mutex
	nextFree time.Time
}

func (e *Engine) throttleFor(isWan bool) *throttler {
	if !isWan {
		return &throttler{}
	}
	settings, err := e.Store.GetSettings()
	if err != nil || settings.SpeedLimitKbps <= 0 {
		return &throttler{}
	}
	return &throttler{limitBytesPerSec: int64(settings.SpeedLimitKbps) * 1024}
}

func (t *throttler) wait(ctx context.Context, bytes int64) {
	if t.limitBytesPerSec <= 0 || bytes <= 0 {
		return
	}
	delay := time.Duration(bytes * int64(time.Second) / t.limitBytesPerSec)

	// Claim this batch's slice of the timeline, then sleep until it starts.
	// Sub-50ms debts aren't slept off individually but still accumulate here,
	// so many small batches are paced as accurately as a few large ones.
	t.mu.Lock()
	now := time.Now()
	if t.nextFree.Before(now) {
		t.nextFree = now
	}
	t.nextFree = t.nextFree.Add(delay)
	until := t.nextFree
	t.mu.Unlock()

	remaining := time.Until(until)
	if remaining < 50*time.Millisecond {
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(remaining):
	}
}

// progressTracker accumulates transferred bytes and derives speed/percent.
type progressTracker struct {
	mu          sync.Mutex
	start       time.Time
	total       int64
	transferred int64
}

func newProgressTracker(total int64) *progressTracker {
	return &progressTracker{start: time.Now(), total: total}
}

func (p *progressTracker) add(bytes int64) {
	p.mu.Lock()
	p.transferred += bytes
	p.mu.Unlock()
}

func (p *progressTracker) stats() (transferred int64, speedBytesPerSec float64, percentage int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	elapsed := time.Since(p.start).Seconds()
	speed := 0.0
	if elapsed > 0 {
		speed = float64(p.transferred) / elapsed
	}
	pct := 100
	if p.total > 0 {
		pct = int(p.transferred * 100 / p.total)
		if pct > 100 {
			pct = 100
		}
	}
	return p.transferred, speed, pct
}

// deletionsOwed is recordedDeletions without those the peer already knows of:
// what it holds of those it has got again since (store.DeletionsOwed).
func (e *Engine) deletionsOwed(gameID, root string, peer Peer) map[string]DeletedRecord {
	records, err := e.Store.DeletionsOwed(gameID, root, peer.ID)
	if err != nil {
		return nil
	}
	return deletionRecords(records)
}

// deletionsToPassOn is deletionsOwed for a sync with the peer, which held
// remote after asked. The peer knows of them all if that is none of the files,
// or if what is here, without them, is what the two last agreed on: then it
// had none of them either. That holds for deletions recorded before 2.5.1,
// which kept no note of who knows. But not of a save declined here, whose
// device agreed to nothing (markResolvedLocal).
func (e *Engine) deletionsToPassOn(gameID, root string, peer Peer, local, remote delta.Manifest, agreed string, asked int64) map[string]DeletedRecord {
	owed := e.deletionsOwed(gameID, root, peer)
	if len(owed) == 0 {
		return nil
	}
	if agreed != "" && agreed == local.RootHash(delta.PrimaryRoot) && e.Store.PeerNote(gameID, peer.ID, store.DeclinedNote(root)) == "" {
		_ = e.Store.SetDeletionsKnown(gameID, root, peer.ID, asked)
		return e.deletionsOwed(gameID, root, peer)
	}
	for p := range owed {
		if _, still := remote.Files[p]; still {
			return owed
		}
	}
	_ = e.Store.SetDeletionsKnown(gameID, root, peer.ID, asked)
	return owed
}

// DeletionsShared records files, by path and hash, deleted both here and on
// the peer because one of the two asked the other to.
func (e *Engine) DeletionsShared(gameID, root string, peer Peer, files map[string]string) {
	if err := e.Store.ShareDeletions(gameID, root, peer.ID, files); err != nil {
		e.Log("warn", fmt.Sprintf("could not record %d deletion(s) shared with %s: %v", len(files), peer.Name, err))
	}
}

func pathsOf(m delta.Manifest) []string {
	out := make([]string, 0, len(m.Files))
	for p := range m.Files {
		out = append(out, p)
	}
	return out
}

func hashesOf(m delta.Manifest, paths []string) map[string]string {
	out := make(map[string]string, len(paths))
	for _, p := range paths {
		out[p] = m.Files[p].Hash
	}
	return out
}

// recordedDeletions loads the deletions this device wrote down for one save
// root, in the shape the decision needs.
//
// A read failure yields nil, which is the previous behaviour exactly: the
// decision falls back to inferring deletions from the lineage. Losing the
// records makes a deletion less likely to propagate, never more likely to
// remove something.
func (e *Engine) recordedDeletions(gameID, root string) map[string]DeletedRecord {
	records, err := e.Store.DeletedFiles(gameID, root)
	if err != nil {
		return nil
	}
	return deletionRecords(records)
}

func deletionRecords(records map[string]store.DeletedFile) map[string]DeletedRecord {
	if len(records) == 0 {
		return nil
	}
	out := make(map[string]DeletedRecord, len(records))
	for path, r := range records {
		out[path] = DeletedRecord{Hash: r.Hash, DeletedAtMs: r.DeletedAtMs}
	}
	return out
}
