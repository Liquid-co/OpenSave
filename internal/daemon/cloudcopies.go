package daemon

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/opensave/opensave/internal/cloud"
	"github.com/opensave/opensave/internal/logging"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// Sending snapshots to the cloud, and how many of them stay there.
//
// Devices that back up to the same place share one folder, and a copy's name
// says the game, the branch and the moment, not whose it is. The clean-up after
// an upload used to take every copy it had no snapshot of for an old automatic
// one of its own, and so deleted other devices' copies: snapshots somebody had
// taken by hand on another PC, the save another device was at, and, on a new PC
// given the old one's folder, the old one's.
//
// So a device writes down what it sends (store.CloudCopy) and cleans up only
// that. How many it keeps is a setting of its own (store.Settings.CloudKeep).

// mirrorWait is how long a paired device's snapshot kept here by a sync is left
// for that device to send, when it backs up to the same place. A variable so
// tests can drive it.
var mirrorWait = 15 * time.Minute

// queueUpload sends a snapshot to the cloud in the background, or keeps it for
// when a pause ends.
//
// Tracked so Stop can wait for it. In a short-lived process — `opensave
// snapshot`, or the automatic backup taken by rollback and checkout — the
// process would otherwise exit before the copy finishes. The destination file
// has already been created and truncated by then, so what is left in the cloud
// is a zero-byte archive that looks like a backup. `cloud push` then skips it,
// because a file of that name exists, so it is never repaired. Reproduced with
// a local folder provider: of five snapshots taken in sequence, the last two
// uploaded as 0 bytes.
//
// Counted here, on the caller's goroutine, and only then moved to the
// background, so that Stop, once it has seen the snapshot finish, also sees its
// upload.
func (d *Daemon) queueUpload(zipPath, remoteFileName string) {
	// Owed from now until it is up: a process that ends before then — a crash,
	// or an installer stopping the app to update it — leaves it to be sent at
	// the next cloud check rather than never.
	d.noteUploadDue(zipPath, remoteFileName)
	if d.P2P.Pause.Paused() {
		d.holdUpload(zipPath, remoteFileName)
		return
	}
	d.uploads.Add()
	go d.runCloudUpload(zipPath, remoteFileName, d.Log)
}

// runCloudUpload sends one snapshot to the configured cloud provider and then
// tidies that game's copies there. Always started with d.uploads already
// incremented by the caller, and it owns releasing that count.
func (d *Daemon) runCloudUpload(zipPath, remoteFileName string, log *logging.Logger) {
	defer d.uploads.Done()
	if !d.startSending(remoteFileName) {
		return // already being sent
	}
	defer d.doneSending(remoteFileName)

	if c := d.cloudCopyOf(remoteFileName); c.MadeBy != "" {
		where := d.lookForMirrored(c)
		if where == copyMissing {
			// A second look. A device replaces its announcement by putting up
			// the new one and then deleting the old, and a server that reads
			// the names first and each file after can list neither.
			where = d.lookForMirrored(c)
		}
		switch where {
		case copyThere:
			d.copyIsUp(remoteFileName)
			return
		case copyComing:
			return // still owed: a later check sends it if it never comes
		}
	}
	if err := d.SendCopy(zipPath, remoteFileName); err != nil {
		if !cloud.IsNotConfigured(err) {
			log.Log("error", fmt.Sprintf("cloud upload of %s failed: %v — it will be sent again once the cloud can be reached", remoteFileName, err))
			d.noteUploadFailed(zipPath, remoteFileName)
		}
		return
	}
	d.sendSaveOf(remoteFileName)
	if gameID, _, _, ok := snapshot.ParseExportEntryName(remoteFileName); ok {
		d.TidyCloudCopiesOf(gameID)
	}
}

