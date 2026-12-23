// Package watcher monitors tracked games' save locations and triggers
// auto-snapshots (and then sync) when they change, porting
// src/daemon/watcher.js with the resilience fixes from its author's
// walkthrough notes:
//
//   - Single-file saves are watched via their PARENT directory with events
//     filtered to the target file, so safe-write games (write temp file,
//     delete original, rename temp over it) don't break the watch.
//   - A changed save is only snapshotted once its files stop being locked
//     ("gameplay guard": poll every 5s while the game is still writing).
//   - Locked means an OS sharing violation only — read-only/permission
//     errors do not hang the guard loop.
//   - Before snapshotting, the current manifest hash is compared against
//     the hash recorded at the previous auto-snapshot, so restoring a
//     snapshot or receiving a sync doesn't feed back into another
//     snapshot of identical content.
package watcher

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/fsx"
	"github.com/opensave/opensave/internal/ignore"
	"github.com/opensave/opensave/internal/logging"
	"github.com/opensave/opensave/internal/owntouch"
)

const (
	// watchBufferBytes is the per-directory event buffer fsnotify allocates.
	//
	// Its default is 64 KB, and the allocation is per WATCHED DIRECTORY, not
	// per game — addRecursive registers every subfolder of every save
	// location. Someone tracking 350 games across a few folders each was
	// therefore holding hundreds of megabytes in buffers alone before a
	// single save was read, which is most of what "OpenSave is using 760 MB
	// while idle" turned out to be.
	//
	// 8 KB is still around a hundred events in flight for one folder. Save
	// folders are not high-event places: a game writes a handful of files
	// when it saves, not thousands per second. The cost of getting this wrong
	// is a dropped-event overflow, which is now noticed and recovered from
	// rather than ignored — see ErrEventOverflow below.
	watchBufferBytes = 8 * 1024

	debounceDelay = 2 * time.Second
	// ownSettle is how long nothing else may come in after a burst of
	// OpenSave's own changes was read, before what was read is recorded as
	// seen. What a game wrote just before the reading ended is in there as
	// well, and its events are still on their way: recorded at once, that save
	// read as no change by the time they came, and got no snapshot.
	ownSettle          = 500 * time.Millisecond
	guardPollInterval  = 5 * time.Second
	snapshotMaxRetries = 5
	snapshotRetryDelay = 1500 * time.Millisecond
)

// reconcileInterval is how often every watched game is checked against the
// state the watcher believes it is in.
//
// A watch reports changes; it does not guarantee it saw them all. Events are
// dropped when a burst overruns the buffer, a folder created during one can
// end up watched by nobody, and a change landing between the last event and
// the debounce firing raises nothing further. All of those leave a live watch
// whose baseline no longer describes the folder — and because every correction
// was itself driven by an event, nothing will ever fix it. Measured at four
// minutes with no sign of recovering; the only reason it was not four hours is
// that the test gave up.
//
// That baseline decides whether a save holds changes a pull might overwrite,
// so a stale one is wrong in the direction that costs someone a save.
//
// The cost is real and worth stating plainly, because it is the same cost this
// package spent a release removing. Every pass walks each watched tree; with
// the hash cache that walk stats files rather than reading them, but the cache
// also forces a genuine re-read of anything it has held for cacheMaxAge (an
// hour), so a reconcile running forever guarantees one full read of every
// tracked save per hour. Before this, an idle game with no events was never
// walked at all.
//
// Fifteen minutes is the compromise. It turns "wrong until something else
// happens to touch this folder" into "wrong for at most a quarter of an hour",
// which is the difference that matters, while keeping the walk rare enough not
// to reinstate the constant disk activity people reported. Shorten it and the
// walking becomes noticeable on a large library; lengthen it and a dropped
// event costs more time holding a baseline that is wrong.
//
// A variable rather than a constant so tests can drive it; nothing else writes
// to it.
var reconcileInterval = 15 * time.Minute

// Callbacks connect the watcher to the rest of the daemon without import
// cycles. All are required.
type Callbacks struct {
	// IgnoreRules returns a game's exclusion list (the .gitignore-style text).
	// The recorded hash covers everything EXCEPT excluded paths, because the
	// sync engine compares against the same value to decide whether the save
	// holds changes a pull might overwrite — and a pull can never overwrite a
	// file it is not syncing. Counting excluded files here would make that
	// check fire on every pull, for a game whose config is simply newer than
	// its last snapshot.
	//
	// The cost is that editing ONLY an excluded file does not itself trigger
	// an automatic snapshot; it is still captured by the next snapshot taken
	// for any other reason. Optional: nil means nothing is excluded.
	IgnoreRules func(gameID string) string
	// GetLastManifestHash returns the hash recorded at the previous
	// auto-snapshot (empty string if none).
	GetLastManifestHash func(gameID string) (string, error)
	// SetLastManifestHash records the hash for the snapshot just taken.
	SetLastManifestHash func(gameID, hash string) error
	// CreateSnapshot takes the auto-snapshot. Retried on failure.
	CreateSnapshot func(gameID string) error
	// SnapshotGaveUp is told when a pass gave up on its auto-snapshot after
	// every retry, with the last error; the change is taken again at the next
	// pass. May be nil.
	SnapshotGaveUp func(gameID string, err error)
	// OnChanged fires after a successful auto-snapshot (the daemon uses it
	// to kick off P2P sync). Optional-in-behavior: may be nil.
	OnChanged func(gameID string)
	// Log receives human-readable watcher activity. May be nil.
	Log func(level, msg string)
	// SyncWriting reports whether a sync on this device is writing the game
	// now, or was a moment ago: a burst the watcher cannot attribute — an
	// overflow of file events — is then taken for the sync's. May be nil.
	SyncWriting func(gameID string) bool
	// SyncWritingNow reports whether a sync is writing the game at this
	// moment: the watcher looks at the burst once it has finished. May be nil.
	SyncWritingNow func(gameID string) bool
	// HoldSnapshot reports whether a change should not be snapshotted now:
	// the game is being played, and a checkpoint was taken recently. The
	// change is not recorded as captured either, so the next one, or the end
	// of the session, still sees it. May be nil.
	HoldSnapshot func(gameID string) bool
}

// syncWriting reports whether a sync is or was just writing a game
// (Callbacks.SyncWriting).
func (e *Engine) syncWriting(gameID string) bool {
	return e.cb.SyncWriting != nil && e.cb.SyncWriting(gameID)
}

// syncWritingNow reports whether a sync is writing a game at this moment
// (Callbacks.SyncWritingNow).
func (e *Engine) syncWritingNow(gameID string) bool {
	return e.cb.SyncWritingNow != nil && e.cb.SyncWritingNow(gameID)
}

