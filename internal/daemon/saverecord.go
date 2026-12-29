package daemon

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/opensave/opensave/internal/cloud"
	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// The record of which save each game is at (store.CloudHead), as it moves when
// the save changes by something other than a snapshot or a restore here:
// taken from a paired device by a direct sync, or from the cloud. Snapshots and
// restores are in cloudsync.go, and what paired devices do with each other's
// records in syncengine/saverecord.go.

// takeSaveRecord records that the game's save was found to be the one a paired
// device describes. was is the snapshot it was taken for before: a snapshot
// taken here since is newer than what was found, and stands.
//
// both says the save is still that snapshot too, the same files kept on each
// device under an id of its own. It keeps its name here, where the snapshot
// is, and carries on from the other's as well.
func (d *Daemon) takeSaveRecord(gameID, was string, theirs syncengine.SaveRecord, both bool) {
	game, err := d.Store.GetGame(gameID)
	if err != nil {
		return
	}
	d.cloudRd.heads.Lock()
	rec, _, err := d.Store.GetCloudHead(gameID)
	if err != nil || rec.Snapshot != was {
		d.cloudRd.heads.Unlock()
		return
	}
	if both {
		own := rec.Chain
		if theirs.PutBack {
			own = nil // going back there started again, and this is that save
		}
		rec.Chain = joinChains(rec.Snapshot, theirs.Chain, own, []string{theirs.Snapshot, announcedAs(rec)})
		rec.PutBack = rec.PutBack || theirs.PutBack
		makers := maps.Clone(theirs.Makers)
		if makers == nil {
			makers = map[string]string{}
		}
		maps.Copy(makers, rec.Makers)
		rec.Makers = makers
	} else {
		rec.Snapshot = theirs.Snapshot
		rec.Since = theirs.Since
		if stampMillis(rec.Since) == 0 {
			rec.Since = nowStamp()
		}
		rec.File = cloudSnapshotName(gameID, game.ActiveBranch, theirs.Snapshot)
		rec.Chain = joinChains(theirs.Snapshot, theirs.Chain)
		rec.PutBack = theirs.PutBack
		rec.Makers = theirs.Makers
	}
	err = d.Store.SetCloudHead(rec)
	d.cloudRd.heads.Unlock()
	if err != nil {
		d.Log.Log("warn", fmt.Sprintf("could not record which save %q is at: %v", game.Name, err))
		return
	}
	// Offered from the cloud and arrived by itself, or with more on top.
	for _, o := range d.CloudOffers() {
		if o.GameID == gameID && rec.CarriesOnFrom(o.SnapshotID) {
			d.dropCloudOffers(gameID)
		}
	}
	if !both && d.alreadyUploaded(gameID, rec) {
		d.uploads.Add()
		go func() {
			defer d.uploads.Done()
			_ = d.publishHead(gameID)
		}()
	}
}

// alreadyUploaded reports whether the snapshot a record names is kept here and
// has gone up to the cloud. The copy a sync keeps goes up as soon as it is
// made, which can be before the record moves to it; the upload then found
// another save recorded, and announced nothing. One still owed announces
// itself when it is up, and one not kept here waits for the next check, which
// sees what the cloud holds.
func (d *Daemon) alreadyUploaded(gameID string, rec store.CloudHead) bool {
	cfg, err := d.Store.GetCloudConfig()
	if err != nil || !cloud.Ready(cfg) || !cloudListable(cfg.Provider) {
		return false
	}
	snap, err := d.Store.GetSnapshot(rec.Snapshot)
	if err != nil || snap.GameID != gameID {
		return false
	}
	owed, err := d.Store.CloudRetries()
	if err != nil {
		return false
	}
	for _, r := range owed {
		if r.RemoteName == rec.File {
			return false
		}
	}
	return true
}