// sendSaveOf sends the snapshot this device's save goes by, where the one that
// has just gone up is only another of the same files.
//
// A snapshot taken with nothing changed does not become the save
// (noteSnapshotForCloud), and the one that is may never have been sent here:
// taken before the cloud was switched on, or sent to another one. Other devices
// would find a copy that nobody says is this device's save, and not offer it.
func (d *Daemon) sendSaveOf(remoteName string) {
	gameID, _, snapID, ok := snapshot.ParseExportEntryName(remoteName)
	if !ok {
		return
	}
	d.cloudRd.heads.Lock()
	rec, _, err := d.Store.GetCloudHead(gameID)
	d.cloudRd.heads.Unlock()
	if err != nil || rec.Snapshot == "" || rec.Snapshot == snapID {
		return
	}
	if same, err := d.Store.SameSnapshotFiles(rec.Snapshot, snapID); err != nil || !same {
		return
	}
	save, err := d.Store.GetSnapshot(rec.Snapshot)
	if err != nil || save.GameID != gameID {
		return
	}
	cfg, err := d.Store.GetCloudConfig()
	if err != nil || !cloudListable(cfg.Provider) {
		return
	}
	name := cloudSnapshotName(gameID, save.BranchName, announcedAs(rec))
	files, err := d.Cloud.List()
	if err != nil {
		d.noteUploadDue(save.ZipPath, name)
		return
	}
	if d.snapshotListed(files, gameID, save.BranchName, announcedAs(rec)) {
		return // announced already, or by the next check
	}
	d.queueUpload(save.ZipPath, name)
}

// SendCopy puts one snapshot in the cloud and writes down that this device did.
func (d *Daemon) SendCopy(zipPath, remoteName string) error {
	c := d.cloudCopyOf(remoteName)
	// One of this device's own is its copy whoever the upload seems to fail
	// for: a connection that drops just before the answer leaves it up there.
	// Another device's is only once this one has really sent it.
	if c.GameID != "" && c.MadeBy == "" {
		d.noteCloudCopy(c)
	}
	// Whole, even if it has been compacted since it was queued (a pause can
	// hold an upload back for as long as it lasts).
	archive, done, err := snapshot.OpenArchive(zipPath)
	if err == nil {
		err = d.Cloud.Upload(archive, remoteName)
		done()
	}
	if err != nil {
		return err
	}
	if c.GameID != "" && c.MadeBy != "" {
		d.noteCloudCopy(c)
	}
	d.copyIsUp(remoteName)
	return nil
}

func (d *Daemon) noteCloudCopy(c store.CloudCopy) {
	if err := d.Store.NoteCloudCopy(c); err != nil {
		d.Log.Log("warn", "cloud: "+err.Error())
	}
}

// cloudCopyOf describes the copy a name stands for, by the snapshot here it is
// of. Zero when the name is not a snapshot's.
func (d *Daemon) cloudCopyOf(remoteName string) store.CloudCopy {
	gameID, _, snapID, ok := snapshot.ParseExportEntryName(remoteName)
	if !ok {
		return store.CloudCopy{}
	}
	c := store.CloudCopy{RemoteName: remoteName, GameID: gameID, Kind: store.CopyAuto}
	if snap, err := d.Store.GetSnapshot(snapID); err == nil && snap.GameID == gameID {
		c.Kind = store.CopyKind(snap)
		c.MadeBy = cloud.DeviceKey(snap.MadeBy)
	}
	return c
}

// copyIsUp settles a copy that is in the cloud now: it is owed no longer, and
// if it is this device's save, the cloud is told so. A copy kept before a
// restore uploads the same way and is not.
func (d *Daemon) copyIsUp(remoteName string) {
	_ = d.Store.ForgetCloudRetry(remoteName)
	gameID, _, snapID, ok := snapshot.ParseExportEntryName(remoteName)
	if !ok {
		return
	}
	d.cloudRd.heads.Lock()
	rec, _, err := d.Store.GetCloudHead(gameID)
	d.cloudRd.heads.Unlock()
	if err == nil && announcedAs(rec) == snapID {
		_ = d.publishHead(gameID)
	}
}