// Engine owns one watch goroutine per tracked game.
type Engine struct {
	cb Callbacks

	mu     sync.Mutex
	games  map[string]*gameWatch
	closed bool

	// catchUp carries games that have just come under watch and need checking
	// against their last recorded snapshot. See catchUpWorker.
	catchUp    chan catchUpJob
	catchUpCtx context.Context
	stopCatch  context.CancelFunc
	// catchUpDone is closed when the catch-up worker has returned; Stop
	// waits for it (bounded), so a check already taking a snapshot finishes
	// before whatever Stop is for goes on.
	catchUpDone chan struct{}

	// reconcileEvery is this engine's copy of reconcileInterval, read once
	// when it is built.
	//
	// A field rather than the package variable read from inside the worker,
	// because that read would happen on the new goroutine while whoever set
	// the variable carries on — a test restoring the real interval after
	// starting an engine writes it concurrently with that read. Starting a
	// goroutine orders the writes that came BEFORE it and nothing after, so
	// that is a data race, and one only the race detector would ever show.
	reconcileEvery time.Duration
}

// catchUpJob is one game to check after its watch starts.
type catchUpJob struct {
	gameID   string
	savePath string
	extra    map[string]string
	isFile   bool
}

type gameWatch struct {
	gameID   string
	savePath string
	// extra maps a save location's name to its path on this device, for the
	// games whose save is split across more than one folder. Watched the same
	// way the main folder is: a change in any of them is a change to the game,
	// and without this a settings folder would only ever sync when the user
	// pressed the button.
	extra map[string]string
	// linked maps the folder a linked save location points at to the
	// location's own path (delta.RealRoot). The folders are watched where
	// they point, so that is where events are reported from; what OpenSave
	// itself wrote is recorded under the path it wrote through.
	linked map[string]string
	isFile bool
	fsw    *fsnotify.Watcher
	cancel context.CancelFunc
	done   chan struct{}
	// log is the engine's logger, held here so stop() can report a watch
	// that refused to exit. Nil in tests that build a gameWatch directly.
	log func(level, msg string)
	// closeFS stands in for fsw.Close when set: a test's way of having a
	// close that never returns.
	closeFS func() error

	// rewatch records that some folder under this game is known NOT to be
	// watched, so the next pass re-registers everything.
	//
	// Registering a new subfolder happens once, on its Create event, and
	// nothing repeated it: if that Add failed — a permission, a race with
	// shutdown, a limit — the folder stayed unwatched for the life of the
	// process, silently, because the error was discarded. A watch that is
	// missing raises no events to tell you it is missing, which is what makes
	// this class of failure invisible.
	//
	// Atomic because two goroutines set it: the event loop, and
	// registerFolders when an Add fails.
	rewatch atomic.Bool

	// What the burst since the last snapshot check was made of: changes
	// OpenSave applied itself (owntouch), anything else, or both. Read and
	// written only by the event loop.
	ownEvents, otherEvents bool
	// touched is what the filesystem named in that burst, so only those files'
	// hashes are dropped (delta.InvalidateFiles); touchedAll is set when it is
	// not known what changed, and the whole save is read again. Event loop only.
	touched    map[string]struct{}
	touchedAll bool
	// registered is the folders put under watch since the last rescan: what
	// was written into them before that raised no event. Written by
	// registerFolders, taken by the event loop.
	registeredMu sync.Mutex
	registered   []string
	// foreignFolders: a folder queued for watching since the last rescan was
	// not one OpenSave created, or the watch started on a busy folder. The
	// rescan that follows registration counts as someone else's change only
	// then — a pull creates folders and writes into them before they are
	// watched, and that is still the pull. Event loop only.
	foreignFolders bool
	// foreignInside: a folder that just came under watch holds something that
	// is not OpenSave's, whoever made the folder (holdsForeign).
	foreignInside atomic.Bool
	// settling: OpenSave wrote the save, and that is not recorded yet
	// (Engine.Settling).
	settling atomic.Bool

	// folders carries directories to put under watch to registerFolders. See
	// there for why the event loop does not register them itself.
	folders chan string
	// rescan asks the event loop to read the tree again once things are
	// quiet: sent when a batch of folders has come under watch, and when a
	// watch starts on a folder that was busy while it was being registered.
	// Buffered by one, and sent without waiting — one pending request covers
	// any number more.
	rescan chan struct{}

	// checks carries folders whose immediate subfolders are to be checked
	// for any not yet watched, to registerFolders (see checkFolders).
	// checking holds the folders queued and not yet checked, so a burst of
	// Writes to one folder costs one check, not one per Write.
	checks     chan string
	checkingMu sync.Mutex
	checking   map[string]bool
}

// folderQueueSize bounds the directories waiting to be registered. A burst
// that creates more than this at once is not lost: the overflow sets rewatch,
// and the next pass re-registers the whole tree.
const folderQueueSize = 1024

// New creates a watcher Engine.
func New(cb Callbacks) *Engine {
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{
		cb:    cb,
		games: map[string]*gameWatch{},
		// Buffered so starting a large library never blocks on the worker.
		// Dropping a catch-up when the queue is full is safe: the next change
		// to that game snapshots it anyway, and the periodic watch reconcile
		// re-queues it.
		catchUp:     make(chan catchUpJob, 256),
		catchUpCtx:  ctx,
		stopCatch:   cancel,
		catchUpDone: make(chan struct{}),
		// Read here, on the caller's goroutine, not inside the worker.
		reconcileEvery: reconcileInterval,
	}
	go func() {
		defer close(e.catchUpDone)
		e.catchUpWorker()
	}()
	go e.reconcileWorker()
	return e
}

// reconcileWorker re-checks every watched game on a timer.
//
// It queues the same job a starting watch queues, so everything catchUpOne is
// careful about applies unchanged: games with no baseline are left alone, the
// checks run one at a time rather than reading every save at once, and a game
// whose folder still matches its baseline produces nothing at all. The only
// difference is what prompts it.
func (e *Engine) reconcileWorker() {
	ticker := time.NewTicker(e.reconcileEvery)
	defer ticker.Stop()
	for {
		select {
		case <-e.catchUpCtx.Done():
			return
		case <-ticker.C:
			for _, job := range e.watchedJobs() {
				e.queueCatchUp(job)
			}
		}
	}
}

// watchedJobs describes every live watch, for the reconcile.
//
// Collected under the lock and queued outside it: queueCatchUp never blocks,
// but holding the engine lock across a loop over every game is how Watch and
// Unwatch end up waiting on unrelated work.
func (e *Engine) watchedJobs() []catchUpJob {
	e.mu.Lock()
	defer e.mu.Unlock()
	jobs := make([]catchUpJob, 0, len(e.games))
	for _, gw := range e.games {
		jobs = append(jobs, catchUpJob{
			gameID:   gw.gameID,
			savePath: gw.savePath,
			extra:    gw.extra,
			isFile:   gw.isFile,
		})
	}
	return jobs
}

