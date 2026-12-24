package syncengine

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// Which save a device is at, told to the devices it syncs with.
//
// Each device keeps, per game, the snapshot its save is and the saves that one
// carries on from (store.CloudHead). It was kept for the cloud alone, and a
// direct sync neither read it nor moved it. Two devices that are paired and
// also share a cloud were told wrong things both ways:
//
//   - A device that took a save by syncing went on saying its save was the one
//     from before. The next one made there did not name the save it carried on
//     from, so the first device, finding it in the cloud while the second was
//     off, asked whether to replace progress nobody had made.
//   - A device that took a save from the cloud and played on met the other one
//     with the base of their last direct sync. Both differed from it, and a
//     conflict was raised over a save only one of them had changed.
//
// So the record goes with the manifest. Found holding the same files as the
// peer, this device takes over the peer's record: its save is that save
// (noteSameSave). And found differing, with the base behind both, the records
// say whether one of the two is simply the save the other carried on from
// (carriedOn) — a state both have held, which is what a merge base is.

// SaveRecord is a device's record of one game's save, as sent to a peer.
// Absent from a peer that predates it, or has no record.
type SaveRecord struct {
	Snapshot string   `json:"snapshot"`
	Since    string   `json:"since"`
	Chain    []string `json:"chain"` // oldest first, ending at Snapshot
	// Exact says the save as served is that snapshot, file for file, in every
	// location the game has there. Without it the save carries on from
	// Snapshot but has changed since: played on and not snapshotted yet, or
	// merged with another device's.
	Exact bool `json:"exact,omitempty"`
	// PutBack says somebody put this save back from the history there
	// (store.CloudHead.PutBack).
	PutBack bool `json:"putBack,omitempty"`
	// Comment is Snapshot's: which device's it is, for the copy kept of it. The
	// newest snapshot there is often another, the copy kept of the save it
	// replaced.
	Comment string `json:"comment,omitempty"`
	// Makers is which device made the snapshots in Chain
	// (store.CloudHead.Makers). Absent from a peer that predates it.
	Makers map[string]string `json:"makers,omitempty"`
}

// snapshotID is what a snapshot id looks like. A peer's record is written to
// this device's own and makes a file name in the cloud, so anything else in
// one is refused.
var snapshotID = regexp.MustCompile(`^snap_[0-9]{1,19}$`)

// maxPeerChain bounds how much of a peer's chain is read. The chains kept are
// shorter (cloud.MaxHeadChain).
const maxPeerChain = 256

// usable reports whether a peer's record can be taken at its word.
func (r *SaveRecord) usable() bool {
	if r == nil || len(r.Chain) > maxPeerChain || len(r.Makers) > maxPeerChain+1 || !snapshotID.MatchString(r.Snapshot) {
		return false
	}
	for _, maker := range r.Makers {
		if len(maker) > 64 {
			return false
		}
	}
	for _, id := range r.Chain {
		if !snapshotID.MatchString(id) {
			return false
		}
	}
	return true
}

func (r *SaveRecord) carriesOnFrom(snapID string) bool {
	return store.CloudHead{Snapshot: r.Snapshot, Chain: r.Chain}.CarriesOnFrom(snapID)
}

// SaveRecordFor is the record to send with a manifest just built for a peer,
// or nil when there is none. whole says the manifest covers every location
// the game has here; a save described in part is not said to be a snapshot.
func (e *Engine) SaveRecordFor(gameID string, served delta.Manifest, whole bool) *SaveRecord {
	rec, ok, err := e.Store.GetCloudHead(gameID)
	if err != nil || !ok || rec.Snapshot == "" {
		return nil
	}
	comment := ""
	if snap, err := e.Store.GetSnapshot(rec.Snapshot); err == nil {
		comment = snap.Comment
	}
	return &SaveRecord{
		Snapshot: rec.Snapshot, Since: rec.Since, Chain: rec.Chain, PutBack: rec.PutBack, Comment: comment,
		Exact: whole && e.saveIs(gameID, rec.Snapshot, served), Makers: rec.Makers,
	}
}