// Where the cloud stands with a snapshot another device took.
type mirrored int

const (
	copyMissing mirrored = iota // nobody else is sending it
	copyThere                   // there already
	copyComing                  // the device that took it backs up here too
)

// mirroredCopy says whether a paired device's snapshot, kept here by a sync,
// still needs sending. Where both devices back up to the same place, the one
// that took it sends it itself, under this very name. Sent from here as well it
// went up twice for nothing, and Google Drive, where any number of files can
// have one name, kept both.
//
// A device that backs up here announces its saves here (cloud.Head). Such a one
// is given mirrorWait to send its snapshot.
func (d *Daemon) mirroredCopy(c store.CloudCopy, files []cloud.CloudFile) mirrored {
	_, branch, snapID, _ := snapshot.ParseExportEntryName(c.RemoteName)
	if d.snapshotListed(files, c.GameID, branch, snapID) {
		return copyThere
	}
	if !backsUpHere(files, c.MadeBy) {
		return copyMissing
	}
	pending, err := d.Store.CloudRetries()
	if err != nil {
		return copyMissing
	}
	for _, p := range pending {
		if p.RemoteName == c.RemoteName && time.Since(time.UnixMilli(p.FailedAtMs)) < mirrorWait {
			return copyComing
		}
	}
	return copyMissing
}

// lookForMirrored is mirroredCopy by a listing of its own. One that cannot be
// had says nothing against sending it.
func (d *Daemon) lookForMirrored(c store.CloudCopy) mirrored {
	files, err := d.Cloud.List()
	if err != nil {
		return copyMissing
	}
	return d.mirroredCopy(c, files)
}

// backsUpHere reports whether a listing has an announcement from a device, of
// whichever game: cloud backup is for all of a device's games or none.
func backsUpHere(files []cloud.CloudFile, deviceKey string) bool {
	for _, f := range files {
		if _, dev, _, ok := cloud.ParseHeadFileName(f.Name); ok && dev == deviceKey {
			return true
		}
	}
	return false
}

// snapshotListed reports whether a listing has a copy of a snapshot, under any
// id the game goes by.
func (d *Daemon) snapshotListed(files []cloud.CloudFile, gameID, branch, snapID string) bool {
	names := map[string]bool{}
	for _, id := range d.linkedTo(gameID) {
		names[cloudSnapshotName(id, branch, snapID)] = true
	}
	for _, f := range files {
		if names[f.Name] {
			return true
		}
	}
	return false
}

// linkedTo is every id a game goes by: its own, and the ones other devices
// have it under.
func (d *Daemon) linkedTo(gameID string) []string {
	if ids, err := d.Store.LinkedGameIDs(gameID); err == nil && len(ids) > 0 {
		return ids
	}
	return []string{gameID}
}

// headFile is a device's announcement for a game, as a listing shows it.
type headFile struct {
	name string
	at   int64 // Unix milliseconds
}

// newestHeads picks each device's latest announcement for a game out of a
// listing, by the device's key.
func newestHeads(files []cloud.CloudFile, ids []string) map[string]headFile {
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	heads := map[string]headFile{}
	for _, f := range files {
		gameID, dev, at, ok := cloud.ParseHeadFileName(f.Name)
		if ok && wanted[gameID] && at > heads[dev].at {
			heads[dev] = headFile{name: f.Name, at: at}
		}
	}
	return heads
}

// copyLimits is how many copies of each kind this device keeps in the cloud for
// one branch of a game; 0 keeps them all.
type copyLimits struct{ auto, safety, manual int }

// copyLimitsFor turns the setting into a game's limits. Counted per branch and
// kind, as the snapshots kept here are (store.SnapshotsBeyondRetentionByKind).
//
// The setting stands in for the game's own number of automatic ones, so asking
// for that same number, or more, deletes nothing. Those somebody takes follow
// the game's own limit for them, which keeps them all unless one is set.
func copyLimitsFor(keep int, game store.Game) copyLimits {
	if keep < 0 {
		return copyLimits{}
	}
	auto := max(0, game.MaxSnapshots)
	if keep > 0 {
		auto = keep
	}
	return copyLimits{auto: auto, safety: store.SafetySnapshotLimit(auto), manual: max(0, game.MaxManualSnapshots)}
}

