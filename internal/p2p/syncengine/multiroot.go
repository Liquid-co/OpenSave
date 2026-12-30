package syncengine

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// Syncing a game's extra save locations.
//
// This runs as its own pass after the primary location has synced, and the
// primary path above is deliberately untouched by it. That is not tidiness:
// the primary path carries every lineage rule this project has had to fix
// more than once, and nearly every game in the world has only that one
// location. Extra locations are new, opt-in, and must not be able to change
// how a single-root game behaves — if this whole file were deleted, every
// existing game would sync exactly as it does today.

// sharedRoot is one extra location both devices have: its name, this
// device's path for it, and what the peer holds there.
type sharedRoot struct {
	root   syncRoot
	remote delta.Manifest
	// unfiltered is remote before this device's exclusion rules.
	unfiltered delta.Manifest
}

// sharedRoots works out which extra locations this sync can actually cover.
//
// Three things must all be true, and each exclusion is a correctness rule
// rather than an optimisation:
//
//   - The peer must have answered with a proto. Without it the peer is on a
//     build that ignores the root name in a block request and would serve the
//     file from its PRIMARY location instead — this side would then write one
//     folder's contents over another.
//   - This device must have a local path for the location. A name learned
//     from a peer but never pointed anywhere has nowhere to write; inventing
//     a path for someone's save data is not this program's decision to make.
//   - The peer must list the location too. If it does not, there is nothing
//     to compare against, and treating "absent" as "empty" would propagate as
//     a deletion of every file in it.
func (e *Engine) sharedRoots(gameID string, remoteData ManifestResponse) []sharedRoot {
	if remoteData.Proto < ProtoMultiRoot {
		return nil
	}
	localPaths, err := e.Store.GameRootPaths(gameID)
	if err != nil || len(localPaths) == 0 {
		return nil
	}

	var out []sharedRoot
	for name, path := range localPaths {
		remoteRoot, ok := remoteData.Manifest.Extra[name]
		if !ok {
			continue
		}
		whole := remoteData.unfiltered.Root(name)
		out = append(out, sharedRoot{
			root:       syncRoot{Name: name, Path: path},
			remote:     manifestOfRoot(remoteRoot),
			unfiltered: delta.Manifest{Files: whole.Files, Dirs: whole.Dirs},
		})
	}
	return out
}

// manifestOfRoot is one save location's part of a manifest as a manifest of its
// own. Its time is that of its own files: the whole game's was used, so a save
// written in the main folder said that this one had been changed as well.
func manifestOfRoot(r delta.RootManifest) delta.Manifest {
	m := delta.Manifest{Files: r.Files, Dirs: r.Dirs}
	for _, f := range r.Files {
		m.LatestMtime = max(m.LatestMtime, f.MtimeMs)
	}
	return m
}

// syncExtraRoots syncs each shared extra location independently.
//
// Independently is the point. A location that disagrees raises a conflict for
// itself and stops there; the others carry on. A config folder both devices
// edited must not hold the save folder hostage, which is what whole-game
// conflict granularity would do.
//
// Failures here never fail the sync as a whole: the primary save has already
// been dealt with by the time this runs, and reporting the game as failed
// because a mods folder was unreadable would be a lie about the thing the
// user actually cares about.
//
// It reports whether both devices hold the same in every one of them now. One
// that failed, waits on a decision, or was only offered to the peer does not
// count.
func (e *Engine) syncExtraRoots(ctx context.Context, gameID string, game store.Game, peer Peer, remoteData ManifestResponse) bool {
	agree := true
	shared := e.sharedRoots(gameID, remoteData)
	e.Store.SettlePutBackElsewhere(gameID, peer.ID, func(root string) bool {
		_, there := remoteData.RootMappedMs[root] // one it cannot read for the moment is still there
		return there || slices.ContainsFunc(shared, func(sr sharedRoot) bool { return sr.root.Name == root })
	})
	for _, sr := range shared {
		same, err := e.syncOneRoot(ctx, gameID, game, peer, sr, remoteData)
		if err != nil {
			e.Log("warn", fmt.Sprintf("could not sync the %q location of %q with %q: %v",
				sr.root.Name, game.Name, peer.Name, err))
		}
		agree = agree && same
	}
	return agree
}