// saveIs reports whether a save, read in every location, holds exactly the
// files a snapshot recorded — as this device's exclusion rules see both. A
// snapshot from before files were recorded, or one not held here, is never a
// match.
func (e *Engine) saveIs(gameID, snapID string, m delta.Manifest) bool {
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return false
	}
	rules := e.rulesFor(gameID)
	m = filterManifest(m, rules)
	// Asked on every manifest served, so a match is remembered: as long as the
	// save, the snapshot and the rules are the same, so is the answer. Only a
	// match is: what a snapshot holds is recorded just after the snapshot is.
	key := snapID + "\x00" + m.ContentHash() + "\x00" + e.IgnoreText(game)
	e.saveIsMu.Lock()
	known := e.saveIsKnown[gameID] == key
	e.saveIsMu.Unlock()
	if known {
		return true
	}

	recorded, err := e.Store.SnapshotFiles(snapID)
	if err != nil {
		return false
	}
	count := 0
	for _, f := range recorded {
		if excluded(rules, f.Path) {
			continue
		}
		count++
		if now, ok := m.Root(f.Root).Files[f.Path]; !ok || now.Hash != f.Hash {
			return false
		}
	}
	held := len(m.Files)
	for _, root := range m.Extra {
		held += len(root.Files)
	}
	if count == 0 || count != held {
		return false
	}
	e.saveIsMu.Lock()
	if e.saveIsKnown == nil {
		e.saveIsKnown = map[string]string{}
	}
	e.saveIsKnown[gameID] = key
	e.saveIsMu.Unlock()
	return true
}

// anotherSave reports whether the save a peer says is snapshot snapID is not
// the one this device knows by that id, where the records do not say who made
// it (store.OthersSnapshot).
//
// An id is the millisecond a snapshot was taken in, and two devices can each
// take one in the same: they do it a moment after a change, and the same save
// location added on both is one change. Each then found the other at a save
// its own carried on from. A file the other had and this one had never seen
// read as deleted here, and this device had it deleted there; a save played on
// elsewhere was replaced without a word.
//
// So the peer's files are held against what was kept here under the id: one
// that is not among them, or not in that version, this device never held. One
// kept here that the peer does not send says nothing, as its rules can leave
// it out. Nor does an id nothing is kept under any more.
//
// The copy a sync kept here (recordMirrorSnapshot) counts as well. It can be
// of what the sync made of two saves, and then differ without there being
// another one; but it is all a third device has to go by. Left out, one that
// had taken the first save took the second for what its own carried on from,
// and put it back over it, on the very device where somebody had just answered
// that the second one stays. Not known is asked.
func (e *Engine) anotherSave(gameID, snapID string, theirs delta.Manifest) bool {
	if e.saveIs(gameID, snapID, theirs) {
		return false
	}
	snap, err := e.Store.GetSnapshot(snapID)
	if err != nil {
		return false
	}
	recorded, err := e.Store.SnapshotFiles(snapID)
	if err != nil {
		return false
	}
	if len(recorded) == 0 {
		// Of a snapshot of nothing no files are recorded either.
		if n, err := snapshot.ArchiveFileCount(snap.ZipPath); err != nil || n > 0 {
			return false
		}
	}
	type place struct{ root, path string }
	kept := make(map[place]string, len(recorded))
	for _, f := range recorded {
		kept[place{f.Root, delta.NormalizeRelPath(f.Path)}] = f.Hash
	}
	unknown := func(root string, files map[string]delta.FileEntry) bool {
		for p, f := range files {
			if kept[place{root, p}] != f.Hash {
				return true
			}
		}
		return false
	}
	if unknown(delta.PrimaryRoot, theirs.Files) {
		return true
	}
	for name, root := range theirs.Extra {
		if unknown(name, root.Files) {
			return true
		}
	}
	return false
}

// SaveIs is saveIs for the daemon.
func (e *Engine) SaveIs(gameID, snapID string, m delta.Manifest) bool {
	return e.saveIs(gameID, snapID, m)
}