func (l copyLimits) of(kind string) int {
	switch kind {
	case store.CopyAuto:
		return l.auto
	case store.CopySafety:
		return l.safety
	}
	return l.manual
}

// TidyCloudCopiesOf deletes this device's copies of one game that are past the
// limits, after an upload. What cannot be done now is done after the next one.
func (d *Daemon) TidyCloudCopiesOf(gameID string) {
	settings, err := d.Store.GetSettings()
	if err != nil {
		return
	}
	game, err := d.Store.GetGame(gameID)
	if err != nil || copyLimitsFor(settings.CloudKeep, game) == (copyLimits{}) {
		return
	}
	cfg, err := d.Store.GetCloudConfig()
	if err != nil || !cloudListable(cfg.Provider) {
		return
	}
	files, err := d.Cloud.List()
	if err != nil {
		return
	}
	if _, err := d.tidyCopies(game, files, settings.CloudKeep); err != nil {
		d.Log.Log("warn", fmt.Sprintf("cloud: older copies of %q were not deleted: %v", game.Name, err))
	}
}

// TidyCloudSoon deletes, for every game, this device's copies that are past the
// limits as they are set now, and tells done how many went and whether that was
// all of them. In the background, waited for by Stop.
func (d *Daemon) TidyCloudSoon(done func(deleted int, all bool)) {
	d.uploads.Add()
	go func() {
		defer d.uploads.Done()
		deleted, all := 0, false
		defer func() { done(deleted, all) }()
		settings, err := d.Store.GetSettings()
		if err != nil {
			return
		}
		games, files, err := d.gamesAndCopies()
		if errors.Is(err, ErrCloudOff) {
			all = true
			return
		}
		if err != nil {
			d.Log.Log("warn", fmt.Sprintf("cloud: older copies were not deleted: %v — each game's go after its next backup", err))
			return
		}
		all = true
		for _, game := range games {
			gone, err := d.tidyCopies(game, files, settings.CloudKeep)
			deleted += gone
			if err != nil {
				all = false
				d.Log.Log("warn", fmt.Sprintf("cloud: older copies of %q were not deleted: %v", game.Name, err))
			}
		}
	}()
}

// ErrCloudOff is why nothing can be said about what is in the cloud while cloud
// backup is off.
var ErrCloudOff = errors.New("cloud backup is off")

// CloudTidyPlan says how many copies this device would delete from the cloud,
// and how large they are together, with CloudKeep set to keep. Nothing is
// deleted. Chosen by what the clean-up itself uses, so that somebody about to
// lower the limit is told what will really go.
func (d *Daemon) CloudTidyPlan(keep int) (copies int, bytes int64, err error) {
	games, files, err := d.gamesAndCopies()
	if err != nil {
		return 0, 0, err
	}
	for _, game := range games {
		past, err := d.copiesPast(game, files, copyLimitsFor(keep, game))
		if err != nil {
			return 0, 0, err
		}
		for _, c := range past {
			copies++
			for _, f := range c.files {
				bytes += f.SizeBytes
			}
		}
	}
	return copies, bytes, nil
}

// gamesAndCopies is every game tracked here and everything in the cloud. No
// files, and no error, where the cloud only takes them (a webhook).
func (d *Daemon) gamesAndCopies() ([]store.Game, []cloud.CloudFile, error) {
	cfg, err := d.Store.GetCloudConfig()
	if err != nil {
		return nil, nil, err
	}
	if !cloud.Ready(cfg) {
		return nil, nil, ErrCloudOff
	}
	if !cloudListable(cfg.Provider) {
		return nil, nil, nil
	}
	games, err := d.Store.ListGames()
	if err != nil {
		return nil, nil, err
	}
	files, err := d.Cloud.List()
	return games, files, err
}