// catchUpWorker snapshots games that changed while nobody was watching.
//
// Starting a watch is not retroactive: it reports what happens next, and says
// nothing about what happened while it was not running. A game saved while
// OpenSave was closed, or while its watch was down after a failed start, was
// therefore left with no snapshot of that state — the change sat on disk, and
// the local history skipped it until the game happened to save again. The
// peer reconcile would still carry the files to another device, so this was
// never lost data; what was missing was the snapshot you would restore from,
// which is the thing people reach for when something goes wrong.
//
// The check is the same one a change triggers: build the manifest, compare it
// to the hash recorded at the last auto-snapshot, and take one if they differ.
// Unchanged games cost a walk and nothing else.
//
// Deliberately one at a time. Three hundred games catching up at once would
// read every save at once, on a machine that has just started — exactly the
// disk storm this program has been trying to stop making.
func (e *Engine) catchUpWorker() {
	for {
		select {
		case <-e.catchUpCtx.Done():
			return
		case job := <-e.catchUp:
			e.catchUpOne(job)
		}
	}
}

// catchUpAgainAfter is when a game is looked at again that a sync was writing.
const catchUpAgainAfter = time.Second

// catchUpOne checks one game against the hash recorded at its last
// auto-snapshot, and snapshots it if the folder has moved on.
//
// Only for games that already have a recorded hash. Writing a baseline for one
// that has none looks harmless and is not: the write happens on this worker,
// concurrently with whatever the user is doing, so a save made in that instant
// would be recorded as the baseline and the change it represents would never
// be snapshotted. Suppressing a real snapshot to gain a nominal one is the
// wrong trade in a program whose job is keeping copies — so a game with no
// baseline is left alone, and gets one from its first ordinary change.
func (e *Engine) catchUpOne(job catchUpJob) {
	if e.cb.GetLastManifestHash == nil {
		return
	}
	last, err := e.cb.GetLastManifestHash(job.gameID)
	if err != nil || last == "" {
		return
	}
	// A sync is writing it: looked at once that is done. Following the other
	// devices to a branch that is new here empties the folder before it fills
	// it, and the watch can start in between, as a game is tracked or as
	// OpenSave starts. The empty folder was snapshotted, and all of the save
	// taken for deleted here.
	if e.syncWritingNow(job.gameID) {
		time.AfterFunc(catchUpAgainAfter, func() { e.queueCatchUp(job) })
		return
	}
	// A baseline exists, so the ordinary change path answers the question: it
	// compares against that hash and snapshots only if they differ. Worst case
	// it races a real change and takes one snapshot too many, which is the
	// harmless direction.
	e.handleChange(e.catchUpCtx, &gameWatch{
		gameID:   job.gameID,
		savePath: job.savePath,
		extra:    job.extra,
		isFile:   job.isFile,
		log:      e.cb.Log,
	})
}

// queueCatchUp asks for a game to be checked, without blocking.
func (e *Engine) queueCatchUp(job catchUpJob) {
	select {
	case e.catchUp <- job:
	default:
		// Queue full: skipped rather than waited on. The next change to this
		// game snapshots it, and the reconcile will offer it again.
	}
}

// ErrStopped is returned by a watch started on an engine that has already
// been stopped — the process is shutting down, and not watching is correct.
var ErrStopped = errors.New("watcher engine is stopped")

// Watch starts (or restarts) watching a game's save location.
//
// The expensive part — the recursive walk that registers every subfolder —
// happens BEFORE taking the engine lock: a big tree must never block
// Watch/Unwatch calls for other games (a wedged engine can otherwise only
// be fixed by restarting the app).
func (e *Engine) Watch(gameID, savePath string) error {
	return e.WatchWithLocations(gameID, savePath, nil)
}

// WatchWithLocations watches a game's main save folder plus any extra save
// locations it has, by name.
//
// One fsnotify watcher covers all of them: an event in any location means the
// game changed, and what follows — snapshot, then sync — is the same work
// whichever folder it came from.
func (e *Engine) WatchWithLocations(gameID, savePath string, extra map[string]string) error {
	isFile, err := delta.ResolveLocalSaveFilePath(savePath)
	if err != nil {
		return fmt.Errorf("inspect save path: %w", err)
	}

	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("create fs watcher: %w", err)
	}
	// Something must take events while the folders are added, or adding them
	// can wait forever. See drainWhileRegistering.
	registering := drainWhileRegistering(fsw)

	// Single-file saves: watch the parent directory (survives the file
	// being unlinked+recreated by safe-write); directory saves: watch the
	// tree recursively (fsnotify is non-recursive by itself).
	if isFile {
		if err := fsw.Add(filepath.Dir(savePath)); err != nil {
			closeWatcher(fsw, fsw.Close, watchStopTimeout)
			return fmt.Errorf("watch parent dir: %w", err)
		}
	} else {
		// A save folder that is not there is not created here. Tracking
		// refuses a folder that does not exist, so a missing one went —
		// deleted, moved by a reinstall, on a drive or card not plugged in.
		// Creating it put an empty folder where the save had been, and the
		// next sync read every file as deleted and deleted them on the other
		// devices too: the copies left. See e2e/missing_folder_test.go. The
		// daemon watches it again once it is back (ResyncWatchers).
		if _, statErr := os.Stat(savePath); statErr != nil {
			closeWatcher(fsw, fsw.Close, watchStopTimeout)
			if errors.Is(statErr, fs.ErrNotExist) {
				return fmt.Errorf("%w: %s", ErrSaveFolderMissing, savePath)
			}
			return fmt.Errorf("inspect save dir: %w", statErr)
		}
		if err := addRecursive(context.Background(), fsw, savePath); err != nil {
			closeWatcher(fsw, fsw.Close, watchStopTimeout)
			return fmt.Errorf("watch save dir tree: %w", err)
		}
	}

	// A location that cannot be watched is logged and skipped rather than
	// failing the game: losing automatic snapshots of a mods folder is not a
	// reason to stop watching the save.
	watched := map[string]string{}
	for name, path := range extra {
		if path == "" {
			continue
		}
		// Not created either, for the same reason as the main folder.
		if _, statErr := os.Stat(path); statErr != nil {
			e.log("warn", fmt.Sprintf("the %q save location of %s is not there (%s), so it is not watched — "+
				"it will not be created, since an empty folder in its place would read as its files deleted", name, gameID, path))
			continue
		}
		if err := addRecursive(context.Background(), fsw, path); err != nil {
			e.log("warn", fmt.Sprintf("cannot watch the %q save location of %s: %v", name, gameID, err))
			continue
		}
		watched[name] = path
	}
	busy := registering()

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		closeWatcher(fsw, fsw.Close, watchStopTimeout)
		return ErrStopped
	}
	if existing, ok := e.games[gameID]; ok {
		delete(e.games, gameID)
		e.mu.Unlock()
		existing.stop() // may wait on the old run goroutine — not under the lock
		e.mu.Lock()
	}

	ctx, cancel := context.WithCancel(context.Background())
	gw := &gameWatch{
		gameID:   gameID,
		savePath: savePath,
		extra:    watched,
		linked:   linkedRoots(savePath, watched),
		isFile:   isFile,
		fsw:      fsw,
		cancel:   cancel,
		done:     make(chan struct{}),
		log:      e.log,
		folders:  make(chan string, folderQueueSize),
		rescan:   make(chan struct{}, 1),
		checks:   make(chan string, folderQueueSize),
	}
	if busy {
		gw.rewatch.Store(true)
		// What the folder holds is nobody's change OpenSave knows of: this
		// rescan must not record it as its own, or a change made while the
		// app was closed would become the baseline before the catch-up
		// below could see it. Set before the event loop starts.
		gw.foreignFolders = true
		gw.rescan <- struct{}{} // buffered and empty: cannot block
	}
	e.games[gameID] = gw
	e.mu.Unlock()
	go e.run(ctx, gw)

	e.log("info", fmt.Sprintf("watching %s (%s mode)", logging.Quote(savePath), map[bool]string{true: "single-file", false: "directory"}[isFile]))

	// A watch reports what happens next, not what already happened. Check
	// whether this folder changed while nobody was watching it — after a
	// restart, or after a watch that failed to start earlier and has just
	// been retried — and snapshot it if so.
	e.queueCatchUp(catchUpJob{gameID: gameID, savePath: savePath, extra: watched, isFile: isFile})
	return nil
}