// forgetSaveRecord records that the game's save is not was any more, and not
// known to be another: it was replaced by a paired device's that came with no
// record. The next snapshot starts a chain of its own.
func (d *Daemon) forgetSaveRecord(gameID, was string) {
	d.cloudRd.heads.Lock()
	defer d.cloudRd.heads.Unlock()
	rec, ok, err := d.Store.GetCloudHead(gameID)
	if err != nil || !ok || rec.Snapshot != was {
		return
	}
	// Since stays a time, so that only saves made from here on are newer.
	rec.Snapshot, rec.File, rec.Chain, rec.PutBack, rec.Since = "", "", nil, false, nowStamp()
	if err := d.Store.SetCloudHead(rec); err != nil {
		d.Log.Log("warn", fmt.Sprintf("could not record that %s is no longer the save of %s: %v", was, gameID, err))
	}
}

// noteTakenFromCloud records that the save here is the one another device
// announced in the cloud, just restored: its save, carrying on from what it
// said it does. makers is as in store.CloudHead; what the cloud holds does not
// say.
//
// The restore recorded it as any restore is (noteRestoreForCloud): put back
// from the history, as of now, carrying on from nothing. That is right for a
// person going back to an old save. Said of a save that only travelled, it hid
// the next one its device made if that was snapshotted before this one had
// arrived, and asked about a save that carries on from it.
func (d *Daemon) noteTakenFromCloud(gameID, snapID string, chain []string, makers map[string]string) {
	d.cloudRd.heads.Lock()
	defer d.cloudRd.heads.Unlock()
	rec, _, err := d.Store.GetCloudHead(gameID)
	if err != nil || rec.Snapshot != snapID {
		return
	}
	rec.Chain = joinChains(snapID, chain)
	rec.Makers = makers
	rec.PutBack = false
	if ms := snapMillis(snapID); ms > 0 {
		rec.Since = time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
	}
	if err := d.Store.SetCloudHead(rec); err != nil {
		d.Log.Log("warn", fmt.Sprintf("cloud: could not record where %s came from: %v", snapID, err))
	}
}

// noteAsItWas records that the save here is a snapshot again after its files
// were lost, just restored; was is the record from before that. It is as old as
// it was, and carries on from what it did. Recorded as put back from the
// history, as of now, it went before a later save of another device's.
func (d *Daemon) noteAsItWas(gameID, snapID string, was store.CloudHead) {
	if was.Snapshot != snapID {
		at := slices.Index(was.Chain, snapID)
		d.noteTakenFromCloud(gameID, snapID, was.Chain[:at+1], was.Makers)
		return
	}
	d.cloudRd.heads.Lock()
	defer d.cloudRd.heads.Unlock()
	rec, _, err := d.Store.GetCloudHead(gameID)
	if err != nil || rec.Snapshot != snapID {
		return
	}
	rec.Since, rec.Chain, rec.PutBack, rec.Makers = was.Since, was.Chain, was.PutBack, was.Makers
	if err := d.Store.SetCloudHead(rec); err != nil {
		d.Log.Log("warn", fmt.Sprintf("could not record that %s is the save of %s as it was: %v", snapID, gameID, err))
	}
}

// recordImportedFiles records what an archive from another device holds, as
// taking the snapshot here would have. Without it nothing can tell that the
// save is still that snapshot, and a paired device that carried on from it was
// taken to have parted from this one.
func (d *Daemon) recordImportedFiles(snapID, zipPath string) {
	files, err := snapshot.ArchivedFiles(zipPath)
	if err == nil {
		err = d.Store.RecordSnapshotFiles(snapID, files)
	}
	if err != nil {
		d.Log.Log("warn", fmt.Sprintf("could not record what %s holds: %v", snapID, err))
	}
}

// joinChains is the chain of a save that carries on from everything in the
// given ones: each id once, where it came last, the save itself at the end,
// and the newest cloud.MaxHeadChain of them.
func joinChains(snapID string, chains ...[]string) []string {
	var all []string
	for _, c := range chains {
		all = append(all, c...)
	}
	all = append(all, snapID)
	seen := make(map[string]bool, len(all))
	out := make([]string, 0, len(all))
	for i := len(all) - 1; i >= 0 && len(out) < cloud.MaxHeadChain; i-- {
		if id := all[i]; id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}