// wholeSave reads every location of a game's save here, as this device's rules
// see it. ok is false when one of them could not be read. writing is for a
// caller that holds the game's write gate, which reading would wait on.
func (e *Engine) wholeSave(ctx context.Context, game store.Game, writing bool) (m delta.Manifest, ok bool) {
	paths, err := e.Store.GameRootPaths(game.ID)
	if err != nil {
		return m, false
	}
	if !writing {
		done, err := e.Reading(ctx, game.ID)
		if err != nil {
			return m, false
		}
		defer done()
	}
	m, failures, err := delta.BuildMultiManifest(game.SavePath, paths)
	if err != nil || len(failures) > 0 {
		return m, false
	}
	return filterManifest(m, e.rulesFor(game.ID)), true
}

// sameSave reports whether two saves hold the same files in the same
// locations.
func sameSave(a, b delta.Manifest) bool {
	if !sameFiles(a, b) || len(a.Extra) != len(b.Extra) {
		return false
	}
	for name, root := range a.Extra {
		other, ok := b.Extra[name]
		if !ok || !sameFiles(delta.Manifest{Files: root.Files}, delta.Manifest{Files: other.Files}) {
			return false
		}
	}
	return true
}

// carriedOn looks for the merge base of two saves in what the devices say of
// them: the peer's, when this device's carries on from it, or this device's,
// when the peer's does. ok is false when neither does, and the two are judged
// as they always were.
//
// The one behind has to be exactly the snapshot the other names. A change made
// since is one the other device has never seen, and then both have moved.
//
// A save somebody put back is left out. The other device carried on from it
// too, if it is old enough, but going back to it was a decision, made after;
// read as merely behind, it would be undone without a word. Nor is the peer
// behind at a save from before the two last synced: it had what came after,
// and is back at this one some other way than by never having moved. And
// nothing is said by an id two saves go by (store.OthersSnapshot, anotherSave).
//
// local and remote are filtered by this device's rules, as the rest of the
// sync compares them.
func (e *Engine) carriedOn(ctx context.Context, game store.Game, local delta.Manifest, remote delta.Manifest, peer Peer, theirs *SaveRecord) (base delta.Manifest, whose string, ok bool) {
	if !theirs.usable() {
		return base, "", false
	}
	ours, found, err := e.Store.GetCloudHead(game.ID)
	if err != nil || !found || ours.Snapshot == "" {
		return base, "", false
	}
	if theirs.Exact && ours.CarriesOnFrom(theirs.Snapshot) {
		if store.OthersSnapshot(theirs.Snapshot, ours.Makers, theirs.Makers) || e.anotherSave(game.ID, theirs.Snapshot, remote) {
			return base, "", false
		}
		if !theirs.PutBack && e.sinceTracked(game.ID, theirs.Snapshot) && e.sinceSynced(game.ID, peer.ID, theirs.Snapshot) {
			return remote, "theirs", true
		}
	}
	if !ours.PutBack && theirs.carriesOnFrom(ours.Snapshot) && !store.OthersSnapshot(ours.Snapshot, ours.Makers, theirs.Makers) {
		whole, read := e.wholeSave(ctx, game, false)
		// Read again, so it must still be what this sync is comparing.
		if read && sameFiles(whole, local) && e.saveIs(game.ID, ours.Snapshot, whole) {
			return whole, "ours", true
		}
	}
	return base, "", false
}

// sinceTracked reports whether a snapshot was taken since the game last forgot
// what it agreed with its peers, at an untrack (store.SyncForgottenAt). The
// snapshots from before are kept, and the record can start again from one of
// them — but the folder may have changed while nothing tracked it, and a file
// removed then is not a deletion to pass on (HeldState has the same rule).
func (e *Engine) sinceTracked(gameID, snapID string) bool {
	forgotten := e.Store.SyncForgottenAt(gameID)
	if forgotten.IsZero() {
		return true
	}
	ms, ok := snapshotMillis(snapID)
	return ok && ms > forgotten.UnixMilli()
}