// Watching reports whether a game is currently being watched, and at which
// path. Reconciling the watch set against the database needs this: Watch
// replaces an existing watch outright — stopping its goroutine and re-adding
// every fsnotify registration — so re-watching everything to pick up one new
// game would tear down and rebuild all the others for nothing.
func (e *Engine) Watching(gameID string) (savePath string, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	gw, ok := e.games[gameID]
	if !ok {
		return "", false
	}
	return gw.savePath, true
}

// Settling reports whether OpenSave has just written a game's save and that is
// not recorded yet. Until then the recorded hash is of the save before, and one
// a sync has just put there reads as changed here. A change of the game's own
// is one, recorded or not, so it does not count: nor does a log it goes on
// writing, in a file left out of syncing.
func (e *Engine) Settling(gameID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	gw, ok := e.games[gameID]
	return ok && gw.settling.Load()
}

// WatchedGames returns the ids currently being watched.
func (e *Engine) WatchedGames() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	ids := make([]string, 0, len(e.games))
	for id := range e.games {
		ids = append(ids, id)
	}
	return ids
}

// Unwatch stops watching a game. The (possibly slow) wait for the watch
// goroutine happens outside the engine lock so other games' operations
// are never blocked.
func (e *Engine) Unwatch(gameID string) {
	e.mu.Lock()
	gw, ok := e.games[gameID]
	if ok {
		delete(e.games, gameID)
	}
	e.mu.Unlock()
	if ok {
		gw.stop()
	}
}

// Stop shuts down every watch goroutine.
func (e *Engine) Stop() {
	if e.stopCatch != nil {
		e.stopCatch()
	}
	e.mu.Lock()
	e.closed = true
	stopping := make([]*gameWatch, 0, len(e.games))
	for id, gw := range e.games {
		stopping = append(stopping, gw)
		delete(e.games, id)
	}
	e.mu.Unlock()
	for _, gw := range stopping {
		gw.stop()
	}
	// A catch-up already under way may be writing a snapshot. Stop returned
	// while it did, and the daemon went on to close its database and the
	// app to quit, or a test to remove the folder it was writing into
	// (TestAddingAnOrdinarySaveLocationStillWorks on Linux CI: "directory not
	// empty"). Bounded, as stopping a watch is.
	if e.catchUpDone != nil {
		select {
		case <-e.catchUpDone:
		case <-time.After(watchStopTimeout):
			e.log("warn", fmt.Sprintf("a catch-up check did not finish within %s of stopping; left running", watchStopTimeout))
		}
	}
}

// ErrSaveFolderMissing is a watch refused because the save folder is not
// there. The folder is not created; see WatchWithLocations.
var ErrSaveFolderMissing = errors.New("the save folder is not there")

// watchStopTimeout bounds how long stopping one watch may wait for its run
// loop to exit. Generous next to the work the loop does between select turns,
// and short enough that a user quitting the app does not sit looking at a
// window that will not close.
const watchStopTimeout = 5 * time.Second

func (gw *gameWatch) stop() {
	// Cancel BEFORE closing, so the guard in addRecursive sees the cancelled
	// context and stops issuing new Adds. Closing is what actually wakes the
	// loop — it closes the Events channel, which the select treats as "the
	// watcher is gone, return" — so it cannot simply be dropped: without it
	// the loop keeps grinding through its event backlog and takes far longer
	// to notice it should stop.
	gw.cancel()
	deadline := time.Now().Add(watchStopTimeout)
	closeFS := gw.fsw.Close
	if gw.closeFS != nil {
		closeFS = gw.closeFS
	}
	closed := closeWatcher(gw.fsw, closeFS, watchStopTimeout)

	// Bounded regardless. The ordering above removes the known way to wedge
	// this, but it cannot make the window vanish: cancel() can still land
	// between addRecursive's check and the Add it guards. stop() is on the
	// path that quits the application, where a wait that never ends is a
	// window that never closes — so this guarantee is worth holding on its
	// own, independently of the bug that prompted it.
	//
	// Giving up leaks a goroutine and a watcher handle. Against a process that
	// never exits that is the right trade: the leak lasts only as long as the
	// process, and stopping is nearly always the last thing it does.
	exited := true
	select {
	case <-gw.done:
	case <-time.After(time.Until(deadline)):
		exited = false
	}
	if (!closed || !exited) && gw.log != nil {
		gw.log("warn", fmt.Sprintf(
			"the watcher for %s did not stop within %s and was abandoned — "+
				"its goroutine is left running; this is a bug, but shutting down "+
				"matters more than waiting for it", gw.gameID, watchStopTimeout))
	}
}

