package syncengine

import (
	"fmt"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// replacing is a sync putting what it fetched in place of files of a save,
// recorded so that it can be undone if it is cut short (snapshot/unfinished.go).
type replacing struct {
	e       *Engine
	change  store.UnfinishedChange
	forget  func()
	started bool
}

// replacing records that files of a save location are about to be replaced, or
// deleted, by what is given of the peer's. kept is the ID of the snapshot taken
// of the save here. Without one nothing here is at risk: files are only added,
// and a sync cut short then is only behind (OnlyBehind).
func (e *Engine) replacing(gameID, root, kept string, theirs delta.Manifest, files, dirs []string) replacing {
	if kept == "" {
		return replacing{}
	}
	bringing := make(map[string]string, len(files)+len(dirs))
	for _, rel := range files {
		bringing[rel] = theirs.Files[rel].Hash
	}
	for _, rel := range dirs {
		bringing[rel+"/"] = ""
	}
	change, forget := e.Snapshots.Changing(gameID, kept, "", snapshot.Incoming{root: bringing})
	return replacing{e: e, change: change, forget: forget, started: true}
}

// over says that the files are in place, or why they are not. Then those that
// are go again, and the save is as it was: part one version and part the other,
// the next sync would take it for a change made here.
func (r replacing) over(err error) {
	if !r.started {
		return
	}
	defer r.forget()
	if err == nil {
		return
	}
	undone, undoErr := r.e.Snapshots.Undo(r.change)
	switch {
	case undoErr != nil:
		r.e.Log("error", fmt.Sprintf("%q was only partly replaced by a sync, and could not be put back: %v. The save from before is in the history", undone.Game.Name, undoErr))
	case undone.Files > 0:
		r.e.Log("info", fmt.Sprintf("%q: the sync stopped half-way, so the save was put back as it was before", undone.Game.Name))
	}
}