// sinceSynced reports whether a snapshot was taken since this device and a
// peer last synced the game. The two clocks can differ, and a snapshot taken
// just after the sync on a device whose clock runs behind is then not counted:
// the two are asked, as they were before there were records.
func (e *Engine) sinceSynced(gameID, peerID, snapID string) bool {
	stamps, err := e.Store.GameLastSynced(gameID)
	if err != nil {
		return false
	}
	last := stamps[peerID]
	if last == "" {
		return true
	}
	at, err := time.Parse(time.RFC3339, last)
	if err != nil {
		return false
	}
	ms, ok := snapshotMillis(snapID)
	return ok && ms > at.UnixMilli()
}

// snapshotMillis is when a snapshot was taken, which is what its id says.
func snapshotMillis(snapID string) (int64, bool) {
	ms, err := strconv.ParseInt(strings.TrimPrefix(snapID, "snap_"), 10, 64)
	return ms, err == nil
}

// bankCarriedOn records the base carriedOn found, for the main save folder and
// every other location the two share, with the files it holds as what both
// have held. A location whose base is already one of the two sides is left
// alone: it says which side moved as it is.
//
// The record of shared files is not touched while the game is held as emptied,
// for the reason the push proof gives (SyncWithPeer). generations is which
// folder each location was in when the records were read.
func (e *Engine) bankCarriedOn(gameID string, peer Peer, local, remote, base delta.Manifest, shared []sharedRoot, generations map[string]int64) (agreed string) {
	_, held, err := e.Store.GetDeletionHold(gameID)
	held = held || err != nil

	agreed = e.Store.GetAgreedHash(gameID, peer.ID)
	if agreed != local.ManifestHash() && agreed != remote.ManifestHash() {
		agreed = base.ManifestHash()
		if !held {
			e.persistLineage(gameID, peer.ID, base, base)
		}
		_ = e.Store.SetAgreedHash(gameID, peer.ID, agreed)
	}

	rules := e.rulesFor(gameID)
	for _, sr := range shared {
		root := base.Root(sr.root.Name)
		theirs := filterManifest(sr.remote, rules).RootHash(delta.PrimaryRoot)
		hash := base.RootHash(sr.root.Name)
		was := e.Store.GetAgreedHashForRoot(gameID, peer.ID, sr.root.Name)
		if was == theirs || was == hash {
			continue
		}
		side := delta.Manifest{Files: root.Files, Dirs: root.Dirs}
		files, dirs := e.rootLineagePaths(gameID, peer.ID, sr.root.Name, side, side)
		if held {
			var err error
			if files, dirs, err = e.Store.GetSyncStateForRoot(gameID, peer.ID, sr.root.Name); err != nil {
				continue
			}
		}
		if _, err := e.Store.CommitRefreshedRootLineage(gameID, peer.ID, sr.root.Name, generations[sr.root.Name], files, dirs, hash); err != nil {
			e.Log("warn", fmt.Sprintf("recording what the %q location shares with %s failed: %v", sr.root.Name, peer.Name, err))
		}
	}
	return agreed
}

