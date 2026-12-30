package syncengine

import (
	"context"
	"fmt"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// A save emptied here and put back from a snapshot that is older than what the
// other devices have of it (store/put_back.go).

// PuttingBack is to be called before the save of a game is put back, and what
// it returns once the files are in place. No sync reads the save in between.
func (e *Engine) PuttingBack(gameID string) (done func()) {
	written := e.Writing(gameID)
	e.mu.Lock()
	if e.puttingBack == nil {
		e.puttingBack = map[string]bool{}
	}
	e.puttingBack[gameID] = true
	e.mu.Unlock()
	release := func() {
		e.mu.Lock()
		delete(e.puttingBack, gameID)
		e.mu.Unlock()
		written()
	}
	upTo, err := e.Store.PuttingBack(gameID)
	if err != nil {
		e.Log("warn", err.Error())
		return release
	}
	return func() {
		defer release()
		saves, err := e.savesHere(gameID)
		if err != nil {
			e.Log("warn", fmt.Sprintf("what was put back of %s could not be read: %v", gameID, err))
		}
		if _, ok := saves[delta.PrimaryRoot]; !ok {
			saves[delta.PrimaryRoot] = delta.Manifest{} // the note about it goes
		}
		for root, m := range saves {
			if err := e.Store.PutBackAt(gameID, root, m.RootHash(delta.PrimaryRoot), upTo); err != nil {
				e.Log("warn", err.Error())
			}
			if len(m.Files) > 0 {
				e.noteHeld(gameID, root, m) // from here on, the last one held
			}
		}
	}
}

// NoteSave records that this device holds the save of a game as it is now, for
// one just snapshotted or restored. A sync does so too, but not of a save
// made while no other device was around. restoring says the caller holds
// Writing.
func (e *Engine) NoteSave(gameID string, restoring bool) {
	if !restoring {
		// Without waiting: whoever is replacing the save may be waiting for the
		// snapshot this is called for.
		now, cancel := context.WithCancel(context.Background())
		cancel()
		done, err := e.Reading(now, gameID)
		if err != nil {
			return // half-way between two saves, and noted by whoever is writing it
		}
		defer done()
	}
	saves, err := e.savesHere(gameID)
	if err != nil {
		return // no save to speak of
	}
	for root, m := range saves {
		if len(m.Files) > 0 {
			e.noteHeld(gameID, root, m)
		}
	}
}

// Restored is told that somebody put a save back from a snapshot, and which
// save locations that covers ("" is the main folder). One of them that is empty
// now was empty in that save, so its files are not asked about; and a question
// about them that was open is answered, since this is the save that is wanted.
// It stayed open where the save put back lacked one of the files, and the game
// was not synced.
//
// The answer "put them back" restores one too, but has the rest fetched from
// the other devices (PutBack). The caller holds Writing.
func (e *Engine) Restored(gameID string, covers map[string]bool) {
	e.holdMu.Lock()
	defer e.holdMu.Unlock()
	e.mu.Lock()
	answering := e.puttingBack[gameID]
	e.mu.Unlock()
	if answering {
		return
	}
	hold, has, err := e.Store.GetDeletionHold(gameID)
	if err != nil {
		return
	}
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return
	}
	x, err := e.emptiedLocations(game)
	if err != nil {
		return
	}
	meant, open := map[string][]string{}, map[string][]string{}
	for location, files := range x.held {
		if covers[location] {
			meant[location] = files
		}
	}
	asked := has && hold.State != store.HoldConfirmed
	if asked {
		for location, files := range hold.Files() {
			if !covers[location] {
				open[location] = files
			}
		}
	}
	switch {
	case len(open) > 0:
		err = e.Store.SetDeletionHold(gameID, hold.State, hold.SinceMs, open)
	case len(meant) > 0:
		err = e.Store.SetDeletionHold(gameID, store.HoldConfirmed, time.Now().UnixMilli(), meant)
	case asked:
		err = e.Store.ClearDeletionHold(gameID)
	}
	if err != nil {
		e.Log("warn", err.Error())
	}
	if asked {
		e.holdChanged(gameID)
	}
}

// savesHere reads every save location of a game, as this device's exclusion
// rules see them. The caller holds Writing or Reading, unless a save being
// written meanwhile does no harm.
func (e *Engine) savesHere(gameID string) (map[string]delta.Manifest, error) {
	saves := map[string]delta.Manifest{}
	game, err := e.Store.GetGame(gameID)
	if err != nil {
		return saves, err
	}
	extra, err := e.Store.GameRootPaths(gameID)
	if err != nil {
		return saves, err
	}
	m, failures, err := delta.BuildMultiManifest(game.SavePath, extra)
	if err != nil {
		return saves, err
	}
	m = filterManifest(m, e.rulesFor(gameID))
	saves[delta.PrimaryRoot] = delta.Manifest{Files: m.Files, Dirs: m.Dirs}
	for name, root := range m.Extra {
		if failures[name] == nil {
			saves[name] = delta.Manifest{Files: root.Files, Dirs: root.Dirs}
		}
	}
	return saves, nil
}

// sincePutBack is the base to judge a location by, where the save here was put
// back and the peer has one from after it: the one put back, which the peer's
// carries on from. Played on since, the two have parted, and somebody is asked.
// Otherwise base as it was.
func (e *Engine) sincePutBack(gameID, gameName string, peer Peer, root, base string, local, remote delta.Manifest, theirs store.Agreement) string {
	localHash, remoteHash := local.RootHash(delta.PrimaryRoot), remote.RootHash(delta.PrimaryRoot)
	if localHash == remoteHash {
		return base
	}
	ours, _ := e.Store.AgreementAsOf(gameID, peer.ID, root, theirs)
	at, after := e.Store.HeldAfterPutBack(gameID, peer.ID, root, ours.Hash, remoteHash)
	if !after {
		return base
	}
	if localHash == at {
		if root == delta.PrimaryRoot {
			e.persistLineage(gameID, peer.ID, local, local)
		} else {
			e.persistRootLineage(gameID, peer.ID, root, local, local)
		}
		e.Log("info", fmt.Sprintf("%s has a later save of %q than the one put back here — taking it", peer.Name, gameName))
	}
	if err := e.Store.StartFrom(gameID, peer.ID, root, at); err != nil {
		e.Log("warn", err.Error())
	}
	return at
}