// closeWatcher closes fsw with closeFS — its Close, bar tests — waiting at
// most timeout, and reports whether the close finished.
//
// fsnotify's Close can wait forever on Windows (v1.10.1). It asks the
// backend's reader goroutine to stop by leaving a request on a channel, and a
// reader that is waiting to hand over an error takes that request as its cue
// to give up the error — and consumes it. The request is gone; the reader goes
// back to waiting for file activity, and Close waits for an answer that never
// comes. The error it is holding is typically an overflow, which is what a
// burst of writes produces, and nothing reads errors once the run loop has
// been cancelled. Captured from a 45-minute test timeout: stop() inside Close,
// the reader in GetQueuedCompletionStatus. It reproduces every time: overflow
// a folder, leave the error unread, close.
//
// So anything the reader is waiting to hand over is taken first, which means
// it is not waiting when the request arrives, and taking continues while it
// closes. What that leaves is an error raised in the instant between the two,
// and the bound is for that.
//
// The taking beforehand is not what the test shows. Taking while closing
// alone passed it too: it starts at once, while the close waits for its
// goroutine to be scheduled, so it usually gets there first. Usually is the
// word — the hang was only ever seen under a fully loaded suite, where the
// order goroutines run in is least predictable — and taking first removes the
// dependence on that order for the error already waiting.
func closeWatcher(fsw *fsnotify.Watcher, closeFS func() error, timeout time.Duration) bool {
	events, errs := fsw.Events, fsw.Errors
	for pending := true; pending; {
		select {
		case _, ok := <-events:
			if !ok {
				events = nil
			}
		case _, ok := <-errs:
			if !ok {
				errs = nil
			}
		default:
			pending = false
		}
	}

	closed := make(chan struct{})
	go func() {
		defer close(closed)
		_ = closeFS()
	}()
	give := time.NewTimer(timeout)
	defer give.Stop()
	for {
		select {
		case <-closed:
			return true
		case _, ok := <-events:
			if !ok {
				events = nil
			}
		case _, ok := <-errs:
			if !ok {
				errs = nil
			}
		case <-give.C:
			return false
		}
	}
}

// run is the per-game event loop: filter -> debounce -> guard -> snapshot.
func (e *Engine) run(ctx context.Context, gw *gameWatch) {
	defer close(gw.done)

	var debounce *time.Timer
	var debounceC <-chan time.Time
	// ownHash is what a burst of OpenSave's own changes left, recorded once
	// ownSettled fires (ownSettle).
	var ownHash string
	var ownSettled <-chan time.Time
	resetDebounce := func() {
		ownSettled = nil
		if gw.ownEvents {
			gw.settling.Store(true)
		}
		if debounce == nil {
			debounce = time.NewTimer(debounceDelay)
			debounceC = debounce.C
			return
		}
		if !debounce.Stop() {
			select {
			case <-debounce.C:
			default:
			}
		}
		debounce.Reset(debounceDelay)
	}

	go e.registerFolders(ctx, gw)

	for {
		select {
		case <-ctx.Done():
			return

		case event, ok := <-gw.fsw.Events:
			if !ok {
				return
			}
			if !gw.eventRelevant(event) {
				continue
			}
			own := owntouch.Recent(gw.asWritten(event.Name))
			if own {
				gw.ownEvents = true
			} else {
				gw.otherEvents = true
			}
			folderWrite := false
			// New subdirectory in directory mode: extend the watch — on
			// registerFolders, never here. See registerFolders.
			if !gw.isFile && event.Has(fsnotify.Create) {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					if !own {
						gw.foreignFolders = true
					}
					gw.queueFolder(event.Name)
				}
			}
			// A Write to a watched folder: an entry inside it was created,
			// removed or renamed. If that entry is a folder whose own Create
			// was missed, nothing else ever puts it under watch, so its
			// immediate subfolders are checked (checkFolders).
			if !gw.isFile && event.Has(fsnotify.Write) {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					folderWrite = true
					if !own {
						gw.foreignFolders = true
					}
					gw.queueCheck(event.Name)
				}
			}
			// A Write to a folder says an entry inside it changed, and that
			// entry has an event of its own. Taking the folder for changed
			// would drop everything in it for one new file.
			if !folderWrite {
				gw.touch(event.Name)
			}
			resetDebounce()

		case <-gw.rescan:
			// Folders just came under watch, or the watch started on a folder
			// that was busy. Anything written into a folder before its watch
			// existed raised no event of its own, so read the tree again once
			// things are quiet. Whose change that is follows from whose
			// folders they were, and from what is in them.
			if gw.foreignInside.Swap(false) || gw.foreignFolders {
				gw.otherEvents = true
			} else {
				gw.ownEvents = true
			}
			gw.foreignFolders = false
			// What was written into them before they were watched has no
			// event to name it.
			gw.touchRegistered()
			resetDebounce()

		case err, ok := <-gw.fsw.Errors:
			if !ok {
				return
			}
			// Errors were being discarded entirely, which mattered most for
			// the one that means "events were dropped": after an overflow we
			// know something changed and not what, so ignoring it loses the
			// change silently. Treat it as a change and let the debounced
			// handler rescan — the manifest comparison then finds whatever
			// the missed events would have told us.
			if errors.Is(err, fsnotify.ErrEventOverflow) {
				e.log("warn", fmt.Sprintf(
					"file events overflowed for %q — rescanning to find what changed", gw.gameID))
				// Re-register the folders as well as rescanning them.
				//
				// Almost everything the loop does with an event is to use it
				// as a trigger — handleChange reads the folder from disk, so
				// which event arrived does not matter. The exception is above:
				// a Create for a new subdirectory is what puts that
				// subdirectory under watch. Lose that one event and the folder
				// is never watched, so nothing inside it ever raises another —
				// a rescan would find today's contents and then go quiet
				// again. Re-adding is idempotent: fsnotify keeps one watch per
				// directory and allocates no second buffer for one it already
				// has.
				gw.rewatch.Store(true)
				gw.touchedAll = true // not known which files
				// The missed events could be anyone's — unless a sync is
				// writing this game, which is what overflows the queue: a
				// pull of a save of many files does, again and again, and
				// each was taken for the game saving, an automatic snapshot
				// of a half-pulled save every few seconds.
				if e.syncWriting(gw.gameID) {
					gw.ownEvents = true
				} else {
					gw.otherEvents = true
				}
			} else {
				e.log("warn", fmt.Sprintf("watching %q: %v", gw.gameID, err))
				continue
			}
			resetDebounce()

		case <-debounceC:
			debounce = nil
			debounceC = nil
			// A sync still writing this game: look at the burst once it has
			// finished, not at a save half-way between two states.
			if e.syncWritingNow(gw.gameID) {
				resetDebounce()
				continue
			}
			// Re-register, so a folder that went unwatched is watched from
			// here on, and read the tree below, so it is found now. Doing only
			// one of those leaves it correct today and silent tomorrow.
			//
			// The registering is handed to registerFolders rather than done
			// here, so it may finish after the read below. That leaves no gap:
			// registerFolders asks for another read once the folders are in
			// place, which covers anything written between the two.
			if gw.rewatch.Swap(false) {
				gw.touchedAll = true // something may have gone unseen
				gw.queueFolder(gw.savePath)
				for _, extra := range gw.extra {
					gw.queueFolder(extra)
				}
			}
			// The filesystem said these folders changed, which is better
			// evidence than any stamp comparison — so drop their cached
			// hashes and let handleChange read what is actually on disk.
			//
			// Only what the events named, and the whole save when they may not
			// say everything (touchedAll). A rename names both ends, and a
			// name that is a folder covers what is in it; a file deleted and
			// made again on the same size and time is named too. The whole
			// save was dropped here every time, so one file written by a game
			// of a quarter of a million cost reading them all again, after
			// every burst, for as long as it was played.
			//
			// Here rather than on each event, because one burst of writes
			// fires many events and each invalidation scans the cache. Once
			// per burst is the same guarantee for a fraction of the work, and
			// it still lands before anything reads. Idle folders produce no
			// events at all, so a quiet game keeps its cache.
			gw.dropTouched()
			ownOnly := gw.ownEvents && !gw.otherEvents
			gw.ownEvents, gw.otherEvents = false, false
			if ownHash = e.handleChangeFrom(ctx, gw, ownOnly); ownHash != "" {
				ownSettled = time.After(ownSettle)
			} else {
				gw.settling.Store(false)
			}

		case <-ownSettled:
			ownSettled = nil
			if err := e.cb.SetLastManifestHash(gw.gameID, ownHash); err != nil {
				e.log("warn", fmt.Sprintf("failed to record manifest hash for %q: %v", gw.gameID, err))
			}
			gw.settling.Store(false)
		}
	}
}

