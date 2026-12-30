package syncengine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// Holding back a save that was emptied.
//
// A folder whose every save file went at once — an uninstaller, a game
// resetting its saves, someone clearing the wrong folder — reads to a sync
// as "every file deleted", and a sync passes deletions on: the other devices
// would delete their copies too, and the save would be gone everywhere at
// once. So a game with a save location that is empty here, which held files
// before, is held back: this device starts no sync of it (SyncGame answers
// ErrHeld) and gives no other device its manifest (the serving side answers
// HeldMessage, and the asking side skips it as peer_holding). Nothing is
// deleted anywhere until someone says what was meant, in the app or with
// `opensave emptied`:
//
//   - "Delete them there too" (ConfirmHold): the game syncs as it is; the
//     other devices delete their copies, keeping a snapshot first as they
//     always do.
//   - "Put them back" (PutBack): the newest snapshot with the files is
//     restored here, and anything it lacks is fetched from the other devices.
//     Until every file is here the other devices still see nothing of this
//     one: they judge deletions by their own record of what the two had in
//     common, which nothing here can change, and a folder still missing a
//     file would read to them as that file deleted.
//
// What the location "held before" is the files the other devices are
// recorded as having in common with this one, together with the files in
// this device's newest snapshot that has any — from a snapshot taken since
// the location has had the folder it has now (lastSavedFiles). Not the first
// alone: that
// record lags — a file pushed to another device joins it only once that
// device has said it has the file — while the other device's own record,
// which is what it acts on, already has it. The snapshot is there before the
// deletion happens, so it is also there before any sync can see the empty
// folder, however quickly one comes.
//
// A hold lets go by itself when every file it covers is back — restored from
// the Recycle Bin, say — since nothing would be deleted any more. Not merely
// when the folder has something in it again: a game that wiped its saves and
// started a new one still has a question waiting about the old ones.
//
// Only an empty location counts. A few files deleted at once is how a game
// tidies up after itself; all of them is not.

// HeldMessage is what this device says to a manifest request for a game it
// is holding back. Shared by the serving side (internal/p2p) and isHeld here,
// as AwaitingFolderMessage is, and free of "not found" for the same reason.
const HeldMessage = "This device is holding this game back: its save files were all deleted there, and it is waiting to be told whether that was meant"

// ErrHeld is SyncGame declining to sync a game that is held back.
var ErrHeld = errors.New("its save files were all deleted here; it is not synced until you say whether that was meant")

// ErrNoHold is an answer to a question nobody asked: the game is not held.
var ErrNoHold = errors.New("that game is not held back")

func isHeld(err error) bool {
	return err != nil && strings.Contains(err.Error(), HeldMessage)
}

// puttingBackWith reports whether what this device has on record as shared with
// the peer is to stay as it is, because the save was emptied here: held back, or
// put back and not synced with that device since. "Put them back" takes the
// files it lacks out of that record, so that they are fetched.
func (e *Engine) puttingBackWith(gameID, peerID string) bool {
	_, held, err := e.Store.GetDeletionHold(gameID)
	return err != nil || held || e.Store.WithheldPutBack(gameID, peerID)
}

// emptiness is what a look at a game's save found.
type emptiness struct {
	// held is, for each save location that holds no files here, what it held
	// before; locations that hold files, or held none before, are absent.
	held map[string][]string
	// present is what each location holds here, and presentDirs its folders,
	// by location ("" is the main folder).
	present, presentDirs map[string]map[string]struct{}
}

// back says whether every file of a hold's is here again.
func (x emptiness) back(held map[string][]string) bool {
	for name, files := range held {
		for _, f := range files {
			if delta.NeverSynced(f) {
				// Recorded by a build that still counted it; never part of
				// the save, so not something that has to come back.
				continue
			}
			if _, ok := x.present[name][f]; !ok {
				return false
			}
		}
	}
	return true
}

// givenBack says whether, for every location of a hold's that still lacks files
// here, a device that has the location was synced with since they were asked for.
func (e *Engine) givenBack(gameID string, x emptiness, held map[string][]string) bool {
	for name, files := range held {
		if !x.back(map[string][]string{name: files}) && !e.Store.PutBackGiven(gameID, name) {
			return false
		}
	}
	return true
}