// tidyCopies deletes one game's copies that are past the limits, and reports
// how many went.
func (d *Daemon) tidyCopies(game store.Game, files []cloud.CloudFile, keep int) (int, error) {
	// One at a time: two uploads ending together would choose the same copies,
	// and the second would fail to delete what is gone.
	d.tidyMu.Lock()
	defer d.tidyMu.Unlock()
	past, err := d.copiesPast(game, files, copyLimitsFor(keep, game))
	if err != nil {
		return 0, err
	}
	gone := 0
	var failed error
	for _, c := range past {
		var errs []error
		for _, f := range c.files {
			errs = append(errs, d.Cloud.Delete(f))
		}
		if err := errors.Join(errs...); err != nil {
			failed = fmt.Errorf("%s: %w", c.name, err)
			continue
		}
		_ = d.Store.ForgetCloudCopy(c.name)
		gone++
	}
	if gone > 0 {
		what := "1 older copy"
		if gone > 1 {
			what = fmt.Sprintf("%d older copies", gone)
		}
		d.Log.Log("info", fmt.Sprintf("cloud: deleted %s of %q this device had sent", what, game.Name))
	}
	return gone, failed
}

// cloudCopy is one snapshot in the cloud as the clean-up sees it.
type cloudCopy struct {
	name, snapID string
	at           int64             // when the snapshot was taken
	files        []cloud.CloudFile // more than one where names can repeat (Google Drive)
}

// copiesPast chooses the copies of a game past the limits, deleting nothing.
//
// Only this device's: the ones it has written down, and any of a snapshot it
// took and still holds. One it sent of another device's snapshot is that
// device's to look after once it backs the game up here itself.
//
// Never the copy some device's save is at, this one's included. It is what a
// device switched on later is brought up to date from, and after somebody puts
// an old snapshot back, or has not played for a while, it is not among the
// newest. Never one of a snapshot pinned here, which takes no place in the
// limits either, as here.
func (d *Daemon) copiesPast(game store.Game, files []cloud.CloudFile, limits copyLimits) ([]*cloudCopy, error) {
	if limits == (copyLimits{}) || len(files) == 0 {
		return nil, nil
	}
	sent, err := d.Store.CloudCopies(game.ID)
	if err != nil {
		return nil, err
	}
	held, err := d.snapshotsByCopyName(game.ID)
	if err != nil {
		return nil, err
	}
	heads := newestHeads(files, d.linkedTo(game.ID))

	byName := map[string]*cloudCopy{}
	kinds := map[string][]*cloudCopy{} // branch and kind → copies
	for _, f := range files {
		gameID, branch, snapID, ok := snapshot.ParseExportEntryName(f.Name)
		if !ok || gameID != game.ID {
			continue
		}
		if c := byName[f.Name]; c != nil {
			c.files = append(c.files, f)
			continue
		}
		c, mine := sent[f.Name]
		if snap, here := held[f.Name]; here {
			if snap.Pinned {
				continue
			}
			c.Kind = store.CopyKind(snap)
			mine = mine || takenHere(snap)
		}
		// When the snapshot was taken, not when it reached the cloud: one that
		// could not be sent for a day is a day old, not the newest.
		at := snapMillis(snapID)
		if at == 0 {
			at = stampMillis(f.CreatedTime)
		}
		if !mine || (c.MadeBy != "" && heads[c.MadeBy].at >= at) {
			continue
		}
		seen := &cloudCopy{name: f.Name, snapID: snapID, at: at, files: []cloud.CloudFile{f}}
		byName[f.Name] = seen
		kinds[branch+"\x00"+c.Kind] = append(kinds[branch+"\x00"+c.Kind], seen)
	}

	var past []*cloudCopy
	for key, copies := range kinds {
		_, kind, _ := strings.Cut(key, "\x00")
		limit := limits.of(kind)
		if limit <= 0 || len(copies) <= limit {
			continue
		}
		sort.Slice(copies, func(i, j int) bool { return copies[i].at > copies[j].at })
		past = append(past, copies[limit:]...)
	}
	if len(past) == 0 {
		return nil, nil
	}
	inUse, err := d.savesInUse(game, heads)
	if err != nil {
		return nil, err
	}
	out := past[:0]
	for _, c := range past {
		if !inUse[c.snapID] {
			out = append(out, c)
		}
	}
	return out, nil
}

