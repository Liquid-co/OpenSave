package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// Saves emptied on this device, held back from the others until someone says
// whether that was meant (see p2p/syncengine/hold.go). Asked in the app, with
// `POST /api/games/{id}/emptied`, and with `opensave emptied`.

// EmptiedSave is one game held back because its save was emptied here.
type EmptiedSave struct {
	GameID  string `json:"gameId"`
	Name    string `json:"name"`
	SinceMs int64  `json:"sinceMs"`
	// State is "held" while it waits for an answer, and "fetching" after
	// "put them back" while files are still to come from other devices.
	State string `json:"state"`
	// Files is how many files the other devices hold that "delete them there
	// too" would remove.
	Files int `json:"files"`
	// Locations is the save locations found empty; "" is the main folder.
	Locations []string `json:"locations"`
	// PutBackFrom is the snapshot "put them back" restores: the save as it
	// last was. Empty when there is none, and the files come from the other
	// devices alone.
	PutBackFrom     string `json:"putBackFrom,omitempty"`
	PutBackFromTime string `json:"putBackFromTime,omitempty"`
}

// EmptiedSaves lists the games held back now.
func (d *Daemon) EmptiedSaves() ([]EmptiedSave, error) {
	holds, err := d.Store.ListDeletionHolds()
	if err != nil {
		return nil, err
	}
	out := []EmptiedSave{}
	for _, h := range holds {
		if e, ok := d.emptiedSave(h); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

// EmptiedSaveOf is one game's, when it is held back.
func (d *Daemon) EmptiedSaveOf(gameID string) (EmptiedSave, bool) {
	h, has, err := d.Store.GetDeletionHold(gameID)
	if err != nil || !has {
		return EmptiedSave{}, false
	}
	return d.emptiedSave(h)
}

func (d *Daemon) emptiedSave(h store.DeletionHold) (EmptiedSave, bool) {
	if h.State != store.HoldAsking && h.State != store.HoldFetching {
		return EmptiedSave{}, false
	}
	game, err := d.Store.GetGame(h.GameID)
	if err != nil {
		return EmptiedSave{}, false
	}
	e := EmptiedSave{GameID: h.GameID, Name: game.Name, SinceMs: h.SinceMs, State: h.State, Files: h.FileCount(), Locations: h.LocationNames()}
	if h.State == store.HoldAsking {
		if snap, ok := d.newestWithFiles(h.GameID); ok {
			e.PutBackFrom, e.PutBackFromTime = snap.ID, snap.Timestamp
		}
	}
	return e, true
}

// NewestSnapshotWithFiles is the save of a game as it last was, for one whose
// folder is now empty or gone: a snapshot with any files in it that can be read
// back, on the game's current branch if that has one, or else on any.
//
// On the current one, the snapshot that this device recorded the save to be
// (store.CloudHead), which holds after a restore of an old one too. Snapshots
// of the emptied folder come after it in the record. Otherwise, and on another
// branch, the one snapshot.SaveOf finds.
func (d *Daemon) NewestSnapshotWithFiles(gameID string) (store.Snapshot, bool) {
	return d.newestWithFiles(gameID)
}

func (d *Daemon) newestWithFiles(gameID string) (store.Snapshot, bool) {
	game, err := d.Store.GetGame(gameID)
	if err != nil {
		return store.Snapshot{}, false
	}
	branches, _ := d.Store.ListBranches(gameID)
	order := []string{game.ActiveBranch}
	for _, b := range branches {
		if b != game.ActiveBranch {
			order = append(order, b)
		}
	}
	var best store.Snapshot
	hasFiles := func(s store.Snapshot) bool {
		n, err := snapshot.ArchiveFileCount(s.ZipPath)
		return err == nil && n > 0 && s.Problem == ""
	}
	if rec, ok, err := d.Store.GetCloudHead(gameID); err == nil && ok {
		for i := len(rec.Chain) - 1; i >= 0; i-- {
			s, err := d.Store.GetSnapshot(rec.Chain[i])
			if err != nil || s.GameID != gameID || s.BranchName != game.ActiveBranch {
				break // the save, and not kept here
			}
			if hasFiles(s) {
				return s, true
			}
		}
	}
	for i, b := range order {
		if s, ok, _ := d.Snapshots.SaveOf(gameID, b, hasFiles); ok && (best.ID == "" || s.Timestamp > best.Timestamp) {
			best = s
		}
		if i == 0 && best.ID != "" {
			return best, true // the current branch's own, before any other's
		}
	}
	return best, best.ID != ""
}

// The two answers.
const (
	EmptiedDelete  = "delete"
	EmptiedPutBack = "restore"
)

// EmptiedAnswer is what an answer did.
type EmptiedAnswer struct {
	// Restored is the snapshot put back here, if any.
	Restored string `json:"restored,omitempty"`
	// Fetching is how many files are to come from the other devices, having
	// been in no snapshot here.
	Fetching int `json:"fetching"`
	// NotWritten is how many files the snapshot held that a restore leaves
	// alone (this device's restore rules) and that were missing, so were not
	// put back; NotWrittenFiles names them. Each can still be restored on its
	// own.
	NotWritten      int                `json:"notWritten"`
	NotWrittenFiles []snapshot.LeftOut `json:"notWrittenFiles,omitempty"`
}

// ErrNotEmptied is an answer for a game that is not held back.
var ErrNotEmptied = errors.New("that game's save is not held back: nothing was emptied, or it has been answered already")

// AnswerEmptied acts on the answer to "every save file of this game was
// deleted here — was that meant?".
func (d *Daemon) AnswerEmptied(gameID, answer string) (EmptiedAnswer, error) {
	var out EmptiedAnswer
	game, err := d.Store.GetGame(gameID)
	if err != nil {
		return out, err
	}
	if e, held := d.EmptiedSaveOf(gameID); !held || e.State != store.HoldAsking {
		return out, ErrNotEmptied
	}
	switch answer {
	case EmptiedDelete:
		if err := d.P2P.Sync.ConfirmHold(gameID); err != nil {
			if errors.Is(err, syncengine.ErrNoHold) {
				return out, ErrNotEmptied
			}
			return out, err
		}
		d.Log.Log("info", fmt.Sprintf("the deletion of %q's save files goes to your other devices, which keep a snapshot of them first", game.Name))
	case EmptiedPutBack:
		if snap, ok := d.newestWithFiles(gameID); ok {
			// Counted before, since afterwards the files kept are as they
			// were and the missing ones are still missing.
			if report, err := d.Snapshots.KeptByRestore(gameID, snap.ID); err == nil {
				out.NotWritten = len(report.NotWritten)
				out.NotWrittenFiles = report.NotWritten
			}
			was, _, _ := d.Store.GetCloudHead(gameID)
			inPlace := d.P2P.Sync.PuttingBack(gameID) // the others can have a later one
			_, err := d.Snapshots.Restore(gameID, snap.ID)
			if err == nil {
				d.noteAsItWas(gameID, snap.ID, was)
				// Known to the watcher at once. Emptied again right after, the
				// save read as not changed since it was emptied before.
				if hash, err := d.currentContentHash(game); err == nil {
					_ = d.Store.SetLastManifestHash(gameID, hash)
				}
			}
			inPlace()
			if err != nil {
				return out, fmt.Errorf("could not put the files back from the snapshot of %s: %w", snap.Timestamp, err)
			}
			out.Restored = snap.ID
			d.P2P.Sync.RecordActivity(store.ActivityEvent{GameID: gameID, Kind: store.ActivityRestored,
				Detail: fmt.Sprintf("%s|%s", snap.ID, snap.Timestamp)})
		}
		n, err := d.P2P.Sync.PutBack(gameID)
		switch {
		case errors.Is(err, syncengine.ErrNoHold) && out.Restored != "":
			// The restore brought every file back, and the watcher saw it
			// and let the hold go first: the answer is already carried out.
		case errors.Is(err, syncengine.ErrNoHold):
			return out, ErrNotEmptied
		case err != nil:
			return out, err
		}
		out.Fetching = n
		switch {
		case out.Restored != "" && n > 0:
			d.Log.Log("success", fmt.Sprintf("put %q's save files back from a snapshot; %d more come from your other devices", game.Name, n))
		case out.Restored != "":
			d.Log.Log("success", fmt.Sprintf("put %q's save files back from a snapshot", game.Name))
		default:
			d.Log.Log("success", fmt.Sprintf("%q's save files come back from your other devices", game.Name))
		}
	default:
		return out, fmt.Errorf("answer %q or %q", EmptiedDelete, EmptiedPutBack)
	}
	if d.OnGameChanged != nil {
		d.OnGameChanged(gameID)
	}
	// Either way the game syncs again now, rather than at the next pass.
	d.P2P.GoSync(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		_, _ = d.P2P.SyncGame(ctx, gameID)
	})
	return out, nil
}