// emptiedLocations looks at a game's save for what a hold is about.
// Excluded files do not count on either side. A location that cannot be read
// — a folder not there at all — is not empty; it is missing, which the daemon
// deals with separately. A game that has never synced with another device has
// nothing to hold back from.
func (e *Engine) emptiedLocations(game store.Game) (x emptiness, err error) {
	x.held = map[string][]string{}
	extra, err := e.Store.GameRootPaths(game.ID)
	if err != nil {
		extra = nil
	}
	m, failures, err := delta.BuildMultiManifest(game.SavePath, extra)
	if err != nil {
		return x, err
	}
	rules := e.rulesFor(game.ID)
	m = filterManifest(m, rules)
	x.present = map[string]map[string]struct{}{delta.PrimaryRoot: keysOf(m.Files)}
	x.presentDirs = map[string]map[string]struct{}{delta.PrimaryRoot: setOf(m.Dirs)}
	for name, root := range m.Extra {
		x.present[name] = keysOf(root.Files)
		x.presentDirs[name] = setOf(root.Dirs)
	}

	empty := false
	for name, files := range x.present {
		if len(files) == 0 && failures[name] == nil {
			empty = true
		}
	}
	if !empty || !e.Store.HasSyncState(game.ID) {
		return x, nil // the usual case, answered without reading anything more
	}

	last := e.lastSavedFiles(game)
	before, err := e.Store.SharedFilesOf(game.ID, last)
	if err != nil {
		return x, err
	}
	for name, files := range last {
		if before[name] == nil {
			before[name] = map[string]struct{}{}
		}
		for f := range files {
			before[name][f] = struct{}{}
		}
	}
	for name, had := range before {
		had = filterLineage(had, rules)
		here, known := x.present[name]
		if len(had) == 0 || !known || len(here) > 0 || failures[name] != nil {
			continue
		}
		list := make([]string, 0, len(had))
		for f := range had {
			list = append(list, f)
		}
		sort.Strings(list)
		x.held[name] = list
	}
	return x, nil
}

// lastSavedFiles is what the last snapshot of the game's save with any files
// held, by save location: what its save was just before it was emptied. Not
// the newest by date, which right after a sync is the copy kept of the save it
// replaced (snapshot.SaveOf): files only that one had were waited for after
// "put them back", from devices that had none of them.
//
// A location's files count only from a snapshot taken since it has had the
// folder it has now. An older one's came from somewhere else — another
// folder, or another machine whose backup was restored here, which leaves out
// the files of any location this machine had no folder for yet. Counted, they
// made a location just given its folder, empty until the files arrived, read
// as emptied, and the game was held back instead of fetching them.
func (e *Engine) lastSavedFiles(game store.Game) map[string]map[string]struct{} {
	mappedSince := e.Store.FoldersSince(game.ID) // nil: every snapshot counts, as it did before this was recorded
	var out map[string]map[string]struct{}
	_, _, _ = e.Snapshots.SaveOf(game.ID, game.ActiveBranch, func(s store.Snapshot) bool {
		taken, known := snapshotTakenMs(s)
		out = map[string]map[string]struct{}{}
		add := func(root, path string) {
			if path == "" || strings.HasSuffix(path, "/") || dotted(path) {
				return
			}
			if known && taken < mappedSince[root] {
				return
			}
			if out[root] == nil {
				out[root] = map[string]struct{}{}
			}
			out[root][path] = struct{}{}
		}
		if files, err := e.Store.SnapshotFiles(s.ID); err == nil && len(files) > 0 {
			for _, f := range files {
				add(f.Root, f.Path)
			}
		} else if entries, err := snapshot.ArchiveEntries(s.ZipPath); err == nil {
			// Taken before snapshots recorded their files.
			for _, en := range entries {
				root, _ := snapshot.RootOfArchiveEntry(en.Name)
				add(root, snapshot.ArchiveEntryRelPath(en.Name))
			}
		}
		return len(out) > 0
	})
	return out
}

