package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/opensave/opensave/internal/cloud"
	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/watcher"
)

// Reading the cloud mirror back.
//
// Every snapshot has long been copied to the cloud provider, and nothing ever
// read those copies except a person on the cloud screen. So the one thing a
// cloud copy is best at — carrying a save to a device while the one that made
// it is switched off — needed that person to know to go and look. GitHub
// issue #12 asked for the obvious: say so when there is a newer save up there.
//
// Each device now announces, per game, which snapshot IS its save (a "head",
// see internal/cloud/heads.go) and reads the other devices' heads. A newer
// save that carries on from the one this device has, on a device that has not
// changed its own since, is put in place without asking — the same thing
// syncing between two devices that are both on does. Anything else is asked
// about, because taking it would replace progress made here.

// CloudOffer is a newer save for one game, from another of this person's
// devices, waiting for a yes or a no.
type CloudOffer struct {
	GameID     string `json:"gameId"`
	GameName   string `json:"gameName"`
	SnapshotID string `json:"snapshotId"`
	FileName   string `json:"fileName"`
	DeviceName string `json:"deviceName"`
	SavedAt    string `json:"savedAt"`
	Provider   string `json:"provider"`
	// Diverged is true when this device's save holds progress the other one
	// does not carry — the two moved apart, or never shared a save at all —
	// so taking the other one replaces progress made here.
	Diverged bool `json:"diverged"`

	// chain is what the offered save carries on from, as its device said.
	chain []string
}

// CloudPulled reports a save that was put in place without asking.
type CloudPulled struct {
	GameID     string `json:"gameId"`
	GameName   string `json:"gameName"`
	DeviceName string `json:"deviceName"`
	SnapshotID string `json:"snapshotId"`
}

// How soon after start the cloud is first read, and how often after that. The
// first check is what answers issue #12 — "when I open the app" — and waits
// only long enough for startup to finish. Variables so tests can drive them.
var (
	cloudCheckDelay    = 20 * time.Second
	cloudCheckInterval = 10 * time.Minute
	// cloudRecheckDelay is how soon to look again when a game was being synced
	// just as its save was to be taken; cloudPullWait is how long that waits
	// for the sync first.
	cloudRecheckDelay = 30 * time.Second
	cloudPullWait     = 5 * time.Second
)

// errSaveMoved is why a save was not taken after all: the one here is being
// synced, or is not the one it was when that was decided.
var errSaveMoved = errors.New("the save here is changing — try again in a moment")

// ErrCloudOfferGone is returned for an answer to an offer that is no longer
// open — already taken, dismissed, or overtaken by a newer save.
var ErrCloudOfferGone = errors.New("that save is no longer waiting — check the cloud screen for the newest one")

// cloudReader is the daemon's state for reading the mirror.
type cloudReader struct {
	// check allows one check or pull at a time: two overlapping would read
	// the same head and both restore it.
	check sync.Mutex
	// heads serialises read-modify-write of a game's cloud_heads row, which
	// snapshots, restores, uploads and answers all update from their own
	// goroutines.
	heads sync.Mutex

	offersMu sync.Mutex
	offers   []CloudOffer

	// recheck is set while another check is already waiting to run, after one
	// that met a game being synced (checkCloudAgain).
	recheck atomic.Bool

	// cache holds heads already downloaded. A head file is never rewritten
	// — each announcement is a new file — so its name identifies its content.
	cacheMu sync.Mutex
	cache   map[string]cloud.Head
}

// cloudListable reports whether a provider can be read back at all. A webhook
// only receives.
func cloudListable(provider string) bool {
	return provider != "" && provider != "webhook"
}

// cloudSnapshotName is the name this device gives a snapshot in the cloud.
func cloudSnapshotName(gameID, branch, snapID string) string {
	return fmt.Sprintf("%s__%s__%s.zip", gameID, branch, snapID)
}

// snapMillis reads the moment out of a snap_<unix ms> id; 0 when it has none.
func snapMillis(snapID string) int64 {
	ms, err := strconv.ParseInt(strings.TrimPrefix(snapID, "snap_"), 10, 64)
	if err != nil {
		return 0
	}
	return ms
}