// syncOneRoot reports whether the location is the same on both devices now.
func (e *Engine) syncOneRoot(ctx context.Context, gameID string, game store.Game, peer Peer, sr sharedRoot, remoteData ManifestResponse) (same bool, err error) {
	// Not read part-way through a write (settle.go).
	rules := e.rulesFor(gameID)
	local, err := e.readHeld(ctx, gameID, sr.root.Name, sr.root.Path, rules) // behind.go
	if err != nil {
		return false, fmt.Errorf("read %s: %w", sr.root.Path, err)
	}

	// The game's exclusion rules apply here exactly as they do to the main
	// save folder, and for the same reason: a rule names a file, not the
	// folder it happens to sit in.
	//
	// They were missing, so an exclusion protected the main folder and did
	// nothing for the others — silently, since nothing reports a file that
	// synced. The asymmetry was visible from contentHashOf, which has always
	// filtered every location: the guard hash left an excluded file out while
	// the sync carried it across anyway.
	remote := sr.remote
	unfilteredLocal, unfilteredRemote := local, sr.unfiltered
	local = filterManifest(local, rules)
	remote = filterManifest(remote, rules)

	// One file here and a folder holding other files there, or the other way
	// round: nothing is written, and it is said (shape.go).
	if why := shapeClash(LocalShape(sr.root.Path), FileName(sr.root.Path), local.Files,
		remoteData.ExtraShapes[sr.root.Name], remote.Files); why != "" {
		e.noteShapeClash(gameID, game.Name+" ("+sr.root.Name+")", peer, why)
		return false, nil
	}

	if waiting := e.rootConflict(gameID, sr.root.Name); waiting != nil {
		// Already waiting on a decision. Syncing past it would answer the
		// question on the user's behalf, which is the one thing a conflict
		// exists to stop happening. Over once the two hold the same: the other
		// device took this one's copy, say, and the question then stayed up
		// about two copies with nothing between them.
		switch {
		case waiting.Peer.ID == peer.ID && sameFiles(local, remote):
			e.Log("info", fmt.Sprintf("the %q save location of %q is the same on this device and %q now — the conflict is over",
				sr.root.Name, game.Name, peer.Name))
		case waiting.Peer.ID == peer.ID && waiting.fromPeer && !remoteData.asks(sr.root.Name):
			// As for the main folder: that device's question, answered there.
		case answeredElsewhere(waiting.Peer.ID, waiting.remoteHash, peer, e.Store.GetAgreedHashForRoot(gameID, peer.ID, sr.root.Name),
			local.RootHash(delta.PrimaryRoot), remote.RootHash(delta.PrimaryRoot)):
			// And that choice, made on another device.
			e.forgetDeletionsOf(gameID, sr.root.Name, pathsOf(remote))
		case waiting.Peer.ID == peer.ID && remoteData.askedAlready(sr.root.Name, local.RootHash(delta.PrimaryRoot)):
			// Asked there about this copy, seen on another device.
		default:
			e.askThereOnly(gameID, peer, sr.root.Name, waiting.Peer.ID, waiting.remoteHash, remote.RootHash(delta.PrimaryRoot), remoteData)
			return false, nil
		}
		e.clearRootConflict(gameID, sr.root.Name)
	}

	// As for the main folder (SyncWithPeer): the copy "Keep mine" declined is
	// not a change to take.
	if localHash, remoteHash := local.RootHash(delta.PrimaryRoot), remote.RootHash(delta.PrimaryRoot); e.stillDeclined(gameID, peer, sr.root.Name, localHash, remoteHash) {
		if !remoteData.asks(sr.root.Name) && e.bothDeclined(gameID, peer, sr.root.Name, localHash, remoteHash) == askAgain {
			e.Log("warn", fmt.Sprintf("%q and %q were each told to keep their own %q save location of %q — asking again",
				e.deviceName(), peer.Name, sr.root.Name, game.Name))
			e.Store.ClearPeerNote(gameID, peer.ID, store.DeclinedNote(sr.root.Name))
			e.registerRootConflict(gameID, sr, peer, local, false)
			return false, nil
		}
		e.noteAsking(gameID, peer, sr.root.Name, remoteData)
		e.Log("info", fmt.Sprintf("%s still holds the %q save location of %q declined with \"Keep mine\" — asking it again to take this device's",
			peer.Name, sr.root.Name, game.Name))
		e.Transport.TriggerPeerPull(peer, gameID)
		return false, nil
	}

	// A push is proven once the peer is seen holding exactly what was handed
	// over, whatever became of its report — the repair the main folder makes
	// (see SyncWithPeer), and for the same reason. The push was recorded below
	// and nothing ever read it, so a lost report left this location's base
	// behind both devices, and the next edit on one of them read as both
	// having moved: a conflict over a change only one device made.
	//
	// The lineage is repaired with it, before anything is classified: the
	// report is also what records which files both sides hold. Without that,
	// a file deleted here after a lost report read as one the peer had and
	// this device never did, and it was fetched back — the deletion undone
	// (TestMultiRootScenario_ADeletionSurvivesALostReport). Both held exactly
	// the pushed state, so its files are the lineage.
	//
	// Not while the game is held as emptied (hold.go): the lineage is then
	// kept on purpose. "Put them back" with no snapshot takes the files out of
	// it so that the next sync fetches them; written back here, they read as
	// deleted on this device, and the deletions went to the peer — both
	// devices lost the location's files
	// (TestMultiRootScenario_PutBackOfAnEmptiedLocationSurvivesALostReport).
	//
	// Both hashes are of the filtered view, which is what the push recorded.
	if pushed := e.Store.GetPushedHashForRoot(gameID, peer.ID, sr.root.Name); pushed != "" {
		if remoteHash := remote.RootHash(delta.PrimaryRoot); remoteHash == pushed &&
			e.Store.GetAgreedHashForRoot(gameID, peer.ID, sr.root.Name) != remoteHash {
			if !e.puttingBackWith(gameID, peer.ID) {
				e.persistRootLineage(gameID, peer.ID, sr.root.Name, remote, remote)
			}
			_ = e.Store.StartFrom(gameID, peer.ID, sr.root.Name, remoteHash)
		}
	}

	putBack := e.sincePutBack(gameID, game.Name, peer, sr.root.Name, "", local, remote, remoteData.Agreed[sr.root.Name].Agreement) // putback.go
	fileList, dirList, err := e.Store.GetSyncStateForRoot(gameID, peer.ID, sr.root.Name)
	if err != nil {
		return false, err
	}
	lineageFiles, lineageDirs := toSet(fileList), toSet(dirList)
	// Without this an exclusion added to a location that had already
	// synced reads as "we both had this file and now I do not", and the
	// deletion travels to the peer — destroying the copy the rule was
	// written to protect.
	lineageFiles = filterLineage(lineageFiles, rules)
	lineageDirs = filterLineage(lineageDirs, rules)
	// The same base the conflict check below uses. Compute used to be called
	// with an empty base, so a named location ranked files by mtime even when
	// one side was still the confirmed version.
	base := e.Store.GetAgreedHashForRoot(gameID, peer.ID, sr.root.Name)
	// One recorded under other rules, or none, as the main folder reads it
	// (formerrules.go).
	base, neverAgreed := e.inTodaysTerms(gameID, base, local, remote, unfilteredLocal, unfilteredRemote)
	if !neverAgreed {
		base = cmp.Or(putBack, base)
	}
	// As for the main folder: a copy taken from a third device (behind.go).
	judged := e.unchangedButForPeerDeletions(gameID, peer.ID, sr.root.Name, local, base)
	lastSyncMs := e.lastSyncMsOf(gameID, peer.ID, sr.root.Name)
	side := e.whoIsBehind(ctx, gameID, peer, sr.root.Name, base, local, remote, remoteData)
	if side != unknownBehind && !neverAgreed {
		base = e.bankBehind(gameID, peer, sr.root.Name, side, local, remote)
		judged = local
		if fileList, dirList, err = e.Store.GetSyncStateForRoot(gameID, peer.ID, sr.root.Name); err != nil {
			return false, err
		}
		lineageFiles, lineageDirs = filterLineage(toSet(fileList), rules), filterLineage(toSet(dirList), rules)
	}
	// As for the main folder: a copy declined here, taken from a third device.
	if side == unknownBehind && !sameFiles(local, remote) &&
		e.declineAsBefore(gameID, peer, sr.root.Name, local, remote, remoteData) {
		return false, nil
	}
	// And the deletions this device recorded in this location, as the main
	// folder uses them (see SyncWithPeer): a recorded deletion does not depend
	// on the lineage surviving, and is acted on only while the peer's copy is
	// still exactly what was deleted.
	deleted := e.deletionsToPassOn(gameID, sr.root.Name, peer, local, remote, base, remoteData.asked)
	for path := range deleted {
		if excluded(rules, path) {
			delete(deleted, path)
		}
	}
	shared, sharedDirs := e.withToDelete(gameID, sr.root.Name, peer, local, remoteData, lineageFiles, lineageDirs) // handover.go
	decision := compute(local, remote, shared, sharedDirs, base, directionBase(base, judged, local), deleted)
	if !decision.HasChanges() {
		e.persistRootLineage(gameID, peer.ID, sr.root.Name, local, remote)
		e.clearLeft(gameID, sr.root.Name, peer.ID)
		e.noteTaken(gameID, sr.root.Name, base, remote, remoteData) // as for the main folder
		_ = e.Store.SetAgreedHashForRoot(gameID, peer.ID, sr.root.Name, local.RootHash(delta.PrimaryRoot))
		return true, nil
	}
	if DetectConflict(judged, remote, lastSyncMs, base) &&
		!OnlyBehind(judged, remote, lineageFiles) {
		if e.declineAsBefore(gameID, peer, sr.root.Name, local, remote, remoteData) ||
			remoteData.askedAlready(sr.root.Name, local.RootHash(delta.PrimaryRoot)) {
			return false, nil // as for the main folder
		}
		// Neither side is touched. There is no per-location resolution screen
		// yet, so this location simply stops syncing until the two are made to
		// agree by hand — which is the safe half of the bargain, and is said
		// out loud rather than left to be noticed.
		e.Log("warn", fmt.Sprintf(
			"both devices changed the %q save location of %q since they last agreed — waiting for a decision",
			sr.root.Name, game.Name))
		e.registerRootConflict(gameID, sr, peer, local, false)
		return false, nil
	}
	if peerWantsAnAnswer(remoteData, sr.root.Name, decision) { // as for the main folder
		if e.declineAsBefore(gameID, peer, sr.root.Name, local, remote, remoteData) {
			return false, nil
		}
		e.Log("info", fmt.Sprintf("%s is asking which copy of the %q save location of %q to keep — asking here too",
			peer.Name, sr.root.Name, game.Name))
		e.registerRootConflict(gameID, sr, peer, local, true)
		return false, nil
	}

	// A "root" manifest reuses the primary field names, so the response fed
	// to the pull path describes this location and nothing else — the pull
	// then resolves every path against this location's own directory.
	rootResp := ManifestResponse{
		// The filtered view: pullFiles reads block lists out of this, and an
		// excluded path must not be reachable through it.
		Manifest:     remote,
		ActiveBranch: remoteData.ActiveBranch,
		Proto:        remoteData.Proto,
		// pullFiles echoes this. Dropping it skips named-root immediate ack.
		RootMappedMs: remoteData.RootMappedMs,
	}

	if emptiedUnconfirmed(remote.Files, decision, remoteData.DeletionConfirmed) {
		e.Log("info", fmt.Sprintf("%q holds none of the %q save location of %q now, and has not confirmed deleting it — keeping this device's copies",
			peer.Name, sr.root.Name, game.Name))
		return false, nil
	}

	e.keepHeldFiles(gameID, sr.root.Name, game.Name, peer, &decision)
	// Like the primary save, an additional location must never overwrite or
	// delete existing bytes until their previous version is recoverable.
	// New files with no existing local copy need no safety snapshot.
	kept := ""
	if atRisk := filesAtRisk(local, decision); len(atRisk) > 0 {
		comment := fmt.Sprintf("before sync replaced the %q save location", sr.root.Name)
		var err error
		if kept, err = e.requireRootSafety(gameID, sr.root.Name, "replace local files during sync", comment, local, atRisk); err != nil {
			return false, fmt.Errorf("%d local file(s) at risk: %w", len(atRisk), err)
		}
	}
	handedOverDeletion := e.handOverEmptying(gameID, peer, local.Files, &decision)
	e.handOver(gameID, sr.root.Name, peer, remote, remoteData, &decision)

	// Held across the whole apply, as for the main folder: from the first
	// deletion to the last pull this location is a mixture nobody holds
	// (settle.go).
	applied := e.Writing(gameID)
	var (
		remoteLeft    delta.Manifest
		afterDeleting *delta.Manifest
		change        replacing
	)
	apply := func() error {
		if err := e.waitUntilFree(sr.root, decision.FilesToPull, decision.FilesToDeleteLocally); err != nil {
			return err
		}
		if e.movedHere(sr.root, local, decision) {
			return errSaveMoved
		}
		change = e.replacing(gameID, sr.root.Name, kept, remote, decision.FilesToPull, decision.DirsToPull)
		e.noteLeavesPeerAt(gameID, sr.root.Name, decision, local, remote)
		remoteLeft, afterDeleting = e.propagateDeletions(ctx, peer, gameID, sr.root, decision, ManifestQuery{
			Name: game.Name, SavePath: game.SavePath, AppID: game.AppID, CoverURL: game.CoverURL,
		}, remote)
		deleting := time.Now()
		if err := e.applyLocalDeletions(gameID, sr.root, local, decision); err != nil {
			return err
		}
		if n := len(decision.FilesToDeleteLocally); n > 0 {
			e.DeletionsShared(gameID, sr.root.Name, peer, hashesOf(local, decision.FilesToDeleteLocally))
			e.RecordActivity(store.ActivityEvent{GameID: gameID, Kind: store.ActivityDeleted, Device: peer.Name,
				Files: n, Detail: locationDetail(sr.root.Name)})
			e.noteEmptiedByPeer(gameID, deleting)
		}
		e.createPulledDirsIn(gameID, sr.root, decision.DirsToPull)
		return nil
	}

	var pullErr error
	if len(decision.FilesToPull) > 0 {
		pullErr = e.pullFiles(ctx, peer, gameID, game, sr.root, local, rootResp, decision.FilesToPull, apply, decision.pullIntent()...)
	} else {
		pullErr = e.placeNow(game, apply)
	}
	change.over(pullErr)
	if pullErr != nil {
		applied()
		return false, pullErr
	}
	if decision.OnlyPulls() {
		e.noteTaken(gameID, sr.root.Name, base, remote, remoteData) // as for the main folder
	}
	applied()
	if decision.HasPush() {
		e.Store.SettleNewFolder(gameID, peer.ID, sr.root.Name) // as for the main folder
		e.Transport.TriggerPeerPull(peer, gameID)
	}

	fresh, freshErr := e.readHeld(ctx, gameID, sr.root.Name, sr.root.Path, rules)
	if freshErr == nil {
		// fresh is unfiltered, and does not need to be: persistRootLineage
		// intersects the two sides, and the remote side passed here has the
		// excluded paths removed — so they cannot reach the lineage from
		// either direction. Same arrangement as the main folder.
		e.persistRootLineage(gameID, peer.ID, sr.root.Name,
			withPulled(mergeManifestPaths(fresh, local), remote, decision.FilesToPull, decision.DirsToPull), remoteLeft)
	}

	// Same ratchet as the primary location, for the same reason: after a pure
	// pull this side holds exactly what the peer had, so that is a
	// convergence. Anything this side handed over is recorded as pushed
	// instead, to be proven by observing the peer holding it — a base that
	// never advances is a base stranded behind both sides, and that turns
	// every later one-sided edit into a false conflict.
	if !decision.HasPush() &&
		len(decision.FilesToDeleteOnPeer) == 0 && len(decision.DirsToDeleteOnPeer) == 0 {
		_ = e.Store.SetAgreedHashForRoot(gameID, peer.ID, sr.root.Name, remote.RootHash(delta.PrimaryRoot))
		// Not when the peer was asked to delete all of it in a sync of its
		// own: it holds the files until it has.
		return !handedOverDeletion, nil
	}
	if freshErr == nil {
		// Seen to hold the same as this device after deleting what it was
		// asked to: agreed, as for the main folder.
		if hash := filterManifest(fresh, rules).RootHash(delta.PrimaryRoot); !decision.HasPush() &&
			afterDeleting != nil && afterDeleting.RootHash(delta.PrimaryRoot) == hash {
			_ = e.Store.SetAgreedHashForRoot(gameID, peer.ID, sr.root.Name, hash)
			return !handedOverDeletion, nil
		}
		// Recorded in the filtered view too, since that is what the next pass
		// compares it against.
		_ = e.Store.SetPushedHashForRoot(gameID, peer.ID, sr.root.Name,
			filterManifest(fresh, rules).RootHash(delta.PrimaryRoot))
	}
	return false, nil
}