// eventRelevant filters raw fs events: dotfiles are ignored everywhere; in
// single-file mode only events on the save file itself count (compared
// case-insensitively on Windows via EqualFold — save paths there are
// case-preserving but insensitive).
func (gw *gameWatch) eventRelevant(event fsnotify.Event) bool {
	name := filepath.Base(event.Name)
	if strings.HasPrefix(name, ".") {
		return false
	}
	if strings.HasSuffix(name, ".opensave.tmp") {
		return false
	}
	// A file the launcher rewrites on its own (Steam's remotecache.vdf, on
	// every start) is not a save: it is never synced, so it does not wake the
	// watcher either.
	if delta.NeverSynced(name) {
		return false
	}
	if gw.isFile {
		return strings.EqualFold(
			filepath.Clean(event.Name),
			filepath.Clean(gw.savePath),
		)
	}
	return true
}

// handleChange runs after the debounce window: wait out any file locks
// (gameplay guard), skip if content is unchanged since the last
// auto-snapshot, then snapshot with retries and notify.
func (e *Engine) handleChange(ctx context.Context, gw *gameWatch) {
	e.handleChangeFrom(ctx, gw, false)
}

// handleChangeFrom is handleChange told whether every change in the burst was
// one OpenSave applied itself — a pull, a deletion a peer asked for, mtimes a
// conflict resolution touched (owntouch).
//
// Those are not a new save. They are a sync, which keeps its own history
// (the mirror snapshot of a pull, the safety snapshot before files are
// replaced). Snapshotting them as well took a full auto-snapshot every couple
// of seconds while a peer deleted files one request at a time, each of a save
// half-way between two states, until they had filled the retention budget and
// pushed out the snapshots worth keeping. So the burst only moves the recorded
// hash, which keeps the next real change measured against what is actually on
// disk; anything not known to be ours is snapshotted as before. That hash is
// returned, for the event loop to record (ownSettle).
func (e *Engine) handleChangeFrom(ctx context.Context, gw *gameWatch, ownOnly bool) (own string) {
	// Gameplay guard: the game may still be mid-write.
	for anyFileLocked(gw.savePath) {
		e.log("info", fmt.Sprintf("save files for %q are in use; waiting (gameplay guard)", gw.gameID))
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(guardPollInterval):
		}
	}

	manifest, failures, err := delta.BuildMultiManifest(gw.savePath, gw.extra)
	if err != nil {
		e.log("warn", fmt.Sprintf("manifest build failed for %q: %v", gw.gameID, err))
		return ""
	}
	for name, failure := range failures {
		e.log("warn", fmt.Sprintf("cannot read the %q save location of %s: %v", name, gw.gameID, failure))
	}
	// ContentHash, not ManifestHash: this asks "did anything about this game
	// change", which has to cover every one of its folders. For a game with
	// one folder the two are the same value, so nothing already recorded is
	// invalidated by the upgrade.
	ignoreText := ""
	if e.cb.IgnoreRules != nil {
		ignoreText = e.cb.IgnoreRules(gw.gameID)
	}
	currentHash := ContentHash(manifest, ignoreText)

	lastHash, err := e.cb.GetLastManifestHash(gw.gameID)
	if err == nil && lastHash == currentHash {
		e.log("info", fmt.Sprintf("no content change for %q; skipping auto-snapshot", gw.gameID))
		return ""
	}
	if ownOnly {
		return currentHash
	}
	// Recorded by a build that still counted launcher files: the same save in
	// today's terms, re-taken once rather than snapshotted as a change.
	if err == nil && lastHash != "" && lastHash == contentHashWithLauncherFiles(manifest, ignoreText) {
		if err := e.cb.SetLastManifestHash(gw.gameID, currentHash); err != nil {
			e.log("warn", fmt.Sprintf("failed to record manifest hash for %q: %v", gw.gameID, err))
		}
		return ""
	}
	if e.cb.HoldSnapshot != nil && e.cb.HoldSnapshot(gw.gameID) {
		return "" // being played: kept by the session (a checkpoint, or its end)
	}

	for attempt := 1; attempt <= snapshotMaxRetries; attempt++ {
		err = e.cb.CreateSnapshot(gw.gameID)
		if err == nil {
			break
		}
		e.log("warn", fmt.Sprintf("auto-snapshot failed for %q (attempt %d/%d): %v", gw.gameID, attempt, snapshotMaxRetries, err))
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(snapshotRetryDelay):
		}
	}
	if err != nil {
		e.log("error", fmt.Sprintf("auto-snapshot permanently failed for %q: %v", gw.gameID, err))
		if e.cb.SnapshotGaveUp != nil {
			e.cb.SnapshotGaveUp(gw.gameID, err)
		}
		return ""
	}

	if err := e.cb.SetLastManifestHash(gw.gameID, currentHash); err != nil {
		e.log("warn", fmt.Sprintf("failed to record manifest hash for %q: %v", gw.gameID, err))
	}
	e.log("success", fmt.Sprintf("auto-snapshot created for %q", gw.gameID))

	// Stopped while the snapshot was taken — auto-sync switched off, the game
	// untracked, the app quitting: the snapshot is kept, as it is the save as
	// it changed, but nothing more happens on behalf of a watch nobody wants.
	// A snapshot can take seconds, longer than stopping waits (stop), so this
	// ran on after the watch was given up and started a sync of a game whose
	// auto-sync had just been switched off.
	if ctx.Err() != nil {
		return ""
	}
	if e.cb.OnChanged != nil {
		e.cb.OnChanged(gw.gameID)
	}
	return ""
}

