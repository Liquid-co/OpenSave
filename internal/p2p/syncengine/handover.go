package syncengine

import (
	"maps"
	"slices"

	"github.com/opensave/opensave/internal/delta"
)

// Deletions that go to the other device with the save.
//
// A deletion used to reach the other devices as a request per file, and what
// had been written since when they came for the rest of the save. In between,
// such a device held a save nobody had made: without the files deleted, and
// without the new ones. A third device that synced with it just then took that
// for a change of its own, and the person was asked about a save nobody had
// touched.
//
// So a device that can take them (ManifestResponse.TakesDeletions) is only
// told to come and sync. What it is to delete is in the answer it gets, and
// goes as the other files arrive, in one step. A device from before that is
// still sent a request for each (propagateDeletions).

// ToDelete is what the one asking for a save location is to delete of it.
type ToDelete struct {
	// From is the state the asker held when that was decided. Of any other it
	// says nothing: a file can have been written anew since.
	From  string   `json:"from"`
	Files []string `json:"files,omitempty"`
	Dirs  []string `json:"dirs,omitempty"`
}

// handedOver is a ToDelete kept for a peer, with how many agreements the two
// had had by then: one more, and the peer has taken it.
type handedOver struct {
	ToDelete
	agreements int64
}

// handOver takes the deletions the peer is to make out of a decision, if the
// peer can be given them with the save, and keeps them for when it asks. The
// decision is then one that has something for the peer to come for (HasPush).
func (e *Engine) handOver(gameID, root string, peer Peer, remote delta.Manifest, answer ManifestResponse, d *Decision) {
	key := askKey(gameID, peer.ID, root)
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.handed, key)
	if !answer.TakesDeletions || len(d.FilesToDeleteOnPeer)+len(d.DirsToDeleteOnPeer) == 0 {
		return
	}
	if e.handed == nil {
		e.handed = map[string]handedOver{}
	}
	e.handed[key] = handedOver{
		ToDelete{remote.RootHash(delta.PrimaryRoot), d.FilesToDeleteOnPeer, d.DirsToDeleteOnPeer},
		e.Store.AgreementWith(gameID, peer.ID, root).Count,
	}
	d.FilesToDeleteOnPeer, d.DirsToDeleteOnPeer, d.HandsDeletions = nil, nil, true
}

// ToDeleteBy is what a peer asking for a game's save is to delete of its own,
// by location, "" being the main one (ManifestResponse.ToDelete).
func (e *Engine) ToDeleteBy(gameID, peerID string, m delta.Manifest) map[string]ToDelete {
	if peerID == "" {
		return nil
	}
	out := map[string]ToDelete{}
	for _, root := range append([]string{delta.PrimaryRoot}, slices.Collect(maps.Keys(m.Extra))...) {
		e.mu.Lock()
		h, has := e.handed[askKey(gameID, peerID, root)]
		e.mu.Unlock()
		if has && h.agreements == e.Store.AgreementWith(gameID, peerID, root).Count {
			out[root] = h.ToDelete
		}
	}
	return out
}

// withToDelete adds what the peer says is to be deleted here to the record of
// what both have held, by which a file the peer lacks is deleted and not sent
// to it. Not if this device has taken that already, whatever the peer knows:
// a file it holds now it has got again since.
func (e *Engine) withToDelete(gameID, root string, peer Peer, local delta.Manifest, answer ManifestResponse, files, dirs map[string]struct{}) (map[string]struct{}, map[string]struct{}) {
	told, has := answer.ToDelete[root]
	if !has || told.From != local.RootHash(delta.PrimaryRoot) ||
		e.Store.AgreementWith(gameID, peer.ID, root).Count > answer.Agreed[root].Count {
		return files, dirs
	}
	files, dirs = maps.Clone(files), maps.Clone(dirs)
	for _, p := range told.Files {
		files[p] = struct{}{}
	}
	for _, p := range told.Dirs {
		dirs[p] = struct{}{}
	}
	return files, dirs
}