// takenHere reports whether a snapshot is this device's own, rather than one of
// a paired device's or one brought in from a backup file or the cloud.
func takenHere(snap store.Snapshot) bool {
	return snap.MadeBy == "" && !strings.HasPrefix(snap.Comment, mirrorPrefix) && snap.Comment != importedComment
}

// snapshotsByCopyName is every snapshot held here of a game, by the name its
// copy has in the cloud.
func (d *Daemon) snapshotsByCopyName(gameID string) (map[string]store.Snapshot, error) {
	branches, err := d.Store.ListBranches(gameID)
	if err != nil {
		return nil, err
	}
	held := map[string]store.Snapshot{}
	for _, branch := range branches {
		snaps, err := d.Store.ListSnapshots(gameID, branch)
		if err != nil {
			return nil, err
		}
		for _, snap := range snaps {
			held[cloudSnapshotName(gameID, branch, snap.ID)] = snap
		}
	}
	return held, nil
}

// savesInUse is every snapshot some device's save is at now: this device's by
// its own record, the others' by what they announce in the cloud.
//
// An announcement that cannot be read is an error. It may name the very copy
// about to be deleted.
func (d *Daemon) savesInUse(game store.Game, heads map[string]headFile) (map[string]bool, error) {
	settings, err := d.Store.GetSettings()
	if err != nil {
		return nil, err
	}
	d.cloudRd.heads.Lock()
	rec, _, err := d.Store.GetCloudHead(game.ID)
	d.cloudRd.heads.Unlock()
	if err != nil {
		return nil, err
	}
	// Published too: until the newest save is up, it is the one other devices
	// are told of.
	inUse := map[string]bool{rec.Snapshot: true, announcedAs(rec): true, rec.Published: true}
	for dev, h := range heads {
		if dev == cloud.DeviceKey(settings.NodeID) {
			continue
		}
		head, err := d.readHead(h.name)
		if err != nil {
			return nil, fmt.Errorf("could not read which save another device is at: %w", err)
		}
		inUse[head.Snapshot] = true
	}
	return inUse, nil
}

// CloudWants returns which of the snapshots held here of a game belong in the
// cloud under the limits: what "Upload what's missing" sends, and what is still
// worth sending after an outage. The rest would go up only to be deleted.
func (d *Daemon) CloudWants(game store.Game) (func(snapID string) bool, error) {
	settings, err := d.Store.GetSettings()
	if err != nil {
		return nil, err
	}
	limits := copyLimitsFor(settings.CloudKeep, game)
	branches, err := d.Store.ListBranches(game.ID)
	if err != nil {
		return nil, err
	}
	past := map[string]bool{}
	for _, branch := range branches {
		snaps, err := d.Store.ListSnapshots(game.ID, branch) // newest first
		if err != nil {
			return nil, err
		}
		n := map[string]int{}
		for _, snap := range snaps {
			if snap.Pinned {
				continue
			}
			kind := store.CopyKind(snap)
			n[kind]++
			past[snap.ID] = limits.of(kind) > 0 && n[kind] > limits.of(kind)
		}
	}
	d.cloudRd.heads.Lock()
	rec, _, err := d.Store.GetCloudHead(game.ID)
	d.cloudRd.heads.Unlock()
	if err != nil {
		return nil, err
	}
	delete(past, rec.Snapshot)
	return func(snapID string) bool { return !past[snapID] }, nil
}