// snapshotTakenMs is when a snapshot was taken, from its timestamp or, failing
// that, its id (snap_<ms>). Not known means it counts for every location.
func snapshotTakenMs(s store.Snapshot) (int64, bool) {
	if t, err := time.Parse(time.RFC3339Nano, s.Timestamp); err == nil {
		return t.UnixMilli(), true
	}
	if ms, err := strconv.ParseInt(strings.TrimPrefix(s.ID, "snap_"), 10, 64); err == nil && strings.HasPrefix(s.ID, "snap_") {
		return ms, true
	}
	return 0, false
}

// dotted says whether a path is inside a dot-folder or is a dot-file, which
// a manifest leaves out.
func dotted(path string) bool {
	for _, seg := range strings.Split(path, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

func setOf(list []string) map[string]struct{} {
	out := make(map[string]struct{}, len(list))
	for _, v := range list {
		out[v] = struct{}{}
	}
	return out
}

func keysOf[V any](m map[string]V) map[string]struct{} {
	out := make(map[string]struct{}, len(m))
	for k := range m {
		out[k] = struct{}{}
	}
	return out
}

// CheckHold says whether a game is held back now, noticing a new hold and
// letting go of one that no longer applies. serving is true when another
// device is asking for this game's manifest, false when this device is about
// to start a sync of it — the two differ once the answer was "put them
// back", while the files are still being fetched.
func (e *Engine) CheckHold(gameID string, serving bool) (held bool, err error) {
	// Whether the folder was emptied here is judged only while no sync is
	// writing it (settle.go). A sync that follows the other device onto a new
	// branch empties the folder before it fills it again; looked at in
	// between, that read as every file deleted on this device, and the game
	// was held back over a switch. Not waited for: this runs on every change
	// the watcher sees, and the sync's own writes bring it round again.
	//
	// Before holdMu, in the order every path keeps: a sync holding its write
	// takes holdMu (noteEmptiedByPeer).
	readDone, settled := e.TryReading(gameID)
	defer readDone()
	return e.checkHold(gameID, serving, settled)
}

// holdSettleWait bounds how long a sync waits for a write in progress here to
// end before judging whether the folder was emptied.
const holdSettleWait = 30 * time.Second

// checkHoldSettled is CheckHold for a sync this device is about to start. A
// write in progress here — an automatic snapshot of the change that emptied
// the folder, another sync — is waited out, and the folder judged as it then
// stands.
//
// CheckHold decides nothing while anything is writing, and for a sync that
// answer was "not held": the sync went on, waited for the write itself, read
// the folder empty, and sent every file's deletion to the other device — the
// one thing the hold exists to stop. Windows CI: in
// TestEmptiedFolder_PutBackRestoresThem the other device lost every file while
// the save was held back.
// A write that does not end in time is ErrSettling: the sync does not run on
// a folder nobody could judge, and is tried again later.
func (e *Engine) checkHoldSettled(ctx context.Context, gameID string) (held bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, holdSettleWait)
	defer cancel()
	readDone, err := e.Reading(ctx, gameID)
	if err != nil {
		return false, err
	}
	defer readDone()
	return e.checkHold(gameID, false, true)
}

// checkHold is CheckHold's judgement, for a caller that has taken the read
// side of the gate (settled) or tried to and could not.
func (e *Engine) checkHold(gameID string, serving, settled bool) (held bool, err error) {
	e.holdMu.Lock()
	defer e.holdMu.Unlock()
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return false, err
	}
	hold, has, err := e.Store.GetDeletionHold(gameID)
	if err != nil {
		return false, err
	}
	if !settled {
		// A hold already waiting keeps waiting; nothing new is decided.
		return has && hold.State != store.HoldConfirmed && (serving || hold.State == store.HoldAsking), nil
	}
	x, err := e.emptiedLocations(game)
	if err != nil {
		// Cannot tell: a hold already waiting keeps waiting; otherwise this
		// is left to the sync, which fails on the same unreadable folder.
		return has && hold.State != store.HoldConfirmed && (serving || hold.State == store.HoldAsking), nil
	}

	switch {
	case has && hold.State == store.HoldConfirmed:
		// The deletion was meant. Once there are files again the next
		// emptying is a new question.
		if len(x.held) == 0 {
			_ = e.Store.ClearDeletionHold(gameID)
		}
		return false, nil

	case has:
		if x.back(hold.Files()) {
			_ = e.Store.ClearDeletionHold(gameID)
			if hold.State == store.HoldAsking {
				e.Log("success", fmt.Sprintf("every save file of %q is back, so nothing is held back any more", game.Name))
			} else {
				e.Log("success", fmt.Sprintf("every save file of %q is back; syncing it with your other devices again", game.Name))
			}
			e.holdChanged(gameID)
			return false, nil
		}
		if hold.State == store.HoldFetching && len(x.held) == 0 && e.givenBack(gameID, x, hold.Files()) {
			// Another device has given what it has of them. The rest can come
			// from the others, if any, and each of those is still shown nothing
			// until it has been synced with (store/put_back.go).
			_ = e.Store.ClearDeletionHold(gameID)
			e.Log("info", fmt.Sprintf("%q is put back as far as the devices synced with have its files; syncing it as usual again", game.Name))
			e.holdChanged(gameID)
			return false, nil
		}
		return serving || hold.State == store.HoldAsking, nil

	case len(x.held) > 0:
		if err := e.Store.SetDeletionHold(gameID, store.HoldAsking, time.Now().UnixMilli(), x.held); err != nil {
			return false, err
		}
		names := make([]string, 0, len(x.held))
		for name := range x.held {
			names = append(names, name)
		}
		sort.Strings(names)
		e.Log("warn", fmt.Sprintf("every save file of %q was deleted on this device (%s) — it is not synced until you say whether that was meant, "+
			"so your other devices keep their copies meanwhile", game.Name, describeLocations(names)))
		files := 0
		for _, f := range x.held {
			files += len(f)
		}
		event := store.ActivityEvent{GameID: gameID, Kind: store.ActivityEmptied, Files: files}
		if len(names) == 1 {
			event.Detail = locationDetail(names[0])
		}
		e.RecordActivity(event)
		e.holdChanged(gameID)
		return true, nil
	}
	return false, nil
}