// stampMillis reads a stored timestamp; 0 when it cannot.
func stampMillis(stamp string) int64 {
	for _, layout := range []string{"2006-01-02T15:04:05.000Z", time.RFC3339Nano} {
		if t, err := time.Parse(layout, stamp); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

func nowStamp() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

// appendChain adds a save to the end of a chain, keeping the newest
// cloud.MaxHeadChain.
func appendChain(chain []string, snapID string) []string {
	if n := len(chain); n > 0 && chain[n-1] == snapID {
		return chain
	}
	chain = append(append([]string(nil), chain...), snapID)
	if extra := len(chain) - cloud.MaxHeadChain; extra > 0 {
		chain = chain[extra:]
	}
	return chain
}

// noteSnapshotForCloud keeps the game's record current as snapshots are
// taken. Only a snapshot of the save as it stands moves it; a copy kept
// before replacing a save is history, not this device's save.
//
// Nor does another snapshot of the save it names already: Take snapshot
// pressed with nothing changed, or the watcher taking the files a sync had
// just written for the game's. The save is where it was. Moved to a name only
// this device knows, it read as progress made here, and the next save from the
// device it came from was asked about instead of taken.
func (d *Daemon) noteSnapshotForCloud(snap store.Snapshot, current bool) {
	if !current {
		return
	}
	game, err := d.Store.GetGame(snap.GameID)
	if err != nil || snap.BranchName != game.ActiveBranch {
		return
	}
	d.P2P.Sync.NoteSave(game.ID, false)
	d.cloudRd.heads.Lock()
	defer d.cloudRd.heads.Unlock()
	rec, _, err := d.Store.GetCloudHead(game.ID)
	if err != nil {
		d.Log.Log("warn", fmt.Sprintf("cloud: could not record %s as %q's save: %v", snap.ID, game.Name, err))
		return
	}
	if rec.Snapshot != "" && rec.Snapshot != snap.ID {
		if same, err := d.Store.SameSnapshotFiles(rec.Snapshot, snap.ID); err == nil && same {
			return
		}
	}
	rec.Snapshot = snap.ID
	rec.Since = snap.Timestamp
	rec.File = cloudSnapshotName(game.ID, snap.BranchName, snap.ID)
	rec.Chain = appendChain(rec.Chain, snap.ID)
	rec.PutBack = false
	if settings, err := d.Store.GetSettings(); err == nil {
		if rec.Makers == nil {
			rec.Makers = map[string]string{}
		}
		rec.Makers[snap.ID] = store.MakerTag(settings.NodeID)
	}
	if err := d.Store.SetCloudHead(rec); err != nil {
		d.Log.Log("warn", fmt.Sprintf("cloud: could not record %s as %q's save: %v", snap.ID, game.Name, err))
	}
}

// noteRestoreForCloud records a restored snapshot as the game's save, and
// announces it.
//
// The chain starts again from it. Whatever this device did before the
// restore is not what its save carries on from any more — whether the
// snapshot came from another device or from this one's own past.
//
// One somebody went back to (GoBackTo) is announced under a name of today.
func (d *Daemon) noteRestoreForCloud(snap store.Snapshot) {
	game, err := d.Store.GetGame(snap.GameID)
	if err != nil {
		return
	}
	d.P2P.Sync.NoteSave(game.ID, true)
	if entries, err := snapshot.ArchiveEntries(snap.ZipPath); err == nil {
		covers := map[string]bool{"": true}
		for _, entry := range entries {
			if location, ok := snapshot.RootOfArchiveEntry(entry.Name); ok {
				covers[location] = true
			}
		}
		d.P2P.Sync.Restored(game.ID, covers)
	}
	d.cloudRd.heads.Lock()
	rec, _, err := d.Store.GetCloudHead(game.ID)
	if err == nil {
		name := snap.ID
		if rec.Snapshot == snap.ID {
			name = announcedAs(rec) // the save it was at already
		} else if _, back := d.goingBack.Load(game.ID); back {
			name = fmt.Sprintf("snap_%d", time.Now().UnixMilli())
			if settings, err := d.Store.GetSettings(); err == nil {
				if rec.Makers == nil {
					rec.Makers = map[string]string{}
				}
				rec.Makers[name] = store.MakerTag(settings.NodeID)
			}
		}
		rec.Snapshot = snap.ID
		rec.Since = nowStamp()
		rec.File = cloudSnapshotName(game.ID, snap.BranchName, name)
		rec.Chain = joinChains(snap.ID, []string{name})
		rec.PutBack = true
		err = d.Store.SetCloudHead(rec)
	}
	d.cloudRd.heads.Unlock()
	if err != nil {
		d.Log.Log("warn", fmt.Sprintf("cloud: could not record the restore of %q: %v", game.Name, err))
		return
	}
	d.uploads.Add()
	go func() {
		defer d.uploads.Done()
		d.announceRestored(snap, announcedAs(rec))
	}()
}

// GoBackTo restores a snapshot somebody chose from the history.
//
// Other devices go by the date in a snapshot's name, and leave alone what is
// older than the save they have. Going back is newer than that, whatever the
// date of the snapshot, so the cloud gets a copy of it under a name of now:
// the device that is only reached through the cloud was otherwise never told.
// The history here keeps the snapshot as it is, and so does a direct sync.
func (d *Daemon) GoBackTo(gameID, snapID string) (store.Snapshot, error) {
	if cfg, err := d.Store.GetCloudConfig(); err == nil && cloud.Ready(cfg) && cloudListable(cfg.Provider) {
		d.goingBack.Store(gameID, true)
		defer d.goingBack.Delete(gameID)
	}
	return d.Snapshots.Restore(gameID, snapID)
}

// RestoreCloudCopy restores a snapshot just downloaded from the cloud. It is
// going back as well (GoBackTo) where there is a later save, here or there. The
// newest one is only brought here, and needs no second copy.
func (d *Daemon) RestoreCloudCopy(gameID, branch, snapID string) error {
	if snap, err := d.Store.GetSnapshot(snapID); err == nil {
		// Else the watcher, finding the files it holds, takes them for a new
		// save and sends them up again.
		d.recordImportedFiles(snapID, snap.ZipPath)
	}
	restore := d.Snapshots.Restore
	if d.laterThan(gameID, branch, snapID) {
		restore = d.GoBackTo
	}
	_, err := restore(gameID, snapID)
	return err
}

func (d *Daemon) laterThan(gameID, branch, snapID string) bool {
	at := snapMillis(snapID)
	d.cloudRd.heads.Lock()
	rec, _, err := d.Store.GetCloudHead(gameID)
	d.cloudRd.heads.Unlock()
	if err == nil && rec.Snapshot != "" && stampMillis(rec.Since) > at {
		return true
	}
	files, err := d.Cloud.List()
	if err != nil {
		return true
	}
	ids := d.linkedTo(gameID)
	for _, f := range files {
		if id, b, other, ok := snapshot.ParseExportEntryName(f.Name); ok && b == branch && slices.Contains(ids, id) && snapMillis(other) > at {
			return true
		}
	}
	return false
}

// announcedAs is the snapshot id a device's save goes by in the cloud: its own,
// or the name of now it was given when somebody went back to it (GoBackTo).
func announcedAs(rec store.CloudHead) string {
	if _, _, id, ok := snapshot.ParseExportEntryName(rec.File); ok {
		return id
	}
	return rec.Snapshot
}

// announceRestored announces a save that was put back, sending its snapshot
// again first when the cloud has no copy of it any more. Where fewer are kept
// there than here, an older one's has been deleted, and other devices would be
// told of a save they cannot get. id is what the save goes by there.
func (d *Daemon) announceRestored(snap store.Snapshot, id string) {
	cfg, err := d.Store.GetCloudConfig()
	if err != nil || !cloud.Ready(cfg) || !cloudListable(cfg.Provider) {
		return
	}
	name := cloudSnapshotName(snap.GameID, snap.BranchName, id)
	files, err := d.Cloud.List()
	if err != nil {
		// Out of reach: owed, and the next check that gets through finds out
		// whether it is there.
		d.noteUploadDue(snap.ZipPath, name)
		return
	}
	if d.snapshotListed(files, snap.GameID, snap.BranchName, id) {
		_ = d.publishHead(snap.GameID)
		return
	}
	d.queueUpload(snap.ZipPath, name) // announced once it is up
}

// publishHead announces the game's current save in the cloud.
func (d *Daemon) publishHead(gameID string) error {
	cfg, err := d.Store.GetCloudConfig()
	if err != nil || !cloud.Ready(cfg) || !cloudListable(cfg.Provider) {
		return nil
	}
	d.cloudRd.heads.Lock()
	rec, ok, err := d.Store.GetCloudHead(gameID)
	d.cloudRd.heads.Unlock()
	if err != nil || !ok || rec.Snapshot == "" {
		return err
	}
	game, err := d.Store.GetGame(gameID)
	if err != nil {
		return err
	}
	settings, err := d.Store.GetSettings()
	if err != nil {
		return err
	}
	savedAt, id := "", announcedAs(rec)
	if ms := snapMillis(id); ms > 0 {
		savedAt = time.UnixMilli(ms).UTC().Format(time.RFC3339)
	}
	head := cloud.Head{
		Version:    cloud.HeadVersion,
		DeviceID:   settings.NodeID,
		DeviceName: settings.DeviceName,
		GameID:     game.ID,
		Branch:     game.ActiveBranch,
		Snapshot:   id,
		File:       rec.File,
		Chain:      rec.Chain,
		SavedAt:    savedAt,
	}
	if _, err := d.Cloud.PublishHead(head, time.Now()); err != nil {
		if !cloud.IsNotConfigured(err) {
			d.Log.Log("warn", fmt.Sprintf("cloud: could not announce %q's save: %v", game.Name, err))
		}
		return err
	}
	d.cloudRd.heads.Lock()
	defer d.cloudRd.heads.Unlock()
	if rec, _, err := d.Store.GetCloudHead(gameID); err == nil {
		rec.Published = head.Snapshot
		_ = d.Store.SetCloudHead(rec)
	}
	return nil
}

// cloudHeadFor returns the game's record, starting one from the snapshot that
// holds its save (snapshot.SaveOf) the first time — a device upgraded from a version without records
// has history but no statement of which snapshot is its save.
func (d *Daemon) cloudHeadFor(game store.Game) (store.CloudHead, error) {
	d.cloudRd.heads.Lock()
	defer d.cloudRd.heads.Unlock()
	rec, ok, err := d.Store.GetCloudHead(game.ID)
	if err != nil || ok {
		return rec, err
	}
	latest, ok, err := d.Snapshots.SaveOf(game.ID, game.ActiveBranch, nil)
	if err != nil || !ok {
		return rec, err
	}
	rec.Snapshot = latest.ID
	rec.Since = latest.Timestamp
	rec.File = cloudSnapshotName(game.ID, latest.BranchName, latest.ID)
	rec.Chain = []string{latest.ID}
	return rec, d.Store.SetCloudHead(rec)
}

// cloudCandidate is another device's head worth acting on.
type cloudCandidate struct {
	head cloud.Head
	file string
	// follows is true when the other save carries on from this device's —
	// this device's save is in its chain — so taking it replaces nothing.
	follows bool
}

// chooseCloudCandidate picks, from other devices' heads, the one save this
// device should take or be asked about, if any.
//
// Newer is required in both cases. A save that carries on from ours but is
// older than the moment ours was set — a deliberate rollback here, say — is
// not something to put back over it.
func chooseCloudCandidate(rec store.CloudHead, activeBranch string, heads []cloud.Head,
	have func(snapID string) bool, fileFor func(snapID string) string) (cloudCandidate, bool) {

	var best cloudCandidate
	found := false
	since := stampMillis(rec.Since)
	for _, h := range heads {
		if h.Version != cloud.HeadVersion || h.Snapshot == "" || h.Branch != activeBranch {
			continue
		}
		// The save here, or one it carries on from: nothing in it is missing.
		if rec.CarriesOnFrom(h.Snapshot) || h.Snapshot == rec.Dismissed || have(h.Snapshot) {
			continue
		}
		file := fileFor(h.Snapshot)
		if file == "" {
			continue // announced, but its archive has not arrived (yet)
		}
		at := snapMillis(h.Snapshot)
		if at <= since {
			continue
		}
		// One somebody went back to is in the past of every save made since.
		// What carries on from going back to it has the name it was announced
		// under then (GoBackTo).
		ours := rec.Snapshot
		if rec.PutBack {
			ours = announcedAs(rec)
		}
		follows := false
		if ours != "" {
			for _, id := range h.Chain {
				if id == ours {
					follows = true
					break
				}
			}
		}
		if !found || at > snapMillis(best.head.Snapshot) {
			best = cloudCandidate{head: h, file: file, follows: follows}
			found = true
		}
	}
	return best, found
}

// saveState is how a game's save stands against its last snapshot.
type saveState int

const (
	saveUnchanged saveState = iota
	saveChanged
	saveInUse
	// saveUnknown: nothing recorded to compare with. A game tracked and never
	// changed since has no baseline — the first snapshot does not record one
	// (see the watcher's catch-up for why it must not).
	saveUnknown
)

// saveStateOf says whether the game's save is as its last automatic snapshot
// left it, has changed since, or is open in the game right now.
func (d *Daemon) saveStateOf(game store.Game) saveState {
	if watcher.AnyFileLocked(game.SavePath) {
		return saveInUse
	}
	if game.LastManifestHash == "" {
		return saveUnknown
	}
	hash, err := d.currentContentHash(game)
	if err != nil || hash != game.LastManifestHash {
		return saveChanged
	}
	return saveUnchanged
}

// neverHeldFiles reports whether this device has never had a file of this
// game's save: none on disk now, and none in any snapshot it has taken. The
// snapshots are opened and counted rather than trusted to a record, because
// versions before the file records existed wrote none — a snapshot with no
// record may still have held a save, and a save someone deleted is not a save
// that never was.
func (d *Daemon) neverHeldFiles(game store.Game) bool {
	extra, err := d.Store.GameRootPaths(game.ID)
	if err != nil {
		return false
	}
	m, _, err := delta.BuildMultiManifest(game.SavePath, extra)
	if err != nil || len(m.Files) > 0 {
		return false
	}
	for _, root := range m.Extra {
		if len(root.Files) > 0 {
			return false
		}
	}
	branches, err := d.Store.ListBranches(game.ID)
	if err != nil {
		return false
	}
	for _, b := range branches {
		snaps, err := d.Store.ListSnapshots(game.ID, b)
		if err != nil {
			return false
		}
		for _, sn := range snaps {
			n, err := snapshot.ArchiveFileCount(sn.ZipPath)
			if err != nil || n > 0 {
				return false // unreadable counts as "may have held one"
			}
		}
	}
	return true
}

// currentContentHash reads the save from disk and hashes it the way the
// watcher does when it records a snapshot.
func (d *Daemon) currentContentHash(game store.Game) (string, error) {
	extra, err := d.Store.GameRootPaths(game.ID)
	if err != nil {
		extra = nil
	}
	delta.InvalidateRoot(game.SavePath)
	for _, p := range extra {
		delta.InvalidateRoot(p)
	}
	m, _, err := delta.BuildMultiManifest(game.SavePath, extra)
	if err != nil {
		return "", err
	}
	return watcher.ContentHash(m, d.IgnoreText(game)), nil
}

// verifyWebDAVHeadBootstrap guards exceptional unpublished-head recovery.
// A listed ZIP does not prove that a legacy or failed WebDAV upload completed.
// Normal uploads already announce heads after verified publication, so only
// recovery pays for this additional remote verification.
func (d *Daemon) verifyWebDAVHeadBootstrap(game store.Game, rec store.CloudHead, expectedURL string) bool {
	cfg, err := d.Store.GetCloudConfig()
	if err != nil || cfg.Provider != "webdav" || cfg.URL != expectedURL {
		return false
	}
	pending, err := d.Store.CloudRetries()
	if err != nil {
		d.Log.Log("warn", fmt.Sprintf("cloud: cannot check WebDAV pending uploads: %v", err))
		return false
	}
	for _, retry := range pending {
		if retry.RemoteName == rec.File {
			return false
		}
	}
	snap, err := d.Store.GetSnapshot(rec.Snapshot)
	if err != nil || snap.GameID != game.ID || snap.BranchName != game.ActiveBranch ||
		rec.File != cloudSnapshotName(game.ID, snap.BranchName, announcedAs(rec)) {
		d.Log.Log("warn", "cloud: cannot verify the unpublished WebDAV snapshot's local source")
		return false
	}
	archive, done, err := snapshot.OpenArchive(snap.ZipPath)
	if err != nil {
		d.Log.Log("warn", fmt.Sprintf("cloud: cannot open unpublished WebDAV snapshot: %v", err))
		return false
	}
	defer done()
	// The provider verifies existing remote bytes before accepting a retry;
	// a vanished destination is uploaded using staged verified publication.
	if err := d.Cloud.Upload(archive, rec.File); err != nil {
		d.noteUploadFailed(snap.ZipPath, rec.File)
		d.Log.Log("warn", fmt.Sprintf("cloud: cannot announce unverified WebDAV snapshot: %v", err))
		return false
	}
	return true
}

// CheckCloud reads the other devices' heads and acts on the ones ahead of
// this device: takes what continues from its save, asks about the rest.
func (d *Daemon) CheckCloud() {
	// Paused means nothing comes from the cloud either; resuming checks.
	if d.P2P.Pause.Paused() {
		return
	}
	d.cloudRd.check.Lock()
	defer d.cloudRd.check.Unlock()

	cfg, err := d.Store.GetCloudConfig()
	if err != nil || !cloud.Ready(cfg) || !cloudListable(cfg.Provider) {
		d.setCloudOffers(nil)
		return
	}
	files, err := d.Cloud.List()
	if err != nil {
		if cloud.IsNotConfigured(err) {
			d.setCloudOffers(nil)
		} else {
			d.Log.Log("warn", fmt.Sprintf("cloud: could not check for newer saves: %v", err))
		}
		return
	}
	// The listing worked, so the provider can be reached: send what failed to
	// go up before. Then list again, so what is read below includes it.
	if pending, _ := d.Store.CloudRetries(); len(pending) > 0 {
		d.retryFailedUploads(files)
		if again, err := d.Cloud.List(); err == nil {
			files = again
		}
	}
	settings, err := d.Store.GetSettings()
	if err != nil {
		return
	}
	ownKey := cloud.DeviceKey(settings.NodeID)

	snapFiles := map[string]string{}                  // game id/branch/snapshot id -> file
	newest := map[string]map[string]cloud.CloudFile{} // game id -> device -> head
	newestAt := map[string]int64{}                    // game id/device -> ms
	ownHeads := map[string][]cloud.CloudFile{}        // game id -> this device's heads
	for _, f := range files {
		if gameID, dev, at, ok := cloud.ParseHeadFileName(f.Name); ok {
			if dev == ownKey {
				ownHeads[gameID] = append(ownHeads[gameID], f)
				continue
			}
			key := gameID + "/" + dev
			if at > newestAt[key] {
				newestAt[key] = at
				if newest[gameID] == nil {
					newest[gameID] = map[string]cloud.CloudFile{}
				}
				newest[gameID][dev] = f
			}
			continue
		}
		if gameID, branch, snapID, ok := snapshot.ParseExportEntryName(f.Name); ok {
			snapFiles[gameID+"/"+branch+"/"+snapID] = f.Name
		}
	}

	games, err := d.Store.ListGames()
	if err != nil {
		return
	}
	var offers []CloudOffer
	again := false
	for _, game := range games {
		d.pruneOwnHeads(ownHeads[game.ID])
		rec, err := d.cloudHeadFor(game)
		if err != nil {
			continue
		}
		ids, err := d.Store.LinkedGameIDs(game.ID)
		if err != nil || len(ids) == 0 {
			ids = []string{game.ID}
		}
		// Found by game, branch and snapshot, never by snapshot alone. Ids are
		// milliseconds, so two devices snapshotting two different games in the
		// same one share an id — and looking it up by id alone could hand this
		// game the other one's archive to restore.
		fileFor := func(snapID string) string {
			for _, id := range ids {
				if f := snapFiles[id+"/"+game.ActiveBranch+"/"+snapID]; f != "" {
					return f
				}
			}
			return ""
		}

		// Announce this device's save if the cloud does not know it yet: a
		// device upgraded from a version without heads, or an announcement
		// that failed.
		if id := announcedAs(rec); rec.Snapshot != "" && rec.Published != id && fileFor(id) != "" {
			// WebDAV cannot equate a listed filename with verified bytes.
			if cfg.Provider != "webdav" || d.verifyWebDAVHeadBootstrap(game, rec, cfg.URL) {
				_ = d.publishHead(game.ID)
			}
		}
		var heads []cloud.Head
		for _, id := range ids {
			for _, f := range newest[id] {
				if h, err := d.readHead(f.Name); err == nil {
					heads = append(heads, h)
				}
			}
		}
		// This game's, for the same reason: another game's snapshot with the
		// same id says nothing about whether this one has it.
		have := func(snapID string) bool {
			snap, err := d.Store.GetSnapshot(snapID)
			return err == nil && snap.GameID == game.ID
		}
		cand, ok := chooseCloudCandidate(rec, game.ActiveBranch, heads, have, fileFor)
		if !ok {
			continue
		}

		// A save that has never held a file on this device — the folder was
		// empty when it was tracked and has been since — has nothing to lose,
		// whatever the other device's line of saves. That is a new device
		// being set up, the case the cloud is best at, and it is filled
		// without asking. One that held files and is empty now is a deletion
		// somebody made, and that is still asked about.
		//
		// Nor is one being played, whether or not its files are open this
		// moment: a direct sync waits for the session to end, and so does this
		// (syncengine/playing.go). Replaced under a running game, the save is
		// written over again from what the game still has in memory — and that
		// one would be recorded as carrying on from the save it just lost.
		if d.P2P.Sync.PlayingHere(game.ID) {
			continue // not now, and not a question either
		}
		// Nor one with a file open, or one a sync wrote a moment ago: that is
		// not recorded yet, and a save just taken from another device was asked
		// about as progress made here. A question already asked stays: any
		// program that had a file open for a moment took it back, to be asked
		// again later.
		//
		// Asked first, and what is recorded read after it, not taken from the
		// list of games: that was read before all the downloads above, and a
		// save recorded since read as changed here. Nor one that has moved on
		// from rec during them: what was chosen was chosen for the save before.
		settling := d.Watcher.Settling(game.ID)
		if now, err := d.Store.GetGame(game.ID); err == nil {
			game.LastManifestHash = now.LastManifestHash
		}
		state := d.saveStateOf(game)
		if now, _, err := d.Store.GetCloudHead(game.ID); err != nil || now.Snapshot != rec.Snapshot {
			settling = true
		}
		if settling || state == saveInUse {
			if asked, ok := d.findCloudOffer(game.ID, cand.head.Snapshot); ok {
				offers = append(offers, asked)
			}
			again = again || settling
			continue
		}
		follows := cand.follows
		if !follows && d.neverHeldFiles(game) {
			follows, state = true, saveUnchanged
		}
		if follows && state == saveUnchanged && settings.CloudAutoPull && game.AutoSync {
			err := d.pullFromCloud(game, cand.file, cand.head.DeviceName, cand.head.Chain, func() error {
				return d.stillAsDecided(game, rec, cand.follows)
			})
			if errors.Is(err, errSaveMoved) {
				again = true
				continue
			}
			if err == nil {
				if d.OnCloudPulled != nil {
					d.OnCloudPulled(CloudPulled{GameID: game.ID, GameName: game.Name,
						DeviceName: cand.head.DeviceName, SnapshotID: cand.head.Snapshot})
				}
				continue
			}
			d.Log.Log("warn", fmt.Sprintf("cloud: could not bring %s's save for %q here: %v",
				cand.head.DeviceName, game.Name, err))
		}
		// Asked. Marked as replacing progress only when it would: the other
		// save does not carry on from this one, or this one has changed since.
		// Not when this device's state is merely unknown — a game tracked and
		// never changed has no recorded baseline, and telling that person
		// their device "has progress of its own" would be untrue.
		diverged := !follows || state == saveChanged
		offers = append(offers, CloudOffer{
			GameID:     game.ID,
			GameName:   game.Name,
			SnapshotID: cand.head.Snapshot,
			FileName:   cand.file,
			DeviceName: cand.head.DeviceName,
			SavedAt:    cand.head.SavedAt,
			Provider:   cfg.Provider,
			Diverged:   diverged,
			chain:      cand.head.Chain,
		})
	}
	d.setCloudOffers(offers)
	if again {
		d.checkCloudAgain()
	}
}

// stillAsDecided returns errSaveMoved unless the game's save is as it was when
// a newer one was chosen to replace it: the one rec describes and unchanged,
// or, where the newer one does not carry on from it, still no save at all.
// Downloading takes as long as it takes, and the save can move meanwhile.
func (d *Daemon) stillAsDecided(was store.Game, rec store.CloudHead, follows bool) error {
	now, _, err := d.Store.GetCloudHead(was.ID)
	if err != nil || now.Snapshot != rec.Snapshot {
		return errSaveMoved
	}
	game, err := d.Store.GetGame(was.ID)
	if err != nil || game.ActiveBranch != was.ActiveBranch || d.P2P.Sync.PlayingHere(was.ID) {
		return errSaveMoved
	}
	if follows && d.saveStateOf(game) == saveUnchanged || !follows && d.neverHeldFiles(game) {
		return nil
	}
	return errSaveMoved
}

// checkCloudAgain checks once more shortly, for a game that was being synced
// or had just changed when its save was about to be taken.
func (d *Daemon) checkCloudAgain() {
	if !d.cloudRd.recheck.CompareAndSwap(false, true) {
		return
	}
	d.P2P.GoSync(func(ctx context.Context) {
		select {
		case <-ctx.Done():
			d.cloudRd.recheck.Store(false)
		case <-time.After(cloudRecheckDelay):
			d.cloudRd.recheck.Store(false)
			d.CheckCloud()
		}
	})
}

// readHead fetches a head, from the cache when it has been read before.
func (d *Daemon) readHead(name string) (cloud.Head, error) {
	d.cloudRd.cacheMu.Lock()
	h, ok := d.cloudRd.cache[name]
	d.cloudRd.cacheMu.Unlock()
	if ok {
		return h, nil
	}
	h, err := d.Cloud.FetchHead(name)
	if err != nil {
		return cloud.Head{}, err
	}
	d.cloudRd.cacheMu.Lock()
	if d.cloudRd.cache == nil {
		d.cloudRd.cache = map[string]cloud.Head{}
	}
	d.cloudRd.cache[name] = h
	d.cloudRd.cacheMu.Unlock()
	return h, nil
}

// pruneOwnHeads removes this device's older announcements for one game; only
// the newest means anything, and without this every save would leave one
// behind for good.
func (d *Daemon) pruneOwnHeads(files []cloud.CloudFile) {
	if len(files) < 2 {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		_, _, a, _ := cloud.ParseHeadFileName(files[i].Name)
		_, _, b, _ := cloud.ParseHeadFileName(files[j].Name)
		return a > b
	})
	for _, f := range files[1:] {
		_ = d.Cloud.Delete(f)
	}
}

// pullFromCloud puts another device's cloud snapshot in place as this
// device's save. The save it replaces is kept first, as every restore keeps
// it. chain is what that device said the save carries on from.
//
// still is asked once the save is downloaded and nothing else can change the
// one here, just before it is replaced. A device waking up starts syncing with
// its peers and reading the cloud at the same moment. A save a peer sent while
// this one was on its way down is newer, and restoring over it would not only
// put it back here: the next sync would take that for a change made here, and
// send it to the peer.
func (d *Daemon) pullFromCloud(game store.Game, fileName, deviceName string, chain []string, still func() error) error {
	_, branch, snapID, ok := snapshot.ParseExportEntryName(fileName)
	if !ok {
		return fmt.Errorf("%q is not a snapshot", fileName)
	}
	settings, err := d.Store.GetSettings()
	if err != nil {
		return err
	}
	destDir := filepath.Join(settings.BackupsDir, game.ID, branch)
	if err := os.MkdirAll(destDir, 0o777); err != nil {
		return err
	}
	// Beside where it goes, under a name the sweep of unfinished archives
	// knows (Manager.RemoveStaleStaging): a sync can be writing that very
	// snapshot, taken from the device that made it.
	staging := filepath.Join(destDir, ".import-cloud-"+snapID+".tmp")
	defer os.Remove(staging)
	if err := d.Cloud.Download(fileName, staging); err != nil {
		return err
	}
	info, err := os.Stat(staging)
	if err != nil {
		return err
	}

	for end := time.Now().Add(cloudPullWait); d.P2P.Sync.SyncBusy(game.ID) && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
	// A sync that starts from here on waits before reading the save, so one
	// not running now cannot act on it until this is done (syncengine/settle.go).
	done := d.P2P.Sync.Writing(game.ID)
	defer done()
	if d.P2P.Sync.SyncBusy(game.ID) {
		return errSaveMoved
	}
	if err := still(); err != nil {
		return err
	}

	destPath := filepath.Join(destDir, snapID+".zip")
	_, err = d.Store.GetSnapshot(snapID)
	imported := err != nil
	if imported {
		if err := os.Rename(staging, destPath); err != nil {
			return err
		}
		if err := d.EnsureImportedSnapshot(game.ID, branch, snapID, destPath, info.Size()); err != nil {
			return err
		}
		d.recordImportedFiles(snapID, destPath)
	}
	// Another device's save: the files this device keeps for itself stay
	// its own, as in every restore (snapshot.Keep).
	if _, err := d.Snapshots.Restore(game.ID, snapID); err != nil {
		// Not kept as one of this device's own: a save it already holds is not
		// offered again, and this one never got here.
		if imported {
			_, _ = d.Snapshots.DeleteSnapshot(game.ID, snapID)
		}
		return err
	}
	d.noteTakenFromCloud(game.ID, snapID, chain, nil)
	// What is on disk now is that snapshot, so record it as the baseline.
	// Otherwise the watcher sees the restore as the game writing new data,
	// snapshots it again, and the copy goes back up as if it were new.
	if hash, err := d.currentContentHash(game); err == nil {
		_ = d.Store.SetLastManifestHash(game.ID, hash)
	}
	done()
	d.Log.Log("success", fmt.Sprintf("cloud: brought %s's save for %q here", deviceName, game.Name))
	d.P2P.Sync.RecordActivity(store.ActivityEvent{GameID: game.ID, Kind: store.ActivityCloudPulled, Device: deviceName})
	if d.OnGameChanged != nil {
		d.OnGameChanged(game.ID)
	}
	return nil
}

// AcceptCloudOffer takes the offered save.
func (d *Daemon) AcceptCloudOffer(gameID, snapshotID string) error {
	d.cloudRd.check.Lock()
	defer d.cloudRd.check.Unlock()
	offer, ok := d.findCloudOffer(gameID, snapshotID)
	if !ok {
		return ErrCloudOfferGone
	}
	game, err := d.Store.GetGame(gameID)
	if err != nil {
		return err
	}
	if watcher.AnyFileLocked(game.SavePath) {
		return fmt.Errorf("%s has its save files open — close the game, then try again", game.Name)
	}
	if d.P2P.Sync.PlayingHere(gameID) {
		return fmt.Errorf("%s is being played — close the game, then try again", game.Name)
	}
	err = d.pullFromCloud(game, offer.FileName, offer.DeviceName, offer.chain, func() error {
		// Synced here from that device since it was offered, or one made from
		// it was: there is nothing in it this save does not carry on from.
		if rec, _, err := d.Store.GetCloudHead(gameID); err == nil && rec.CarriesOnFrom(snapshotID) {
			return ErrCloudOfferGone
		}
		if d.P2P.Sync.PlayingHere(gameID) {
			return errSaveMoved // started while it was on its way down
		}
		return nil
	})
	if errors.Is(err, ErrCloudOfferGone) {
		d.dropCloudOffers(gameID)
	}
	if err != nil {
		return err
	}
	d.dropCloudOffers(gameID)
	return nil
}

// DismissCloudOffer says no to the offered save. A newer one is offered again.
func (d *Daemon) DismissCloudOffer(gameID, snapshotID string) error {
	d.cloudRd.heads.Lock()
	rec, _, err := d.Store.GetCloudHead(gameID)
	if err == nil {
		rec.Dismissed = snapshotID
		err = d.Store.SetCloudHead(rec)
	}
	d.cloudRd.heads.Unlock()
	if err != nil {
		return err
	}
	d.dropCloudOffers(gameID)
	return nil
}

// CloudOffers returns the saves waiting for an answer.
func (d *Daemon) CloudOffers() []CloudOffer {
	d.cloudRd.offersMu.Lock()
	defer d.cloudRd.offersMu.Unlock()
	return append([]CloudOffer{}, d.cloudRd.offers...)
}

func (d *Daemon) findCloudOffer(gameID, snapshotID string) (CloudOffer, bool) {
	for _, o := range d.CloudOffers() {
		if o.GameID == gameID && o.SnapshotID == snapshotID {
			return o, true
		}
	}
	return CloudOffer{}, false
}

// dropCloudOffers removes a game's offer, after it has been answered or the
// save restored some other way.
func (d *Daemon) dropCloudOffers(gameID string) {
	var kept []CloudOffer
	for _, o := range d.CloudOffers() {
		if o.GameID != gameID {
			kept = append(kept, o)
		}
	}
	d.setCloudOffers(kept)
}

// setCloudOffers replaces the open offers, telling listeners — and the log,
// which is all a headless install has — about the ones that are new.
func (d *Daemon) setCloudOffers(offers []CloudOffer) {
	d.cloudRd.offersMu.Lock()
	before := map[string]bool{}
	for _, o := range d.cloudRd.offers {
		before[o.GameID+"/"+o.SnapshotID] = true
	}
	changed := len(before) != len(offers)
	for _, o := range offers {
		if !before[o.GameID+"/"+o.SnapshotID] {
			changed = true
			d.Log.Log("info", fmt.Sprintf("cloud: %s has a newer save for %q — open OpenSave to bring it here", o.DeviceName, o.GameName))
		}
	}
	d.cloudRd.offers = append([]CloudOffer{}, offers...)
	d.cloudRd.offersMu.Unlock()
	if changed && d.OnCloudOffers != nil {
		d.OnCloudOffers(d.CloudOffers())
	}
}

// ForgetCloudOffers drops a game's offer after its save was restored by some
// other route — the cloud screen — so the banner does not keep asking about
// a question already answered.
func (d *Daemon) ForgetCloudOffers(gameID string) { d.dropCloudOffers(gameID) }
