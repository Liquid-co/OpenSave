// Package snapshot implements ZIP-based save versioning and branch
// switching, porting src/daemon/snapshot.js: snapshots are ZIP archives
// (store method, no compression — saves are usually already compressed or
// small) of the save folder's contents (or the single save file), with
// per-branch history, retention pruning, and safety snapshots before any
// destructive restore.
package snapshot

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/drain"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/winreg"
)

// UploadHook is called after each snapshot is created, with the local zip
// path and the remote filename encoding game metadata
// (gameId__branch__snap_<ts>.zip). Wired to cloud backup in Phase 3; nil
// disables it.
//
// It is called ON the goroutine that took the snapshot and must return
// promptly — an implementation that does real work should start its own
// goroutine. Create used to do that for it, which meant a hook wanting to
// register the work for shutdown (as the cloud upload does) could only count
// itself from inside the new goroutine, racing whatever was waiting on the
// count. Handing the hook control of its own goroutine lets it register
// before starting one.
type UploadHook func(zipPath, remoteFileName string)

// IncompleteError is an automatic snapshot discarded because files of the
// save could not be read — in use by the game, or changing while it was
// archived (CreateAutomatic).
type IncompleteError struct {
	Game    string
	Skipped []string
}

func (e *IncompleteError) Error() string {
	return fmt.Sprintf("snapshot of %q discarded: %d file(s) could not be read (e.g. %s) — taken again at the next chance",
		e.Game, len(e.Skipped), e.Skipped[0])
}

// Manager performs snapshot/branch operations against the store and
// filesystem.
type Manager struct {
	Store *store.Store
	// OnRestoreProgress is told how far a restore of a game has come: its
	// phase (PhaseRebuilding, PhaseChecking, PhaseWriting) and how many of
	// how many done; phase "" when it is over. Optional.
	OnRestoreProgress func(gameID, phase string, done, total int)
	OnUpload          UploadHook
	// OnCreated fires for every snapshot written, before its upload starts.
	// current is false for a copy kept of a save about to be replaced (see
	// CreateBeforeReplacing). Optional; runs on the snapshotting goroutine
	// and must return promptly.
	OnCreated func(snap store.Snapshot, current bool)
	// OnRestored fires after a snapshot has been put back in place as the
	// game's save. Optional; same rules as OnCreated.
	OnRestored func(snap store.Snapshot)
	// Log receives operational warnings (skipped unreadable files, …).
	// Optional; nil disables.
	Log func(level, msg string)
	// WriteGate is held around every restore and branch switch this manager
	// makes. Each rewrites a game's save folder — clears it, then fills it —
	// and a sync must never read the folder half-way (syncengine/settle.go),
	// or it takes the half-filled folder for the save and passes that on. The
	// daemon sets it to the sync engine's Writing. Held here rather than by
	// each caller, so a restore added later cannot forget it. Optional; nil
	// holds nothing.
	WriteGate func(gameID string) (done func())
	// PlaceGate is held around every restore as well, and lets one at a time
	// replace a game's save: a restore must not land in the middle of a sync
	// putting its files in place. The daemon sets it to the sync engine's
	// Placing. Optional; nil holds nothing.
	PlaceGate func(gameID string) (done func())
	// KeepFor is what a restore or branch switch of a game leaves alone: the
	// files this device's rules exclude from syncing (see Keep). The daemon
	// sets it. Required: Restore, SwitchBranch and PreviewRestore refuse,
	// before touching anything, when it is nil.
	KeepFor func(game store.Game) Keep
	// now is swappable for tests; defaults to time.Now.
	now func() time.Time
	// idMu serialises snapshot id selection against insertion; see
	// claimAndInsert.
	idMu sync.Mutex
	// stagingSeq names the in-progress archive uniquely, independently of
	// the clock.
	stagingSeq atomic.Uint64
	// inFlight counts snapshots currently being written, and restores and
	// branch switches under way (writing), so shutdown can wait for them. A snapshot is started from several places — the watcher, a
	// sync following the peer's branch, a safety copy before a restore — and
	// each writes an archive into the backups directory and then a row. Left
	// running past shutdown it wrote into a directory that was being deleted
	// and recorded against a database that was already closed.
	inFlight drain.Group
	// sharedMu is held by a compaction and by the clean-up of shared files
	// (shared.go): a compaction names shared files before any list does, and
	// a clean-up running then would take them for unused. pendingRoots are
	// clean-ups put off because a compaction was running.
	sharedMu     sync.Mutex
	pendingMu    sync.Mutex
	pendingRoots map[string]bool
}

// WaitForInFlight blocks until every snapshot being written has finished, or
// until the timeout. Callers should stop whatever starts snapshots first —
// otherwise a new one can begin after the wait and before the store closes.
func (m *Manager) WaitForInFlight(timeout time.Duration) bool {
	return m.inFlight.Wait(timeout)
}

// New creates a snapshot Manager.
func New(s *store.Store) *Manager {
	return &Manager{Store: s, now: time.Now}
}

// ParseExportEntryName splits a "gameId__branch__snapId.zip" entry name
// (the .sscb export / cloud upload naming scheme) into its parts.
func ParseExportEntryName(name string) (gameID, branch, snapID string, ok bool) {
	name = strings.TrimSuffix(name, ".zip")
	parts := strings.SplitN(name, "__", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", "", false
	}
	return parts[0], parts[1], parts[2], true
}

// SaveChanged is the comment of the snapshot taken when a save has changed on
// this device.
const SaveChanged = "Auto backup"

var branchNameRe = regexp.MustCompile(`[^a-z0-9_-]`)

// CleanBranchName sanitizes a user-supplied branch name the same way the
// JS app does: lowercase, restricted to [a-z0-9_-].
func CleanBranchName(name string) string {
	return branchNameRe.ReplaceAllString(toLower(name), "")
}

func toLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// Create makes a new snapshot of the game's current save state on its
// active branch, prunes history beyond the game's maxSnapshots, and fires
// the background upload hook.
func (m *Manager) Create(gameID, comment string, isSystemAuto bool) (store.Snapshot, error) {
	game, err := m.Store.GetGame(gameID)
	if err != nil {
		return store.Snapshot{}, err
	}
	return m.createOnBranch(gameID, game.ActiveBranch, comment, isSystemAuto, true)
}

// CreateAutomatic is the snapshot the watcher takes when a save has changed.
//
// It is the one snapshot not kept when it could not read every file of the
// save (IncompleteError): it would stand in the history as a save that never
// existed and, counted against retention, push out a complete one. Nothing is
// lost by not keeping it: the watcher leaves the change unrecorded and takes
// it again at its next pass. Every other snapshot is kept as it was, missing
// files and all, with a warning: one taken by hand, and above all the copy
// kept before a sync, a restore or a conflict replaces the save — refusing
// that would stop the replacing, quietly, for as long as a game holds a file
// open.
func (m *Manager) CreateAutomatic(gameID string) (store.Snapshot, error) {
	game, err := m.Store.GetGame(gameID)
	if err != nil {
		return store.Snapshot{}, err
	}
	return m.createOnBranchFrom(gameID, game.ActiveBranch, "", "", true, true, true, false)
}