// ConfirmHold records the answer "delete them on the other devices too".
func (e *Engine) ConfirmHold(gameID string) error {
	e.holdMu.Lock()
	defer e.holdMu.Unlock()
	hold, has, err := e.Store.GetDeletionHold(gameID)
	if err != nil {
		return err
	}
	if !has || hold.State != store.HoldAsking {
		return ErrNoHold
	}
	if err := e.Store.SetDeletionHoldState(gameID, store.HoldConfirmed); err != nil {
		return err
	}
	e.holdChanged(gameID)
	return nil
}

// PutBack records the answer "put them back", after the newest snapshot with
// the files has been restored here, if there was one. Whatever that did not
// bring back is still on the other devices, and still recorded here as shared
// and as deleted — which is what a sync from this side reads as "delete it
// there". For those files both records go, so the other device's copy reads
// as one this device has not got, and the next sync fetches it. Until they
// are all here, or one of the devices has given what it has of them, the other
// devices are still shown nothing (see CheckHold); after that, each of them
// until it has been synced with. A file can be on none of them, and waited for,
// it kept every later change made here from the others for good.
// Returns how many files are to be fetched.
func (e *Engine) PutBack(gameID string) (fetching int, err error) {
	// What is still missing is read from a save no sync is writing
	// (settle.go), taken before holdMu as CheckHold explains.
	ctx, cancel := context.WithTimeout(context.Background(), ServeSettleWait)
	readDone, err := e.Reading(ctx, gameID)
	cancel()
	if err != nil {
		return 0, fmt.Errorf("a sync of this game is still writing it; try again in a moment")
	}
	defer readDone()
	e.holdMu.Lock()
	defer e.holdMu.Unlock()
	hold, has, err := e.Store.GetDeletionHold(gameID)
	if err != nil {
		return 0, err
	}
	if !has || hold.State != store.HoldAsking {
		return 0, ErrNoHold
	}
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return 0, err
	}
	x, err := e.emptiedLocations(game)
	if err != nil {
		return 0, err
	}
	for root, files := range hold.Files() {
		var missing []string
		_ = e.Store.ClearDeletedFiles(gameID, root, files)
		for _, f := range files {
			if _, ok := x.present[root][f]; !ok {
				missing = append(missing, f)
			}
		}
		fetching += len(missing)
		if len(missing) > 0 {
			if err := e.Store.AwaitPutBack(gameID, root); err != nil {
				return 0, err
			}
		}
		if err := e.Store.ForgetSharedPaths(gameID, root, missing, x.presentDirs[root]); err != nil {
			return 0, err
		}
	}
	if fetching == 0 {
		err = e.Store.ClearDeletionHold(gameID)
	} else {
		err = e.Store.SetDeletionHoldState(gameID, store.HoldFetching)
	}
	if err != nil {
		return 0, err
	}
	e.holdChanged(gameID)
	return fetching, nil
}