func (e *Engine) persistRootLineage(gameID, peerID, root string, local, remote delta.Manifest) {
	files, dirs := e.rootLineagePaths(gameID, peerID, root, local, remote)
	if err := e.Store.SetSyncStateForRoot(gameID, peerID, root, files, dirs); err != nil {
		e.Log("warn", fmt.Sprintf("persist lineage for the %q location failed: %v", root, err))
	}
}

// rootLineagePaths keeps pending deletions and ignore rules consistent across
// ordinary syncs and asynchronous refreshes, without writing stale state.
func (e *Engine) rootLineagePaths(gameID, peerID, root string, local, remote delta.Manifest) (files, dirs []string) {
	files, dirs = IntersectLineage(local, remote)
	// As persistLineage does for the main folder: a path both held before
	// that one side holds no longer is a deletion in flight, and its record is
	// what lets the next sync send it on rather than fetch the file back. The
	// refresh after a peer's report runs in the background, so a file deleted
	// here before it ran dropped out of the record — and came back
	// (TestMultiRootScenario_ADeletionSurvivesALateRefresh).
	if oldFiles, oldDirs, err := e.Store.GetSyncStateForRoot(gameID, peerID, root); err == nil {
		files = keepPendingDeletions(files, oldFiles, local.Files, remote.Files)
		dirs = keepPendingDirDeletions(dirs, oldDirs, local.Dirs, remote.Dirs)
	}
	// And excluded paths stay out of it, as in the main folder: the refresh
	// rebuilds this from unfiltered manifests.
	rules := e.rulesFor(gameID)
	files = filterPathList(files, rules)
	dirs = filterPathList(dirs, rules)
	return files, dirs
}