// CreateBeforeReplacing keeps a copy of a save that is about to be replaced —
// by a restore, a sync, the other side of a conflict, a branch switch.
//
// The archive is the same as Create's. What differs is what it means: the
// save it holds is on its way out, so it is not "the save this device has",
// which is what OnCreated's current flag tells the cloud mirror. Taken with
// Create, the copy was the newest snapshot a device had, and another device
// reading the mirror would have been offered the old save under a new date.
//
// It is also kept as a safety copy (store.Snapshot.Safety), budgeted apart
// from the automatic history: taken on every sync that replaces a file and
// every restore, these would otherwise be what pushes that history out.
func (m *Manager) CreateBeforeReplacing(gameID, comment string) (store.Snapshot, error) {
	game, err := m.Store.GetGame(gameID)
	if err != nil {
		return store.Snapshot{}, err
	}
	return m.createOnBranchFrom(gameID, game.ActiveBranch, "", comment, true, false, false, true)
}

// createOnBranch snapshots the current save state onto a named branch, which
// is usually the active one. Seeding a freshly created branch is the
// exception: the state being captured is the one being branched FROM, and it
// has to land on the new branch for switching to it to restore anything.
//
// current reports whether the snapshot is of the save as it now stands and
// will go on standing, as opposed to a copy kept before replacing it.
func (m *Manager) createOnBranch(gameID, branch, comment string, isSystemAuto, current bool) (store.Snapshot, error) {
	return m.createOnBranchFrom(gameID, branch, "", comment, isSystemAuto, current, false, false)
}

// CreateOnBranchFrom snapshots a folder that is not the game's save onto one
// of its branches, as that branch's save: the game's main save location only,
// with none of its others.
//
// It is how the other device's version of a save is kept beside this one's
// without ever being put in the save folder — answering a conflict with
// "keep both". Putting it there and snapshotting it meant switching the game
// to another branch and back, emptying the folder on the way, and a folder
// emptied by a sync reads to everything else as a save deleted.
func (m *Manager) CreateOnBranchFrom(gameID, branch, dir, comment string) (store.Snapshot, error) {
	if dir == "" {
		return store.Snapshot{}, errors.New("no folder to snapshot")
	}
	return m.createOnBranchFrom(gameID, branch, dir, comment, true, false, false, false)
}

// createOnBranchFrom is createOnBranch with the folder to archive given: ""
// for the game's own save locations, as always. discardIncomplete is for
// CreateAutomatic alone, safety for CreateBeforeReplacing.
func (m *Manager) createOnBranchFrom(gameID, branch, from, comment string, isSystemAuto, current, discardIncomplete, safety bool) (store.Snapshot, error) {
	m.inFlight.Add()
	defer m.inFlight.Done()

	folders := m.Store.FoldersSince(gameID) // before they are looked up: see below
	game, err := m.Store.GetGame(gameID)
	if err != nil {
		return store.Snapshot{}, err
	}
	settings, err := m.Store.GetSettings()
	if err != nil {
		return store.Snapshot{}, err
	}
	if branch == "" {
		branch = game.ActiveBranch
	}

	if err := ensureSavePathExists(game.SavePath); err != nil {
		return store.Snapshot{}, err
	}

	// Every save location the game has, not just the main one. A game with
	// none produces exactly the archive it always did.
	src := game.SavePath
	var extraRoots map[string]string
	if from != "" {
		src = from
	} else if roots, err := m.Store.GameRootPaths(gameID); err == nil {
		extraRoots = roots
	}

	backupDir := filepath.Join(settings.BackupsDir, gameID, branch)
	if err := checkOutside(filepath.Join(backupDir, "a.zip"), src, extraRoots); err != nil {
		return store.Snapshot{}, err
	}
	if err := os.MkdirAll(backupDir, 0o777); err != nil {
		return store.Snapshot{}, fmt.Errorf("create backup dir: %w", err)
	}

	// Zip under a staging name, then claim an id and rename. Naming the zip
	// after the id up front would mean choosing the id before the slow part,
	// and the id cannot be chosen safely until it is about to be inserted.
	// Uniqueness must not come from m.now: that clock is swappable and tests
	// freeze it, which handed every concurrent snapshot the same staging name
	// and made them fight over one file. A counter cannot be frozen.
	stagingPath := filepath.Join(backupDir,
		fmt.Sprintf(".staging-%d-%d.zip", os.Getpid(), m.stagingSeq.Add(1)))
	if from == "" {
		// Refresh the registry capture before archiving it. The capture is a
		// file in one of the game's locations, so the zip picks it up with
		// everything else — but the file is only as current as the last time it
		// was written, and the registry has changed since the game was played.
		m.refreshRegistryCapture(game, settings, extraRoots)
	}
	// The game's own save, onto its branch: unchanged files are copied from
	// the branch's previous snapshot rather than compressed again (reuse.go).
	var reuse *reuseSource
	if from == "" {
		reuse = m.openReuseSource(gameID, branch)
	}
	skipped, captured, err := zipRootsCapturing(src, extraRoots, stagingPath, reuse)
	reuse.Close()
	if err != nil {
		os.Remove(stagingPath)
		return store.Snapshot{}, fmt.Errorf("zip save data: %w", err)
	}
	defer os.Remove(stagingPath) // no-op once renamed
	// An automatic snapshot missing files is not kept, and any other is (see
	// CreateAutomatic).
	if len(skipped) > 0 {
		if discardIncomplete {
			return store.Snapshot{}, &IncompleteError{Game: game.Name, Skipped: skipped}
		}
		if m.Log != nil {
			m.Log("warn", fmt.Sprintf("snapshot of %q skipped %d unreadable file(s), e.g. %s", game.Name, len(skipped), skipped[0]))
		}
	}

	if comment == "" {
		if isSystemAuto {
			comment = SaveChanged
		} else {
			comment = "Manual snapshot"
		}
	}

	snap, zipPath, err := m.claimAndInsert(gameID, branch, backupDir, stagingPath, comment, isSystemAuto, safety)
	if err != nil {
		return store.Snapshot{}, err
	}
	snapshotID := snap.ID

	// A snapshot is dated when it is finished. A location given another folder
	// while it was being written would be in it since before this snapshot,
	// which holds the files of the one before: the next snapshot then found
	// them missing and recorded them as deleted here.
	if ms, err := strconv.ParseInt(strings.TrimPrefix(snapshotID, "snap_"), 10, 64); err == nil {
		if err := m.Store.DateFoldersAfter(gameID, folders, ms); err != nil && m.Log != nil {
			m.Log("warn", err.Error())
		}
	}

	// What this snapshot holds, file by file, recorded once and never
	// revisited. It is what lets a later caller ask whether some exact content
	// is recoverable, rather than infer it from a whole-save value that
	// several subsystems had to keep current and none of them did.
	//
	// A failure here is logged rather than returned: the archive is on disk and
	// the row is in the database, so the snapshot is real and refusing to
	// return it would throw away a good backup over bookkeeping. The cost of
	// the missing rows is that this snapshot cannot prove what it holds, and
	// callers already treat that as "assume not captured".
	if err := m.Store.RecordSnapshotFiles(snapshotID, captured); err != nil && m.Log != nil {
		m.Log("warn", fmt.Sprintf(
			"snapshot %s of %q was written but its file list was not recorded, so it cannot show what it captured: %v",
			snapshotID, game.Name, err))
	}

	// Write down what disappeared since the previous snapshot.
	//
	// A deletion has to be recorded when it happens, because it cannot be
	// recovered afterwards: the shared lineage is rebuilt from the intersection
	// of two devices' current manifests, so once the file is gone locally the
	// lineage stops proving it was ever shared. Working it out here costs one
	// comparison against a list already stored, and it is the only moment when
	// both the before and after states are in hand.
	//
	// Not for a folder that is not the save (CreateOnBranchFrom): what it lacks
	// was never deleted from this device's save.
	if from == "" {
		m.recordDeletionsSince(gameID, branch, snapshotID, captured)
	}

	// Before the upload hook, so anything the upload does afterwards sees a
	// record that already names this snapshot.
	if m.OnCreated != nil {
		// Not the game's save any more if a location was given another folder
		// while this was being written: it is of the folder before.
		m.OnCreated(snap, current && maps.Equal(folders, m.Store.FoldersSince(gameID)))
	}

	m.pruneRetention(game)

	// A snapshot with no files inside is almost always a wrong tracked
	// path (native location tracked while the game plays through
	// Proton, dir emptied by an uninstall, ...). Keep it locally — it's
	// honest history — but say so loudly and never mirror it to the
	// cloud, where an "empty backup" destroys trust silently.
	if fileCount, cErr := zipFileCount(zipPath); cErr == nil && fileCount == 0 {
		if m.Log != nil {
			m.Log("warn", fmt.Sprintf(
				"snapshot of %q contains no files — check that the tracked save location (%s) is where the game actually saves; cloud mirror skipped",
				game.Name, game.SavePath))
		}
		return snap, nil
	}

	if m.OnUpload != nil {
		// The branch this snapshot landed on, which is not always the active
		// one: seeding a new branch records the state onto that branch while
		// the game is still on the old one.
		remoteName := fmt.Sprintf("%s__%s__%s.zip", gameID, branch, snapshotID)
		// Called directly, not in a goroutine of ours: see UploadHook.
		m.OnUpload(zipPath, remoteName)
	}

	return snap, nil
}