// noteEmptiedByPeer runs after this device deleted files because another
// device did. If that left a location empty, the deletion was decided over
// there — by someone who confirmed it, or on a device that predates holding
// back — and this device must not ask again and hold up the devices that have
// not heard yet. started is when the deletion began: a hold noticed since
// (the watcher seeing the files go) was noticing this.
func (e *Engine) noteEmptiedByPeer(gameID string, started time.Time) {
	e.holdMu.Lock()
	defer e.holdMu.Unlock()
	hold, has, err := e.Store.GetDeletionHold(gameID)
	if err != nil || (has && hold.State != store.HoldConfirmed && hold.SinceMs < started.UnixMilli()) {
		return // a question asked before, about this device's own deletion
	}
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return
	}
	x, err := e.emptiedLocations(game)
	if err != nil || len(x.held) == 0 {
		return
	}
	_ = e.Store.SetDeletionHold(gameID, store.HoldConfirmed, time.Now().UnixMilli(), x.held)
	if has && hold.State != store.HoldConfirmed {
		e.holdChanged(gameID)
	}
}

// emptiedUnconfirmed is the other half of holding back, on the device that
// would do the deleting: a peer's save location that is empty, where this
// sync would delete files here, and that the peer has not said was emptied on
// purpose. The emptied device holds itself back when it knows what the
// location held; this catches the moment it cannot know yet — a file written
// and the folder emptied before a snapshot or the record of what the two
// share had caught up with it — and a device from before holding back
// existed, which sends every empty folder as it is.
func emptiedUnconfirmed(remoteFiles map[string]delta.FileEntry, d Decision, confirmed bool) bool {
	return len(remoteFiles) == 0 && len(d.FilesToDeleteLocally) > 0 && !confirmed
}

// handOverEmptying sends a confirmed emptying on as one step. The ordinary
// way a deletion leaves this device is a request per file, and the other
// device's own syncs carry on meanwhile: one that lands between two requests
// sees its save half deleted and this one wholly, reads that as both sides
// having changed, and stops on a conflict nobody caused. So for a location
// emptied on purpose, the requests are not sent; the other device is asked to
// sync instead, and deletes every file in one pass of its own, which nothing
// can land in the middle of. Reports whether it did that.
func (e *Engine) handOverEmptying(gameID string, peer Peer, localFiles map[string]delta.FileEntry, d *Decision) bool {
	if len(localFiles) > 0 || len(d.FilesToDeleteOnPeer) == 0 || !e.DeletionConfirmed(gameID) {
		return false
	}
	d.FilesToDeleteOnPeer = nil
	d.DirsToDeleteOnPeer = nil
	e.Transport.TriggerPeerPull(peer, gameID)
	return true
}