// contentHashOf is the "has anything about this game changed" value, spanning
// every save location it has.
//
// It must agree with what the watcher records, because the two are compared
// against each other: the watcher stores this after an auto-snapshot, and the
// sync engine reads it back to decide whether the local save holds changes no
// snapshot has captured. If one side counted the extra locations and the other
// did not, a multi-location game would look like it had uncaptured changes
// forever, and every single pull would raise a conflict over nothing.
//
// For a game with one folder it is exactly ManifestHash, so nothing recorded
// before locations existed is invalidated.
func (e *Engine) contentHashOf(gameID string, primary delta.Manifest, savePath string) string {
	rules := e.rulesFor(gameID)
	extra, err := e.Store.GameRootPaths(gameID)
	if err != nil || len(extra) == 0 {
		// Filtered for the same reason the watcher filters: the two values are
		// compared against each other, and a mismatch here reads as "the save
		// holds changes a pull would overwrite" — which a file nobody syncs
		// never does.
		return filterManifest(primary, rules).ManifestHash()
	}
	full, _, err := delta.BuildMultiManifest(savePath, extra)
	if err != nil {
		// Fall back to the primary-only value rather than a wrong one: it can
		// cost a spurious conflict prompt, which is recoverable, where a made-up
		// hash silently overwrites.
		return primary.ManifestHash()
	}
	return filterManifest(full, rules).ContentHash()
}