// anyFileLocked walks the save location and reports whether any file in it
// is currently held with an incompatible sharing mode.
func anyFileLocked(savePath string) bool {
	return AnyFileLocked(savePath)
}

// AnyFileLocked reports whether the game still has a save file open in a way
// that would stop it being read or replaced — the gameplay guard, for callers
// outside the watcher that must not write under a running game either.
func AnyFileLocked(savePath string) bool {
	info, err := os.Stat(savePath)
	if err != nil {
		return false
	}
	if !info.IsDir() {
		return isFileLocked(savePath)
	}
	locked := false
	savePath = delta.RealRoot(savePath) // a linked save folder is walked where it points (delta.RealRoot)
	filepath.Walk(savePath, func(path string, walkInfo os.FileInfo, walkErr error) error {
		if walkErr != nil || walkInfo.IsDir() {
			return nil
		}
		if isFileLocked(path) {
			locked = true
			return filepath.SkipAll
		}
		return nil
	})
	return locked
}

// registerFolders puts directories under watch on behalf of the event loop.
//
// It has to be a goroutine of its own. fsnotify's Windows backend serves Add
// from the goroutine that delivers events, and only between deliveries: an Add
// waits for that goroutine to be free, and that goroutine waits for someone to
// take the event it is holding. The event loop used to register new subfolders
// itself, so when a folder was created with more events right behind it — a
// new profile folder and the files written into it — the loop sat in Add
// waiting on a reader that was waiting on the loop. Neither ever moved again.
// The game's watch was dead from then on: no events, no automatic snapshots,
// nothing sent to other devices until the fifteen-minute reconcile or a
// restart. Four hundred new folders at once did it about two runs in five,
// and a goroutine dump showed exactly those two, each waiting on the other.
//
// Here the loop keeps taking events while this waits, so the wait ends.
func (e *Engine) registerFolders(ctx context.Context, gw *gameWatch) {
	added := false
	for {
		select {
		case <-ctx.Done():
			return
		case dir := <-gw.folders:
			if err := addRecursive(ctx, gw.fsw, dir); err != nil {
				if ctx.Err() != nil {
					return
				}
				// Not fatal, and not ignorable either: this folder is now
				// invisible to the watcher. Re-register on the next pass rather
				// than discovering it never again.
				gw.rewatch.Store(true)
				e.log("warn", fmt.Sprintf(
					"could not watch folder %q for %q (%v) — will retry", dir, gw.gameID, err))
			} else {
				gw.noteRegistered(dir)
				added = true
				gw.noteForeign(dir)
			}
		case dir := <-gw.checks:
			gw.checkingMu.Lock()
			delete(gw.checking, watchKey(dir)) // the key queueCheck marked it under
			gw.checkingMu.Unlock()
			if e.checkFolders(ctx, gw, dir) {
				added = true
			}
			if ctx.Err() != nil {
				return
			}
		}
		// Once the queues are empty, not per folder: a burst of new folders
		// costs one more read of the tree, not hundreds. And not after a
		// failure alone — the retry waits for the next real change, as it
		// always has, rather than rescanning every two seconds against a
		// folder that cannot be watched.
		if added && len(gw.folders) == 0 && len(gw.checks) == 0 {
			added = false
			select {
			case gw.rescan <- struct{}{}:
			default:
			}
		}
	}
}

// checkFolders puts under watch any immediate subfolder of dir that is not
// watched yet, and reports whether it added one (GitHub #91).
//
// A folder created together with its parent — MkdirAll of profiles\slot1,
// then a save written into slot1 — could end up unwatched under load: the
// parent's Create came, the parent was registered, but no Create for the
// subfolder ever arrived, and every file written into it afterwards went
// unseen until the fifteen-minute reconcile. What did arrive was a Write on
// the parent: that is how Windows reports, from the grandparent's watch, an
// entry added inside it. So on a Write to a folder its immediate subfolders
// are checked.
//
// Cheap for folders with many entries: the listing comes without a stat per
// entry, a folder holding only files stops there, and what is watched is
// looked up once per check, only when there are subfolders to look up. A
// burst of Writes to one folder is one check (queueCheck).
func (e *Engine) checkFolders(ctx context.Context, gw *gameWatch, dir string) bool {
	// Listed so that it can still be removed meanwhile: the Write that brought
	// this here may be a restore, or the game, emptying the folder
	// (fsx.ReadDirShared).
	entries, err := fsx.ReadDirShared(dir)
	if err != nil {
		return false // gone again, or unreadable: its own events will tell
	}
	var subs []string
	for _, en := range entries {
		if en.IsDir() && !strings.HasPrefix(en.Name(), ".") {
			subs = append(subs, filepath.Join(dir, en.Name()))
		}
	}
	if len(subs) == 0 {
		return false
	}
	watched := map[string]bool{}
	for _, w := range gw.fsw.WatchList() {
		watched[watchKey(w)] = true
	}
	added := false
	for _, sub := range subs {
		if watched[watchKey(sub)] {
			continue
		}
		if err := addRecursive(ctx, gw.fsw, sub); err != nil {
			if ctx.Err() != nil {
				return added
			}
			gw.rewatch.Store(true)
			e.log("warn", fmt.Sprintf("could not watch folder %q for %q (%v) — will retry", sub, gw.gameID, err))
			continue
		}
		gw.noteRegistered(sub)
		added = true
		gw.noteForeign(sub)
	}
	return added
}

// noteForeign looks at what a folder held by the time it came under watch, for
// which there were no events. A folder OpenSave made or removed a moment ago
// counts as its own, and so did all that was found in it. But a game can make
// it again and save into it at once: that save got no snapshot, and went to no
// other device until the next routine check.
//
// Not for a whole save location, registered again after events were lost:
// everything in it from before would count as somebody's change.
func (gw *gameWatch) noteForeign(dir string) {
	if gw.foreignInside.Load() || watchKey(dir) == watchKey(gw.savePath) {
		return
	}
	for _, extra := range gw.extra {
		if watchKey(dir) == watchKey(extra) {
			return
		}
	}
	_ = filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
		if err != nil || path == dir {
			return nil
		}
		if gw.eventRelevant(fsnotify.Event{Name: path}) && !owntouch.Recent(gw.asWritten(path)) {
			gw.foreignInside.Store(true)
			return filepath.SkipAll
		}
		return nil
	})
}

// watchKey compares watched paths as the filesystem does.
func watchKey(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		p = strings.ToLower(p)
	}
	return p
}

// linkedRoots maps where each linked save location points to the location's
// own path, for the locations that are links.
func linkedRoots(savePath string, extra map[string]string) map[string]string {
	var out map[string]string
	for _, p := range append([]string{savePath}, mapValues(extra)...) {
		if real := delta.RealRoot(p); real != p {
			if out == nil {
				out = map[string]string{}
			}
			out[filepath.Clean(real)] = filepath.Clean(p)
		}
	}
	return out
}

func mapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

// asWritten is an event's path as OpenSave writes it: under a linked save
// location's own path rather than the folder it points at.
func (gw *gameWatch) asWritten(name string) string {
	for real, link := range gw.linked {
		if name == real {
			return link
		}
		if strings.HasPrefix(name, real+string(filepath.Separator)) {
			return link + name[len(real):]
		}
	}
	return name
}

// queueFolder hands a directory to registerFolders without waiting. When the
// queue is full it asks for the whole tree to be registered on the next pass
// instead: waiting here is the very thing registerFolders exists to avoid.
func (gw *gameWatch) queueFolder(dir string) {
	select {
	case gw.folders <- dir:
	default:
		gw.rewatch.Store(true)
	}
}

// queueCheck asks registerFolders to check dir's immediate subfolders
// (checkFolders), once while a check of it is pending. Without waiting; when
// the queue is full, the whole tree is registered on the next pass instead.
func (gw *gameWatch) queueCheck(dir string) {
	key := watchKey(dir)
	gw.checkingMu.Lock()
	if gw.checking[key] {
		gw.checkingMu.Unlock()
		return
	}
	if gw.checking == nil {
		gw.checking = map[string]bool{}
	}
	gw.checking[key] = true
	gw.checkingMu.Unlock()
	select {
	case gw.checks <- dir:
	default:
		gw.checkingMu.Lock()
		delete(gw.checking, key)
		gw.checkingMu.Unlock()
		gw.rewatch.Store(true)
	}
}

// drainWhileRegistering takes a new watcher's events while its folders are
// being added, and reports whether any arrived.
//
// Watch registers the whole tree before the event loop exists, and the same
// wait described at registerFolders applies: the walk adds the top folder
// first, so a folder that is busy while its watch starts — a game running as
// OpenSave launches — has events queued long before a big tree is done, and
// an Add made while nobody takes them never returns. Watch hung there, and the
// daemon starts its watches one after another, so everything after that game
// hung with it.
//
// What arrives here is noted, not acted on. The loop that starts next treats
// it as a burst whose events were lost: it registers the tree again and reads
// it, because a subfolder created mid-walk may have been missed by the walk,
// and its Create is among what was just discarded.
func drainWhileRegistering(fsw *fsnotify.Watcher) (finish func() (sawActivity bool)) {
	stop := make(chan struct{})
	result := make(chan bool, 1)
	go func() {
		saw := false
		defer func() { result <- saw }()
		for {
			select {
			case <-stop:
				return
			case _, ok := <-fsw.Events:
				if !ok {
					return
				}
				saw = true
			case _, ok := <-fsw.Errors:
				if !ok {
					return
				}
				saw = true
			}
		}
	}()
	return func() bool {
		close(stop)
		return <-result
	}
}

// addRecursive registers root and every subdirectory with the fs watcher.
//
// Never call it where fsw's events are not being taken — see registerFolders.
//
// ctx is the watch's own context, and the walk abandons itself once that
// context is cancelled, so a shutdown does not keep queueing new work.
//
// This is defence in depth, not the fix for the shutdown hang — stating that
// plainly because the comment is otherwise easy to trust too far. It narrows
// the window in which an Add can be issued after Close (fsnotify's Windows
// backend serves Add from a goroutine Close tears down, and an Add that
// arrives afterwards waits for a reply that never comes). But cancel() can
// still land between this check and the Add it guards, and removing this guard
// could not be shown to change the outcome under realistic load. What actually
// guarantees shutdown is the bounded wait in stop().
func addRecursive(ctx context.Context, fsw *fsnotify.Watcher, root string) error {
	root = delta.RealRoot(root) // a linked save folder is walked where it points (delta.RealRoot)
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil {
			return nil // unreadable subdir: skip, don't fail the whole watch
		}
		if info.IsDir() {
			if strings.HasPrefix(filepath.Base(path), ".") && path != root {
				return filepath.SkipDir
			}
			// AddWith rather than Add, to size the per-directory buffer.
			return fsw.AddWith(path, fsnotify.WithBufferSize(watchBufferBytes))
		}
		return nil
	})
}

func (e *Engine) log(level, msg string) {
	if e.cb.Log != nil {
		e.cb.Log(level, msg)
	}
}

// ContentHash is the value recorded at each automatic snapshot: the game's
// content across all its locations, less what its ignore rules exclude.
// Anything asking "has this save changed since its last snapshot" compares
// against that recorded value, so it has to compute it this way — one
// definition, or the question gets two answers.
func ContentHash(m delta.Manifest, ignoreRules string) string {
	rules := ignore.Parse(ignoreRules)
	if rules.Empty() && !holdsLauncherFiles(m) {
		return m.ContentHash()
	}
	return filterForHash(m, func(p string) bool {
		return delta.NeverSynced(p) || (!rules.Empty() && rules.Match(p))
	}).ContentHash()
}

// contentHashWithLauncherFiles is ContentHash as it was before launcher files
// (delta.NeverSynced) were left out: the value recorded by an earlier build,
// which handleChange recognises once and re-takes, so the update is not taken
// for the save changing.
func contentHashWithLauncherFiles(m delta.Manifest, ignoreRules string) string {
	if rules := ignore.Parse(ignoreRules); !rules.Empty() {
		return filterForHash(m, rules.Match).ContentHash()
	}
	return m.ContentHash()
}

func holdsLauncherFiles(m delta.Manifest) bool {
	for p := range m.Files {
		if delta.NeverSynced(p) {
			return true
		}
	}
	for _, root := range m.Extra {
		for p := range root.Files {
			if delta.NeverSynced(p) {
				return true
			}
		}
	}
	return false
}

// filterForHash drops excluded paths before the content hash is taken, so the
// value recorded here means the same thing the sync engine means by it.
func filterForHash(m delta.Manifest, leaveOut func(string) bool) delta.Manifest {
	out := delta.Manifest{Files: make(map[string]delta.FileEntry, len(m.Files))}
	for p, entry := range m.Files {
		if !leaveOut(p) {
			out.Files[p] = entry
		}
	}
	for _, d := range m.Dirs {
		if !leaveOut(d) {
			out.Dirs = append(out.Dirs, d)
		}
	}
	if len(m.Extra) > 0 {
		out.Extra = make(map[string]delta.RootManifest, len(m.Extra))
		for name, root := range m.Extra {
			sub := delta.RootManifest{Files: make(map[string]delta.FileEntry, len(root.Files))}
			for p, entry := range root.Files {
				if !leaveOut(p) {
					sub.Files[p] = entry
				}
			}
			for _, d := range root.Dirs {
				if !leaveOut(d) {
					sub.Dirs = append(sub.Dirs, d)
				}
			}
			out.Extra[name] = sub
		}
	}
	return out
}