// keepHeldFiles takes out of a sync's deletions the files a hold is about:
// while a game is held, or its files are being put back, none of them is
// deleted on the other device, whatever this device's folder reads as.
//
// "Put them back" with nothing to restore here fetches them from the other
// device, and this device syncs meanwhile to do it. When the fetched files
// still read as missing — a save folder that is a link, read as empty — that
// sync took them for deleted here, and sent the deletion on: the other device
// deleted the files it was being asked for. A save of memory cards went that
// way. root is the location's name, "" for the main folder.
func (e *Engine) keepHeldFiles(gameID, root, gameName string, peer Peer, d *Decision) {
	if len(d.FilesToDeleteOnPeer) == 0 && len(d.DirsToDeleteOnPeer) == 0 {
		return
	}
	hold, has, err := e.Store.GetDeletionHold(gameID)
	if err != nil || !has || hold.State == store.HoldConfirmed {
		return
	}
	held := hold.Files()[root]
	if len(held) == 0 {
		return
	}
	isHeld := make(map[string]bool, len(held))
	for _, f := range held {
		isHeld[f] = true
	}
	files := make([]string, 0, len(d.FilesToDeleteOnPeer))
	kept := 0
	for _, f := range d.FilesToDeleteOnPeer {
		if isHeld[f] {
			kept++
			continue
		}
		files = append(files, f)
	}
	// A folder is not deleted there while a held file is inside it.
	dirs := make([]string, 0, len(d.DirsToDeleteOnPeer))
	for _, dir := range d.DirsToDeleteOnPeer {
		holds := false
		for _, f := range held {
			if strings.HasPrefix(f, strings.TrimSuffix(dir, "/")+"/") {
				holds = true
				break
			}
		}
		if !holds {
			dirs = append(dirs, dir)
		}
	}
	d.FilesToDeleteOnPeer, d.DirsToDeleteOnPeer = files, dirs
	if kept > 0 {
		e.Log("warn", fmt.Sprintf("%d of %q's save files read as missing here while they are held back; they are not deleted on %q",
			kept, gameName, peer.Name))
	}
}

// DeletionConfirmed says whether an empty save of this game was emptied on
// purpose, for the manifest this device serves (ManifestResponse).
func (e *Engine) DeletionConfirmed(gameID string) bool {
	hold, has, err := e.Store.GetDeletionHold(gameID)
	return err == nil && has && hold.State == store.HoldConfirmed
}

// NoteEmptiedByPeer is noteEmptiedByPeer for the serving side, which deletes
// files another device asked it to — one request per file. So it runs a
// moment after the last of a batch, once, and never inside a request: the
// other device sends its deletions one after another, and every moment added
// to each is a moment for a sync from this side to land between two of them
// and see the save half deleted.
//
// It also keeps the batch in the activity history as one event: device is
// the device that asked.
func (e *Engine) NoteEmptiedByPeer(gameID, device string, started time.Time) {
	e.noteMu.Lock()
	defer e.noteMu.Unlock()
	if e.noting == nil {
		e.noting = map[string]*peerDeletions{}
	}
	if batch, pending := e.noting[gameID]; pending {
		if started.Before(batch.first) {
			batch.first = started
		}
		batch.files++
		return
	}
	e.noting[gameID] = &peerDeletions{first: started, device: device, files: 1}
	time.AfterFunc(noteDelay, func() {
		e.noteMu.Lock()
		batch := e.noting[gameID]
		delete(e.noting, gameID)
		e.noteMu.Unlock()
		e.RecordActivity(store.ActivityEvent{GameID: gameID, Kind: store.ActivityDeleted, Device: batch.device, Files: batch.files})
		e.noteEmptiedByPeer(gameID, batch.first)
	})
}

// peerDeletions is a batch of deletions another device asked for.
type peerDeletions struct {
	first  time.Time
	device string
	files  int
}

// noteDelay is how long NoteEmptiedByPeer waits for the rest of a batch.
const noteDelay = 300 * time.Millisecond