// noteSameSave takes over the peer's record of its save once this device is
// found holding the same files: the save here is that one now, whoever made
// it, and carries on from what the peer says it does.
//
// Found by comparing rather than by how the sync went. A sync that took
// everything ends here, and so does one that merged, the next time round; a
// location only one of the devices has, or a file that could not be written
// here, and the saves are not the same one.
//
// writing is as in wholeSave.
func (e *Engine) noteSameSave(ctx context.Context, gameID string, peer Peer, remoteData ManifestResponse, writing bool) {
	theirs := remoteData.SaveRecord
	if e.TakeSaveRecord == nil || !theirs.usable() || !theirs.Exact {
		return
	}
	game, err := e.Store.GetGame(gameID)
	if err != nil || game.ActiveBranch != remoteData.ActiveBranch {
		return
	}
	ours, _, err := e.Store.GetCloudHead(gameID)
	if err != nil || ours.Snapshot == theirs.Snapshot {
		return
	}
	// Two snapshots found to hold the same files always will, so the pair is
	// looked at once rather than on every sync.
	pair := ours.Snapshot + " " + theirs.Snapshot
	e.saveIsMu.Lock()
	seen := e.samePairs[gameID] == pair
	e.saveIsMu.Unlock()
	if seen {
		return
	}

	here, ok := e.wholeSave(ctx, game, writing)
	if !ok || !sameSave(here, filterManifest(remoteData.Manifest, e.rulesFor(gameID))) {
		return
	}
	// The same files under two names, when the save here is this device's own
	// snapshot as well: then both are what it carries on from.
	both := ours.Snapshot != "" && e.saveIs(gameID, ours.Snapshot, here)
	e.TakeSaveRecord(gameID, ours.Snapshot, *theirs, both)
	if !both {
		e.keepCopyLater(ctx, gameID, game, peer, remoteData, writing)
	}
	if both {
		e.saveIsMu.Lock()
		if e.samePairs == nil {
			e.samePairs = map[string]string{}
		}
		e.samePairs[gameID] = pair
		e.saveIsMu.Unlock()
	}
}

// keepCopyLater keeps the copy of the peer's snapshot that taking its save did
// not: the save came before the peer had one of it, or by deleting files here
// and fetching none.
func (e *Engine) keepCopyLater(ctx context.Context, gameID string, game store.Game, peer Peer, remoteData ManifestResponse, writing bool) {
	snap, ok := mirrorOf(remoteData)
	if !ok {
		return
	}
	if _, err := e.Store.GetSnapshot(snap.ID); err == nil {
		return
	}
	if !writing {
		done, err := e.Reading(ctx, gameID)
		if err != nil {
			return
		}
		defer done()
	}
	e.recordMirrorSnapshot(gameID, game, peer, snap, e.mirrorComment(peer, snap), remoteData, false)
	e.notifySyncConfirmed(gameID) // the history has changed
}

// mirrorOf is the peer's snapshot its save is, for the copy kept here to go by
// the same name. ok is false when its save is none of them: it has changed
// since the newest, and the copy is kept once there is one of it
// (keepCopyLater).
//
// Its newest used to be taken for it. Straight after somebody there went back
// to an older save, the newest is the copy kept of the one they left — and the
// save they went back to was kept here under that name, then sent up over the
// real one where the two share a cloud: the only backup of the save they had
// just left. The record says which it is. A peer without one is taken at its
// newest, as before.
func mirrorOf(remoteData ManifestResponse) (SnapshotInfo, bool) {
	latest := remoteData.LatestSnapshot
	r := remoteData.SaveRecord
	if r.usable() && !r.Exact {
		return SnapshotInfo{}, false
	}
	if r.usable() && r.Exact && (latest == nil || latest.ID != r.Snapshot) {
		ms, _ := snapshotMillis(r.Snapshot)
		return SnapshotInfo{ID: r.Snapshot, Comment: r.Comment, Timestamp: time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")}, true
	}
	if latest == nil {
		return SnapshotInfo{}, false
	}
	return *latest, true
}

// isMirror reports whether the files just kept under a peer's snapshot's name
// are that snapshot's: the peer said its save is exactly that one, and these
// are the files it served. Not after a sync that took some files and kept
// others, whose result is nobody's snapshot. A peer that sends no record is
// believed, as it always was.
func (e *Engine) isMirror(gameID, snapID string, captured []store.CapturedFile, remoteData ManifestResponse) bool {
	r := remoteData.SaveRecord
	if r == nil {
		return true
	}
	if !r.usable() || !r.Exact || r.Snapshot != snapID {
		return false
	}
	rules := e.rulesFor(gameID)
	served := filterManifest(remoteData.Manifest, rules)
	kept := 0
	for _, f := range captured {
		if excluded(rules, f.Path) {
			continue
		}
		kept++
		if now, ok := served.Root(f.Root).Files[f.Path]; !ok || now.Hash != f.Hash {
			return false
		}
	}
	total := len(served.Files)
	for _, root := range served.Extra {
		total += len(root.Files)
	}
	return kept == total
}