// Mirrored sends a snapshot this manager did not write to the cloud, as it
// sends every snapshot it writes: the copy a sync records of the paired
// device's snapshot, which is the save as it stands after the sync. Without
// it "Back up each new snapshot" skipped exactly that one, and a device that
// takes its saves from another by syncing never backed them up.
//
// Only the upload. OnCreated is not called: what moving the cloud record to
// another device's snapshot would mean for the cloud's own offers is not
// settled here. An empty archive is not sent, as in create.
func (m *Manager) Mirrored(gameID, branch, snapshotID, zipPath string) {
	if m.OnUpload == nil {
		return
	}
	if n, err := zipFileCount(zipPath); err != nil || n == 0 {
		return
	}
	m.OnUpload(zipPath, fmt.Sprintf("%s__%s__%s.zip", gameID, branch, snapshotID))
}

// zipFileCount returns the number of regular-file entries in a zip.
func zipFileCount(zipPath string) (int, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	n := 0
	for _, f := range r.File {
		if !f.FileInfo().IsDir() {
			n++
		}
	}
	return n, nil
}

// claimAndInsert picks a free snapshot id, moves the staged zip into place
// under that name, and records it — as one operation, under a lock.
//
// Ids are snap_<unix-millis>, so two snapshots taken in the same millisecond
// want the same id. That is not hypothetical: a sync snapshotting several
// games at once, or the automatic backup before a rollback landing beside a
// manual one, does it on any reasonably fast machine. It surfaced as
// "UNIQUE constraint failed: snapshots.id" and the snapshot did not happen —
// a backup that silently did not get taken.
//
// Checking whether an id is free and then inserting it is not enough on its
// own: between the two, another goroutine claims the same id. The lock closes
// that window, and the insert is still retried on a collision so a second
// process (the CLI daemon alongside the app) cannot slip through either.
//
// Walking forward a millisecond keeps the id numeric, which snapIDToTimestamp
// relies on to read the time back out of it. Being a millisecond out is
// meaningless; not existing is not.
func (m *Manager) claimAndInsert(gameID, branch, backupDir, stagingPath, comment string, isSystemAuto, safety bool) (store.Snapshot, string, error) {
	info, err := os.Stat(stagingPath)
	if err != nil {
		return store.Snapshot{}, "", err
	}
	size := info.Size()

	m.idMu.Lock()
	defer m.idMu.Unlock()

	ms := m.now().UnixMilli()
	for attempt := 0; attempt < 1000; attempt++ {
		id := "snap_" + strconv.FormatInt(ms, 10)
		if _, err := m.Store.GetSnapshot(id); err == nil {
			ms++
			continue // already taken
		}

		zipPath := filepath.Join(backupDir, id+".zip")
		if err := os.Rename(stagingPath, zipPath); err != nil {
			return store.Snapshot{}, "", fmt.Errorf("name snapshot archive: %w", err)
		}

		snap := store.Snapshot{
			ID:           id,
			GameID:       gameID,
			BranchName:   branch,
			Timestamp:    time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z"),
			Comment:      comment,
			IsSystemAuto: isSystemAuto,
			ZipPath:      zipPath,
			SizeBytes:    size,
			Safety:       safety,
		}
		if err := m.Store.CreateSnapshot(snap); err != nil {
			// Put the archive back under the staging name either way, so the
			// next attempt has something to move and a failure leaves no
			// half-named file behind.
			if renameErr := os.Rename(zipPath, stagingPath); renameErr != nil {
				os.Remove(zipPath)
				return store.Snapshot{}, "", err
			}
			// Only an id collision is worth walking forward for. Anything
			// else — a closed database, a full disk — will fail identically
			// on all 1000 attempts, and reporting it as "could not find a
			// free snapshot id" hides the actual cause behind a wrong one.
			if !isIDCollision(err) {
				return store.Snapshot{}, "", err
			}
			ms++
			continue
		}
		return snap, zipPath, nil
	}
	return store.Snapshot{}, "", fmt.Errorf("could not find a free snapshot id near %d", ms)
}

// AdoptArchive records an archive made elsewhere, a backup being imported, as
// a new snapshot of a game's branch: moved from stagingPath into backupDir,
// then named and recorded the way a snapshot taken here is (claimAndInsert).
// So it gets an id no other snapshot holds. An import that named it
// snap_<now> itself could hit an id a snapshot taken moments before already
// held, or one the manager had moved ahead to, and then recorded nothing
// while its archive replaced that snapshot's own (GitHub #89).
func (m *Manager) AdoptArchive(gameID, branch, backupDir, stagingPath, comment string) (store.Snapshot, error) {
	snap, _, err := m.claimAndInsert(gameID, branch, backupDir, stagingPath, comment, true, false)
	return snap, err
}