// SaveFolderGone is told that a game's whole save folder is gone, not just
// its files: "missing" wins over "emptied" (#66). Deleting a folder removes
// its files first, and a watcher that saw them go held the game as emptied
// and asked; the folder then turned out to be missing, and the question
// stayed, even after the folder came back. An unanswered hold is dropped:
// the game pauses quietly as a missing folder does, and SaveFolderBack judges
// the folder afresh when it returns. A hold someone answered — put them back,
// or delete them there too — is that person's decision and stays.
func (e *Engine) SaveFolderGone(gameID string) {
	e.holdMu.Lock()
	defer e.holdMu.Unlock()
	hold, has, err := e.Store.GetDeletionHold(gameID)
	if err != nil || !has || hold.State != store.HoldAsking {
		return
	}
	if err := e.Store.ClearDeletionHold(gameID); err != nil {
		return
	}
	name := gameID
	if game, err := e.Store.GetGame(gameID); err == nil {
		name = game.Name
	}
	e.Log("info", fmt.Sprintf("the whole save folder of %q is gone, so it is treated as missing rather than emptied: "+
		"nothing is asked, and it is looked at again when the folder is back", name))
	e.holdChanged(gameID)
}

// SaveFolderBack judges a save folder that was missing and is back, before
// it is watched or synced again. Back empty, or with fewer of the files both
// devices last shared, it is held exactly as an emptied folder is, and asked
// about: a folder a game or an uninstaller recreated empty must never be
// synced as deletions. Reports whether the game is held.
func (e *Engine) SaveFolderBack(gameID string) (held bool, err error) {
	e.holdMu.Lock()
	defer e.holdMu.Unlock()
	if _, has, err := e.Store.GetDeletionHold(gameID); err != nil || has {
		return has, err
	}
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return false, err
	}
	if !e.Store.HasSyncState(game.ID) {
		return false, nil // never synced: nothing to hold back from
	}
	extra, err := e.Store.GameRootPaths(game.ID)
	if err != nil {
		extra = nil
	}
	for _, p := range append([]string{game.SavePath}, mapValues(extra)...) {
		delta.InvalidateRoot(p)
	}
	m, failures, err := delta.BuildMultiManifest(game.SavePath, extra)
	if err != nil {
		return false, err
	}
	rules := e.rulesFor(game.ID)
	m = filterManifest(m, rules)
	present := map[string]map[string]struct{}{delta.PrimaryRoot: keysOf(m.Files)}
	for name, root := range m.Extra {
		present[name] = keysOf(root.Files)
	}
	shared, err := e.Store.SharedFiles(game.ID)
	if err != nil {
		return false, err
	}
	gone := map[string][]string{}
	total := 0
	for name, had := range shared {
		here, known := present[name]
		if !known || failures[name] != nil {
			continue
		}
		for f := range filterLineage(had, rules) {
			if _, ok := here[f]; !ok {
				gone[name] = append(gone[name], f)
				total++
			}
		}
	}
	if total == 0 {
		return false, nil
	}
	names := make([]string, 0, len(gone))
	for name := range gone {
		sort.Strings(gone[name])
		names = append(names, name)
	}
	sort.Strings(names)
	if err := e.Store.SetDeletionHold(gameID, store.HoldAsking, time.Now().UnixMilli(), gone); err != nil {
		return false, err
	}
	e.Log("warn", fmt.Sprintf("the save folder of %q is back, but without %d of the files both devices last had (%s) — "+
		"it is not synced until you say whether they were meant to go, so your other devices keep their copies meanwhile",
		game.Name, total, describeLocations(names)))
	e.RecordActivity(store.ActivityEvent{GameID: gameID, Kind: store.ActivityEmptied, Files: total})
	e.holdChanged(gameID)
	return true, nil
}

func mapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func (e *Engine) holdChanged(gameID string) {
	if e.OnHoldChanged != nil {
		e.OnHoldChanged(gameID)
	}
}

// describeLocations names emptied locations for a log line.
func describeLocations(names []string) string {
	parts := make([]string, 0, len(names))
	for _, n := range names {
		if n == delta.PrimaryRoot {
			parts = append(parts, "its save folder")
		} else {
			parts = append(parts, fmt.Sprintf("its %q location", n))
		}
	}
	return strings.Join(parts, " and ")
}