// isIDCollision reports whether an insert failed because the id was already
// taken, as opposed to any other database error. SQLite reports this as a
// uniqueness violation naming the column; the driver (modernc) surfaces it as
// a plain error, so the text is what there is to match on.
func isIDCollision(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// pruneRetention deletes the oldest snapshots (metadata + zip file,
// best-effort on the file) beyond the game's retention limits. A limit
// of 0 or below disables pruning for that kind.
//
// Retention applies to EVERY branch, not just the active one: conflict
// resolutions and manual branching create side branches whose snapshots
// would otherwise accumulate forever (a real disk-filler once a game has
// picked up a few conflict-* branches).
func (m *Manager) pruneRetention(game store.Game) {
	m.pruneGameAllBranches(game)
}

// pruneGameAllBranches deletes snapshots beyond the limits on every branch
// of a game and returns how many were removed and the bytes freed.
//
// Automatic and manual snapshots are budgeted separately (see
// SnapshotsBeyondRetentionByKind): a game that auto-saves constantly must not
// be able to evict the snapshots its user took deliberately.
func (m *Manager) pruneGameAllBranches(game store.Game) (removed int, freed int64) {
	// Nothing to do only when BOTH kinds are unlimited. Checking just the
	// automatic limit here would skip manual pruning entirely for the common
	// setup of "keep all auto-saves, keep 20 manual".
	if game.MaxSnapshots <= 0 && game.MaxManualSnapshots <= 0 {
		return 0, 0
	}
	branches, err := m.Store.ListBranches(game.ID)
	if err != nil {
		return 0, 0
	}
	for _, branch := range branches {
		beyond, err := m.Store.SnapshotsBeyondRetentionByKind(
			game.ID, branch, game.MaxSnapshots, game.MaxManualSnapshots)
		if err != nil {
			continue
		}
		var gone []store.Snapshot
		for _, snap := range beyond {
			if err := m.Store.DeleteSnapshot(snap.ID); err != nil {
				continue
			}
			gone = append(gone, snap)
			removed++
		}
		freed += m.dropArchives(gone) // best-effort, same as the JS app
	}
	return removed, freed
}

// PruneAllGames applies each game's retention limit across all its
// branches immediately — the "clean up old snapshots now" action. It also
// sweeps abandoned conflict-* branches (non-active leftovers, chiefly from
// resolved "keep both" conflicts), whose snapshots the per-branch limit
// never touches because each branch stays under it, and, when the setting
// is on, the age rule (see PruneOlderThan). Returns the total snapshots
// removed and bytes freed.
func (m *Manager) PruneAllGames() (removed int, freed int64, err error) {
	games, err := m.Store.ListGames()
	if err != nil {
		return 0, 0, err
	}
	for _, game := range games {
		r, f := m.pruneGameAllBranches(game)
		removed += r
		freed += f

		for _, branch := range m.abandonedConflictBranches(game) {
			r, f := m.DeleteBranch(game.ID, branch)
			removed += r
			freed += f
		}
	}
	if settings, sErr := m.Store.GetSettings(); sErr == nil && settings.AutoDeleteBackups && settings.AutoDeleteDays > 0 {
		r, f, _ := m.PruneOlderThan(settings.AutoDeleteDays)
		removed += r
		freed += f
	}
	return removed, freed, nil
}

// PruneOlderThan deletes the automatic snapshots older than the given number
// of days — the ones OpenSave took on its own: before a sync replaced files,
// on a save, at a conflict, mirrored from a peer. It is the "auto-delete old
// backups" setting, which was stored and shown for a long time and enforced
// by nothing.
//
// Three things are never deleted by age. Pinned snapshots, which is what
// pinning is for. Snapshots a person took themselves:
// those are budgeted separately everywhere else and a date is no reason to
// discard a deliberate save point. And the newest snapshot on every branch,
// whatever its kind and age: a branch with no snapshot at all has nothing to
// roll back to, and a game that has not been played in months is exactly the
// one whose only copy must not disappear on a timer.
//
// Returns the game ids that lost at least one snapshot, so a caller can tell
// the dashboard which histories changed.
func (m *Manager) PruneOlderThan(days int) (removed int, freed int64, touched []string) {
	gameTouched := map[string]bool{}
	var gone []store.Snapshot
	defer func() { freed += m.dropArchives(gone) }()
	for _, snap := range m.olderThan(days) {
		if err := m.Store.DeleteSnapshot(snap.ID); err != nil {
			continue
		}
		gone = append(gone, snap)
		removed++
		if !gameTouched[snap.GameID] {
			gameTouched[snap.GameID] = true
			touched = append(touched, snap.GameID)
		}
	}
	return removed, freed, touched
}

// olderThan is the age rule's choice, deleting nothing: every automatic,
// unpinned snapshot past the age that is not the newest on its branch, nor the
// one that holds its save (SaveOf).
func (m *Manager) olderThan(days int) []store.Snapshot {
	if days <= 0 {
		return nil
	}
	cutoff := m.now().Add(-time.Duration(days) * 24 * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	games, err := m.Store.ListGames()
	if err != nil {
		return nil
	}
	var out []store.Snapshot
	for _, game := range games {
		branches, err := m.Store.ListBranches(game.ID)
		if err != nil {
			continue
		}
		for _, branch := range branches {
			snaps, err := m.Store.ListSnapshots(game.ID, branch) // newest first
			if err != nil || len(snaps) < 2 {
				continue
			}
			save, _, err := m.SaveOf(game.ID, branch, nil)
			if err != nil {
				continue
			}
			for _, snap := range snaps[1:] { // [0] is the newest: always kept
				if snap.IsSystemAuto && !snap.Pinned && snap.Timestamp < cutoff && snap.ID != save.ID {
					out = append(out, snap)
				}
			}
		}
	}
	return out
}

// abandonedConflictBranches are the branches clean-up deletes whole: left
// over from a conflict, not the one in play, and holding nothing pinned — a
// pinned snapshot keeps its whole branch, since deleting the branch would
// take the pinned one with it.
func (m *Manager) abandonedConflictBranches(game store.Game) []string {
	branches, err := m.Store.ListBranches(game.ID)
	if err != nil {
		return nil
	}
	var out []string
	for _, branch := range branches {
		if branch == game.ActiveBranch || !strings.HasPrefix(branch, "conflict-") {
			continue
		}
		if pinned, pErr := m.Store.BranchHasPinned(game.ID, branch); pErr != nil || pinned {
			continue
		}
		out = append(out, branch)
	}
	return out
}

// PrunePlan lists, deleting nothing, every snapshot PruneAllGames would
// delete now: past a game's limits, on an abandoned conflict branch, or past
// the age rule when it is on. It is what "Clean up now" would free, shown
// before anyone presses it — and it is chosen by the same functions the
// clean-up uses, so the two cannot disagree.
func (m *Manager) PrunePlan() ([]store.Snapshot, error) {
	games, err := m.Store.ListGames()
	if err != nil {
		return nil, err
	}
	var out []store.Snapshot
	seen := map[string]bool{}
	add := func(s store.Snapshot) {
		if !seen[s.ID] {
			seen[s.ID] = true
			out = append(out, s)
		}
	}
	for _, game := range games {
		if game.MaxSnapshots > 0 || game.MaxManualSnapshots > 0 {
			branches, _ := m.Store.ListBranches(game.ID)
			for _, branch := range branches {
				beyond, err := m.Store.SnapshotsBeyondRetentionByKind(game.ID, branch, game.MaxSnapshots, game.MaxManualSnapshots)
				if err != nil {
					continue
				}
				for _, s := range beyond {
					add(s)
				}
			}
		}
		for _, branch := range m.abandonedConflictBranches(game) {
			snaps, _ := m.Store.ListSnapshots(game.ID, branch)
			for _, s := range snaps {
				add(s)
			}
		}
	}
	if settings, err := m.Store.GetSettings(); err == nil && settings.AutoDeleteBackups && settings.AutoDeleteDays > 0 {
		for _, s := range m.olderThan(settings.AutoDeleteDays) {
			add(s)
		}
	}
	return out, nil
}

// SnapshotEdit is a change to a snapshot's pin or note; nil leaves it as it is.
type SnapshotEdit struct {
	Pinned *bool
	Note   *string
}

// MaxNoteLength bounds a note, in characters.
const MaxNoteLength = 500

// EditSnapshot pins, unpins or re-notes one of a game's snapshots and returns
// it as it now is. The note is trimmed; an empty one removes it.
func (m *Manager) EditSnapshot(gameID, snapshotID string, edit SnapshotEdit) (store.Snapshot, error) {
	snap, err := m.Store.GetSnapshot(snapshotID)
	if err != nil {
		return store.Snapshot{}, err
	}
	if snap.GameID != gameID {
		return store.Snapshot{}, fmt.Errorf("snapshot %q does not belong to game %q: %w", snapshotID, gameID, store.ErrNotFound)
	}
	if edit.Note != nil {
		note := strings.TrimSpace(*edit.Note)
		if n := utf8.RuneCountInString(note); n > MaxNoteLength {
			return store.Snapshot{}, fmt.Errorf("%w: a note can be at most %d characters (this one is %d)", ErrInvalidEdit, MaxNoteLength, n)
		}
		if err := m.Store.SetSnapshotNote(snapshotID, note); err != nil {
			return store.Snapshot{}, err
		}
	}
	if edit.Pinned != nil {
		if err := m.Store.SetSnapshotPinned(snapshotID, *edit.Pinned); err != nil {
			return store.Snapshot{}, err
		}
	}
	return m.Store.GetSnapshot(snapshotID)
}

// ErrInvalidEdit is a snapshot edit refused for what it asked for, not for
// anything wrong on this side.
var ErrInvalidEdit = errors.New("invalid snapshot edit")

// DeleteSnapshot removes one snapshot (metadata row + its zip file) for a
// game. Returns the bytes freed.
func (m *Manager) DeleteSnapshot(gameID, snapshotID string) (freed int64, err error) {
	snap, err := m.Store.GetSnapshot(snapshotID)
	if err != nil {
		return 0, err
	}
	if snap.GameID != gameID {
		return 0, fmt.Errorf("snapshot %q does not belong to game %q", snapshotID, gameID)
	}
	if err := m.Store.DeleteSnapshot(snapshotID); err != nil {
		return 0, err
	}
	return m.dropArchives([]store.Snapshot{snap}), nil // best-effort
}

// DeleteBranch removes a branch entirely — every snapshot (metadata + zip)
// and the branch row. Refuses the game's active branch. Returns snapshots
// removed and bytes freed.
func (m *Manager) DeleteBranch(gameID, branch string) (removed int, freed int64) {
	game, err := m.Store.GetGame(gameID)
	if err != nil {
		return 0, 0
	}
	if branch == game.ActiveBranch {
		return 0, 0 // never delete the branch currently in play
	}
	snaps, err := m.Store.ListSnapshots(gameID, branch)
	if err != nil {
		return 0, 0
	}
	var gone []store.Snapshot
	for _, snap := range snaps {
		if err := m.Store.DeleteSnapshot(snap.ID); err != nil {
			continue
		}
		gone = append(gone, snap)
		removed++
	}
	_ = m.Store.DeleteBranchRow(gameID, branch)
	return removed, m.dropArchives(gone)
}

// Restore extracts the given snapshot over the game's save path, taking a
// safety snapshot of the current state first (when there is anything to
// save). The snapshot may live on any branch, matching the JS behavior of
// searching all branches.
func (m *Manager) Restore(gameID, snapshotID string) (store.Snapshot, error) {
	defer m.writing(gameID)()
	if m.PlaceGate != nil {
		defer m.PlaceGate(gameID)()
	}
	game, err := m.Store.GetGame(gameID)
	if err != nil {
		return store.Snapshot{}, err
	}
	snap, err := m.Store.GetSnapshot(snapshotID)
	if err != nil || snap.GameID != gameID {
		return store.Snapshot{}, fmt.Errorf("snapshot %q not found for game %q", snapshotID, gameID)
	}
	keep, err := m.keepFor(game)
	if err != nil {
		return store.Snapshot{}, err
	}

	// The archive whole — rebuilt, if the snapshot shares its files with
	// others (shared.go) — and read back before anything is touched. The
	// restore empties the save folder and then extracts; an archive found
	// damaged part-way through would leave neither the save that was there
	// nor this one.
	progress := m.progressFor(gameID)
	defer m.progressDone(gameID)
	archive, done, err := OpenArchiveProgress(snap.ZipPath, progress)
	if err == nil {
		defer done()
		// Read back whole, and laid out as extraction would lay it out: an
		// archive whose checksums are fine can still hold a file where a
		// folder has to go, found only after the save had been cleared
		// (GitHub #60).
		err = VerifyArchiveProgress(archive, progress)
		if err == nil {
			err = CheckExtractable(archive)
		}
	} else {
		err = damagedArchive(snap.ZipPath, err)
	}
	if err != nil {
		_ = m.Store.SetSnapshotCheck(snap.ID, m.now().UnixMilli(), err.Error())
		return store.Snapshot{}, fmt.Errorf("%w — nothing was changed", err)
	}
	restoreRoots, rootsErr := m.Store.GameRootPaths(gameID)
	if rootsErr != nil {
		restoreRoots = nil
	}
	// The files this restore leaves alone, checked against the archive before
	// the safety copy and before anything is cleared. Not the snapshot's
	// fault, so not recorded against it.
	if err := checkKeptClashes(archive, restoreTargets(game.SavePath, restoreRoots), isFilePath(game.SavePath), keep); err != nil {
		return store.Snapshot{}, fmt.Errorf("%w — nothing was changed", err)
	}

	if err := checkFree(restoreTargets(game.SavePath, restoreRoots), keep); err != nil {
		return store.Snapshot{}, err
	}

	// The safety snapshot below triggers retention pruning, which — when the
	// game is at its snapshot limit and this is the oldest snapshot — would
	// delete this very snapshot's archive before we extract it. Restore from
	// a temporary copy so the content survives that pruning. A rebuilt
	// archive is one already.
	restoreZip := archive
	var safety store.Snapshot
	if m.hasContent(game) {
		if archive == snap.ZipPath {
			if tmp, err := copyToTempZip(archive); err == nil {
				restoreZip = tmp
				defer os.Remove(tmp)
			}
		}
		safetyComment := fmt.Sprintf("Pre-rollback safety restore point (before restoring %s)", snapshotID)
		var err error
		if safety, err = m.CreateBeforeReplacing(gameID, safetyComment); err != nil {
			// A save that cannot be read is what a restore is for: there is
			// nothing of it to keep. Anything else — a full disk, a missing
			// backups folder — would throw away a save this promised to keep.
			if !errors.Is(err, ErrUnreadable) {
				return store.Snapshot{}, fmt.Errorf("the save as it is now could not be kept first, so nothing was changed: %w", err)
			}
			if m.Log != nil {
				m.Log("warn", fmt.Sprintf("restoring %q without a copy of the save as it was: %v", game.Name, err))
			}
		}
	}

	// Undone at the next start if it is cut short (unfinished.go). Not where
	// there is a save that could not be kept: nothing to put back.
	if incoming, err := IncomingOf(restoreZip); err == nil && (safety.ID != "" || !m.hasContent(game)) {
		_, over := m.Changing(gameID, safety.ID, snapshotID, incoming)
		defer over()
	}
	unplaced, err := UnzipRootsProgress(restoreZip, game.SavePath, restoreRoots, keep, progress)
	for _, name := range unplaced {
		// Named but not placed: the snapshot holds files for a location this
		// device has no folder for. Saying so is the only honest option —
		// putting them anywhere else would scatter them across the save.
		if m.Log != nil {
			m.Log("warn", fmt.Sprintf("snapshot %s holds files for the %q save location, which this device has no folder for — they were left out of the restore", snapshotID, name))
		}
	}
	if errors.Is(err, ErrOpenElsewhere) {
		return store.Snapshot{}, err
	}
	if err != nil {
		// Checked above, so this is the disk refusing part-way. The folder is
		// not left half-extracted with only an error to explain it: the save
		// that was there goes back.
		return store.Snapshot{}, fmt.Errorf("restore snapshot %s: %w%s", snapshotID, err,
			m.putBack(safety, game.SavePath, restoreRoots, keep))
	}

	// The registry half, after the files. The capture arrived as a file in the
	// game's registry location — unzipping put it back on disk, and this reads
	// it and writes the values into the registry itself. Restoring the file
	// alone would leave the game reading whatever the registry still held.
	//
	// Warnings, not failure: the files are already back, and a save restored
	// without its registry half is worth more than an error that leaves the
	// caller unsure whether anything happened at all.
	if dir := restoreRoots[winreg.LocationName]; dir != "" {
		for _, w := range RestoreRegistryCapture(game.Name, dir) {
			if m.Log != nil {
				m.Log("warn", w)
			}
		}
	}
	if m.OnRestored != nil {
		m.OnRestored(snap)
	}
	return snap, nil
}

// putBack restores the safety snapshot taken just before a restore or branch
// switch that then failed part-way, and says how that went, as a clause to
// end the caller's error with.
func (m *Manager) putBack(safety store.Snapshot, savePath string, roots map[string]string, keep Keep) string {
	if safety.ID == "" {
		return " (there was no save here to put back)"
	}
	archive, done, err := OpenArchive(safety.ZipPath)
	if err == nil {
		defer done()
		if _, err = UnzipRoots(archive, savePath, roots, keep); err != nil {
			// Emptying the folder is what failed, then: what is missing goes back.
			if keep, keepErr := guardKeep(keep); keepErr == nil && fillMissing(archive, savePath, roots, keep) == nil {
				err = nil
			}
		}
	}
	if err != nil {
		return fmt.Sprintf("; putting the save that was there back failed too (%v) — it is kept in snapshot %s", err, safety.ID)
	}
	return fmt.Sprintf("; the save that was there has been put back (also kept in snapshot %s)", safety.ID)
}

// copyToTempZip duplicates a snapshot archive to a temp file so a restore
// can read it even if retention deletes the original mid-operation.
func copyToTempZip(src string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	tmp, err := os.CreateTemp("", "opensave-restore-*.zip")
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// CreateBranch adds a branch to a game and returns its cleaned name.
//
// copyCurrentSave starts it from the save as it stands, by snapshotting that
// state onto the new branch. False starts it with nothing, so switching to it
// clears the save folder — a deliberate fresh run, not a surprise.
func (m *Manager) CreateBranch(gameID, branchName string, copyCurrentSave bool) (string, error) {
	if _, err := m.Store.GetGame(gameID); err != nil {
		return "", err
	}
	// Words stay apart: "before boss" became "beforeboss".
	clean := CleanBranchName(strings.Join(strings.Fields(branchName), "-"))
	if clean == "" {
		return "", errors.New("invalid branch name")
	}
	existing, err := m.Store.ListBranches(gameID)
	if err != nil {
		return "", err
	}
	for _, b := range existing {
		if b == clean {
			return "", fmt.Errorf("branch %q already exists", clean)
		}
	}
	if err := m.Store.CreateBranch(gameID, clean); err != nil {
		return "", err
	}

	// copyCurrentSave decides what the branch starts from, and it has to be
	// decided here rather than at switch time: a branch's state IS its
	// snapshots, so "copy" means seeding one now, and "empty" means genuinely
	// having none.
	//
	// Left implicit, this was the sharpest edge in the feature. A new branch
	// had no snapshots, switching to it cleared the save folder and found
	// nothing to restore, and every save file vanished with no warning —
	// reported, reasonably, as branches being broken.
	if copyCurrentSave && savePathHasContent(gameOf(m, gameID).SavePath) {
		comment := fmt.Sprintf("Branch %q created from %q", clean, gameOf(m, gameID).ActiveBranch)
		if _, err := m.createOnBranch(gameID, clean, comment, true, false); err != nil {
			// The branch exists but has nothing in it, which is the state that
			// loses saves on the first switch. Undo it rather than leave that
			// trap set.
			_, _ = m.DeleteBranch(gameID, clean)
			return "", fmt.Errorf("copy the current save onto the new branch: %w", err)
		}
	}
	return clean, nil
}

// staleStagingAge is how long an archive must have sat unchanged under a
// staging name before RemoveStaleStaging takes it for abandoned. One being
// written changes as it grows; an hour is far past any pause in that.
const staleStagingAge = time.Hour

// RemoveStaleStaging deletes archives left under a staging name — a snapshot
// (.staging-*.zip) or a backup import (.import-*.tmp) that a process ended
// part-way through, before it was named and recorded. They are no snapshot,
// nothing lists them, and nothing else ever removes them. Reports how many it
// deleted.
func (m *Manager) RemoveStaleStaging() int {
	settings, err := m.Store.GetSettings()
	if err != nil || settings.BackupsDir == "" {
		return 0
	}
	removed := 0
	for _, pattern := range []string{".staging-*.zip", ".import-*.tmp"} {
		matches, _ := filepath.Glob(filepath.Join(settings.BackupsDir, "*", "*", pattern))
		for _, path := range matches {
			info, err := os.Lstat(path)
			if err != nil || !info.Mode().IsRegular() || time.Since(info.ModTime()) < staleStagingAge {
				continue
			}
			if os.Remove(path) == nil {
				removed++
			}
		}
	}
	return removed
}

// writing holds WriteGate for a game, when there is one, and counts the
// restore or branch switch it guards in inFlight: shutdown waits for it as
// for a snapshot being written. One cut off part-way leaves the save folder
// half restored.
func (m *Manager) writing(gameID string) (done func()) {
	m.inFlight.Add()
	if m.WriteGate == nil {
		return m.inFlight.Done
	}
	release := m.WriteGate(gameID)
	return func() {
		release()
		m.inFlight.Done()
	}
}

// gameOf is a small helper for the places that need a game's fields and have
// already established it exists.
func gameOf(m *Manager, gameID string) store.Game {
	g, _ := m.Store.GetGame(gameID)
	return g
}

// SwitchBranch moves a game to another branch: auto-snapshot the current
// save state onto the outgoing branch, clear the save location, flip the
// active branch pointer, then restore the target branch's latest snapshot
// (if it has one — switching to a fresh branch leaves the save cleared).
func (m *Manager) SwitchBranch(gameID, targetBranch string) error {
	defer m.writing(gameID)()
	game, err := m.Store.GetGame(gameID)
	if err != nil {
		return err
	}
	if game.ActiveBranch == targetBranch {
		return nil
	}
	keep, err := m.keepFor(game)
	if err != nil {
		return err
	}

	branches, err := m.Store.ListBranches(gameID)
	if err != nil {
		return err
	}
	found := false
	for _, b := range branches {
		if b == targetBranch {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("branch %q does not exist", targetBranch)
	}

	// The snapshot being switched to, checked before anything is touched. One
	// missing, damaged or impossible to lay out on disk used to be found only
	// after the save folder had been emptied, and the switch then reported
	// success over an empty folder (GitHub #59, #60). A branch with no
	// snapshots is one deliberately started empty (see CreateBranch): there is
	// nothing to restore, and the cleared folder is the point.
	latest, some, err := m.SaveOf(gameID, targetBranch, nil)
	if err != nil {
		return err
	}
	incoming := ""
	if some {
		archive, done, openErr := OpenArchive(latest.ZipPath)
		if openErr == nil {
			defer done()
			openErr = checkRestorable(archive)
		} else {
			openErr = damagedArchive(latest.ZipPath, openErr)
		}
		if openErr != nil {
			_ = m.Store.SetSnapshotCheck(latest.ID, m.now().UnixMilli(), openErr.Error())
			return fmt.Errorf("cannot switch to branch %q, its latest snapshot is unusable: %w — nothing was changed", targetBranch, openErr)
		}
		// The files the switch leaves alone, against the incoming archive,
		// before the backup, the clearing and the branch move below.
		roots, rootsErr := m.Store.GameRootPaths(gameID)
		if rootsErr != nil {
			return fmt.Errorf("read the game's save locations: %w", rootsErr)
		}
		if err := checkKeptClashes(archive, restoreTargets(game.SavePath, roots), isFilePath(game.SavePath), keep); err != nil {
			return fmt.Errorf("cannot switch to branch %q: %w — nothing was changed", targetBranch, err)
		}
		incoming = archive
	}

	// Every one of the game's folders is emptied below. What cannot be removed
	// from them is found now.
	switchPaths, pathsErr := m.Store.GameRootPaths(gameID)
	if pathsErr != nil {
		return fmt.Errorf("read the game's save locations: %w", pathsErr)
	}
	if err := checkFree(restoreTargets(game.SavePath, switchPaths), keep); err != nil {
		return err
	}

	// Back the outgoing state up before anything is cleared — and refuse to
	// continue if that fails.
	//
	// This used to log the failure and carry on, which meant the one case
	// where the backup mattered most was the one where it was skipped: a full
	// disk, a locked file, a database error, and the save folder was emptied
	// anyway with nothing to go back to. A switch that cannot be undone is not
	// a switch worth making automatically.
	var backup store.Snapshot
	if m.hasContent(game) {
		comment := fmt.Sprintf(leavingPrefix+"%q", targetBranch)
		if backup, err = m.CreateBeforeReplacing(gameID, comment); err != nil {
			return fmt.Errorf("could not back up the current save before switching, so nothing was changed: %w", err)
		}
	}

	// Every one of the game's folders, not just the main save. A branch
	// deliberately started empty is meant to be empty: leaving the settings
	// and mods folders as the previous branch left them makes a "fresh run"
	// that quietly is not one, and nothing on screen would say so. Switching
	// to a branch that HAS a snapshot re-clears each location on the way in
	// anyway, so this only ever adds correctness. The files this device's
	// rules exclude from syncing stay, as in every restore (Keep).
	bringing := Incoming{}
	if incoming != "" {
		if bringing, err = IncomingOf(incoming); err != nil {
			return fmt.Errorf("cannot switch to branch %q: %w — nothing was changed", targetBranch, err)
		}
	}
	_, over := m.Changing(gameID, backup.ID, latest.ID, bringing) // unfinished.go
	defer over()
	if err := clearSavePathGuarded(game.SavePath, keepIn(keep, "")); err != nil {
		return fmt.Errorf("clear save path: %w%s", err, m.putBack(backup, game.SavePath, switchPaths, keep))
	}
	for name, path := range switchPaths {
		if err := clearSavePathGuarded(path, keepIn(keep, name)); err != nil {
			return fmt.Errorf("clear the %q save location: %w%s", name, err, m.putBack(backup, game.SavePath, switchPaths, keep))
		}
	}

	if err := m.Store.SwitchActiveBranch(gameID, targetBranch); err != nil {
		return err
	}

	if incoming != "" {
		switchRoots, rootsErr := m.Store.GameRootPaths(gameID)
		if rootsErr != nil {
			switchRoots = nil
		}
		if _, err := UnzipRoots(incoming, game.SavePath, switchRoots, keep); err != nil {
			// Checked above, so this is the disk refusing part-way. The switch
			// does not stand over a half-extracted folder, as it used to: the
			// save that was there goes back, and so does the branch.
			back := m.putBack(backup, game.SavePath, switchRoots, keep)
			if swErr := m.Store.SwitchActiveBranch(gameID, game.ActiveBranch); swErr != nil {
				back += fmt.Sprintf("; the active branch could not be set back to %q: %v", game.ActiveBranch, swErr)
			}
			return fmt.Errorf("switching to branch %q failed while restoring its latest snapshot: %w%s", targetBranch, err, back)
		}
		// The registry half comes with the files. Restoring one without the
		// other pairs this branch's files with the registry state of the branch
		// being left — a save the game never had, and one nothing in the
		// listing would show as wrong.
		if dir := switchRoots[winreg.LocationName]; dir != "" {
			for _, w := range RestoreRegistryCapture(game.Name, dir) {
				if m.Log != nil {
					m.Log("warn", w)
				}
			}
		}
	}
	return nil
}

// LatestSnapshot returns the most recent snapshot on a branch (or the
// game's active branch if branchName is empty), or ErrNotFound.
func (m *Manager) LatestSnapshot(gameID, branchName string) (store.Snapshot, error) {
	if branchName == "" {
		game, err := m.Store.GetGame(gameID)
		if err != nil {
			return store.Snapshot{}, err
		}
		branchName = game.ActiveBranch
	}
	snaps, err := m.Store.ListSnapshots(gameID, branchName)
	if err != nil {
		return store.Snapshot{}, err
	}
	if len(snaps) == 0 {
		return store.Snapshot{}, store.ErrNotFound
	}
	return snaps[0], nil
}

// ensureSavePathExists mirrors the JS pre-snapshot bootstrapping: if the
// save path is missing, create it — as a parent dir for file-like paths
// (has an extension), or as the directory itself.
func ensureSavePathExists(savePath string) error {
	if _, err := os.Stat(savePath); err == nil {
		return nil
	}
	if ext := filepath.Ext(savePath); len(ext) > 1 {
		return os.MkdirAll(filepath.Dir(savePath), 0o777)
	}
	return os.MkdirAll(savePath, 0o777)
}

// hasContent reports whether any of a game's save folders holds something.
//
// A game whose main save is empty may still have a settings or mods folder
// full of work, and a restore or a branch switch clears those too. Backing up
// only when the main folder has something in it would skip the backup in
// exactly the case where it is the only copy.
func (m *Manager) hasContent(game store.Game) bool {
	if savePathHasContent(game.SavePath) {
		return true
	}
	paths, _ := m.Store.GameRootPaths(game.ID)
	for _, p := range paths {
		if savePathHasContent(p) {
			return true
		}
	}
	return false
}

// savePathHasContent reports whether there is anything at the save path
// worth safety-snapshotting: an existing file, or a non-empty directory.
func savePathHasContent(savePath string) bool {
	info, err := os.Stat(savePath)
	if err != nil {
		return false
	}
	if !info.IsDir() {
		return true
	}
	entries, err := os.ReadDir(savePath)
	return err == nil && len(entries) > 0
}

// clearSavePath is the most destructive thing in the app: it empties a folder
// outright. Everything that restores state calls it first — rollback, restoring
// one snapshot, switching branches — because a restore has to put the save back
// as it was rather than merge into whatever is there.
//
// So it refuses a path that is not a save folder. delta.DangerousSyncRoot names
// the profile and system roots, and its comment records why it exists: a game
// really did end up tracked at a profile root in the wild.
//
// The guard was only ever wired into BuildManifest, which is the READING side.
// That produces the worst possible arrangement: a mis-tracked game fails to
// sync, and the user's natural response to "sync is broken" is to roll back or
// switch branches — the one action that would empty their profile. The check
// belongs here most of all, where the deletion happens.
//
// Refusing rather than skipping. A restore that quietly declined to clear
// would unzip a snapshot on top of whatever was already there and call it
// restored, which is a different kind of wrong.
func clearSavePathGuarded(savePath string, keep func(rel string) bool) error {
	if reason := delta.DangerousSyncRoot(savePath); reason != "" {
		return fmt.Errorf(
			"refusing to empty %q before restoring: %s. This game's save path is not a save "+
				"folder — correct it in the game's configuration, and nothing here is touched",
			savePath, reason)
	}
	return clearSavePath(savePath, keep)
}

// clearSavePath removes a single save file, or empties a save directory of
// everything keep does not name, while keeping the directory itself. A save
// that is one file is the save, and is never kept.
func clearSavePath(savePath string, keep func(rel string) bool) error {
	if keep == nil {
		return errNoKeep
	}
	// Whatever this removes, no cached hash under it is true afterwards.
	defer delta.InvalidateRoot(savePath)

	info, err := os.Stat(savePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		markRemovedTree(savePath)
		return os.Remove(savePath)
	}
	_, err = clearDir(savePath, "", keep)
	return err
}

// restoreTargets is every folder a restore of a game can write into, by
// location: "" for the main save, then each extra location.
func restoreTargets(savePath string, roots map[string]string) map[string]string {
	targets := map[string]string{"": savePath}
	for name, path := range roots {
		targets[name] = path
	}
	return targets
}

// isFilePath reports whether a save path is an existing file rather than a
// folder.
func isFilePath(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// recordDeletionsSince compares what this snapshot captured against the
// previous one and writes down the paths that vanished.
//
// Nothing here may fail a snapshot: the archive is already on disk and the row
// already written, so a bookkeeping problem must not turn a good backup into an
// error. A missing record only means a deletion falls back to the old
// lineage-based inference, which is where it was before.
func (m *Manager) recordDeletionsSince(gameID, branch, snapshotID string, captured []store.CapturedFile) {
	snaps, err := m.Store.ListSnapshots(gameID, branch)
	if err != nil {
		return
	}
	// Newest first, so the previous snapshot is the first that is not this one.
	var previousID string
	var previousMs int64
	for _, s := range snaps {
		if s.ID != snapshotID {
			previousID = s.ID
			if at, err := time.Parse(time.RFC3339Nano, s.Timestamp); err == nil {
				previousMs = at.UnixMilli()
			}
			break
		}
	}
	if previousID == "" {
		return // first snapshot of this branch: nothing existed before it
	}
	before, err := m.Store.SnapshotFiles(previousID)
	if err != nil || len(before) == 0 {
		return
	}

	type key struct{ root, path string }
	now := make(map[key]struct{}, len(captured))
	for _, f := range captured {
		now[key{f.Root, f.Path}] = struct{}{}
	}

	// Of a location given another folder since, the previous snapshot holds
	// what the old one did. What the new one lacks was never in it, and
	// recorded as deleted it would be deleted on the other devices.
	since := m.Store.FoldersSince(gameID)

	var gone []store.DeletedFile
	for _, f := range before {
		if previousMs > 0 && previousMs <= since[f.Root] {
			continue
		}
		if _, still := now[key{f.Root, f.Path}]; still {
			continue
		}
		gone = append(gone, store.DeletedFile{
			Root: f.Root, Path: f.Path, Hash: f.Hash,
		})
	}
	if len(gone) > 0 {
		if err := m.Store.RecordDeletedFiles(gameID, gone); err != nil && m.Log != nil {
			m.Log("warn", fmt.Sprintf(
				"could not record %d deletion(s) in %s; they will fall back to being "+
					"inferred, which is what lets a deleted save come back: %v",
				len(gone), gameID, err))
		}
	}

	// A file that is present again must stop being remembered as deleted, or a
	// later sync would remove the peer's copy of something this device now has.
	//
	// Done by reading the records once per root and clearing only the paths
	// that actually have one. Calling the store for every captured file would
	// mean hundreds of statements on a large save to delete rows that almost
	// never exist.
	roots := map[string]struct{}{}
	for _, f := range captured {
		roots[f.Root] = struct{}{}
	}
	for root := range roots {
		records, err := m.Store.DeletedFiles(gameID, root)
		if err != nil || len(records) == 0 {
			continue
		}
		var back []string
		for _, f := range captured {
			if f.Root != root {
				continue
			}
			if _, remembered := records[f.Path]; remembered {
				back = append(back, f.Path)
			}
		}
		_ = m.Store.ClearDeletedFiles(gameID, root, back)
	}
}

// ArchiveFileCount is the number of files (not folders) a snapshot archive
// holds.
func ArchiveFileCount(zipPath string) (int, error) {
	entries, err := ArchiveEntries(zipPath)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir {
			n++
		}
	}
	return n, nil
}
