package syncengine

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// A question waiting on the other device.
//
// Each device decides for itself whether two saves need somebody to choose
// between them, and each asks its own user. So one could be waiting for an
// answer while the other said that everything was backed up, in two ways:
//
//   - Only one of them saw a conflict. The other took itself for the newer one
//     and asked the first to pull, every minute, which a device that is
//     waiting for an answer does not do.
//   - "Keep mine" was answered here. The other device still holds its own save
//     and asks before it is replaced (conflict.go).
//
// A device says in its manifest answer which of its questions are about the
// asker (ManifestResponse.Undecided). The asker then asks too, in the first
// case, and in the second says where the answer is still wanted.

// asks reports whether the responder is asking its user about one save
// location, "" being the main one.
func (r ManifestResponse) asks(root string) bool { return slices.Contains(r.Undecided, root) }

// UndecidedAbout lists the save locations of a game this device is asking
// about, between its own copy and peerID's, "" being the main one. Never nil:
// that is how a peer tells this answer from one of a version before it.
//
// A question asked here only because the peer asks it is left out. Handed
// back, each device would go on asking because the other does, with nothing
// left between them to decide.
func (e *Engine) UndecidedAbout(gameID, peerID string) []string {
	out := []string{}
	if peerID == "" {
		return out
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if c := e.activeConflicts[gameID]; c != nil && c.Peer.ID == peerID && !c.fromPeer {
		out = append(out, delta.PrimaryRoot)
	}
	for _, c := range e.rootConflicts {
		if c.GameID == gameID && c.Peer.ID == peerID && !c.fromPeer {
			out = append(out, c.Root)
		}
	}
	sort.Strings(out)
	return out
}

// Several devices can hold the same two saves, and with five of them that made
// for up to fourteen questions about one choice: every device that had only
// taken a copy of one of the two asked about it again. A choice is between two
// saves, whichever devices hold them, so it is asked once:
//
//   - answered with "Keep mine" about one device's copy, it is answered for
//     every device with that same copy, one that takes it later
//     too (declineAsBefore);
//   - while a device is asking about a copy, others holding that copy do not
//     ask as well, nor go on asking (askedAlready, askThereOnly);
//   - once a device that held this one's save has gone on with the other, so
//     does this one (answeredElsewhere).

// UndecidedCopies is the copy each open question here is about, by save
// location: what other devices holding that copy need not ask as well.
//
// A question asked here only because peerID, who wants to know, asks it is
// left out, as in UndecidedAbout: it would take that for its own question being
// asked here already, drop it, and nobody would be asked.
func (e *Engine) UndecidedCopies(gameID, peerID string) map[string]string {
	out := map[string]string{}
	e.mu.Lock()
	defer e.mu.Unlock()
	if c := e.activeConflicts[gameID]; c != nil && (!c.fromPeer || c.Peer.ID != peerID) {
		out[delta.PrimaryRoot] = c.remoteHash
	}
	for _, c := range e.rootConflicts {
		if c.GameID == gameID && (!c.fromPeer || c.Peer.ID != peerID) {
			out[c.Root] = c.remoteHash
		}
	}
	return out
}

// askedAlready reports whether the peer is asking its user about exactly the
// copy this device holds, having seen it on another device. Whatever is
// answered there is about this copy too.
func (r ManifestResponse) askedAlready(root, localHash string) bool {
	return !r.asks(root) && localHash != "" && r.UndecidedCopies[root] == localHash
}

// askThereOnly has a peer look again if it asks its user about the save here,
// while the question here is about the very copy it holds, seen on another
// device (askedAbout). It was the first to ask, and finds this one asking now.
func (e *Engine) askThereOnly(gameID string, peer Peer, root, askedAbout, asked, remoteHash string, remote ManifestResponse) {
	if askedAbout != peer.ID && asked != "" && remoteHash == asked && remote.asks(root) {
		e.Transport.TriggerPeerPull(peer, gameID)
	}
}

// answeredElsewhere reports whether peer has gone on with the save a question
// here is about, from one the two had agreed on and this device still has: the
// same choice, made there.
func answeredElsewhere(askedAbout, asked string, peer Peer, agreedHash, localHash, remoteHash string) bool {
	return askedAbout != peer.ID && asked != "" && remoteHash == asked && agreedHash == localHash
}

// declineAsBefore declines the peer's copy of a save location if the same copy
// was declined here when another device had it, and reports whether it was.
// As "Keep mine" does (markResolvedLocal), it records this device's copy as
// agreed and only what both hold as shared.
func (e *Engine) declineAsBefore(gameID string, peer Peer, root string, local, remote delta.Manifest, remoteData ManifestResponse) bool {
	remoteHash := remote.RootHash(delta.PrimaryRoot)
	localHash := local.RootHash(delta.PrimaryRoot)
	note := e.Store.DeclinedAs(gameID, root, remoteHash, keptBoth+remoteHash)
	if note == "" || remoteHash == localHash {
		return false
	}
	if _, held, err := e.Store.GetDeletionHold(gameID); err != nil || held {
		return false // the save here is not what was kept
	}
	files, dirs := IntersectLineage(local, remote)
	if err := e.Store.SetSyncStateForRoot(gameID, peer.ID, root, files, dirs); err != nil {
		return false
	}
	if err := e.Store.SetAgreedHashForRoot(gameID, peer.ID, root, localHash); err != nil {
		return false
	}
	if err := e.Store.SetPeerNote(gameID, peer.ID, store.DeclinedNote(root), note); err != nil {
		return false
	}
	e.Log("info", fmt.Sprintf("%s holds the version of %s that was already declined here — asking it to take this device's", peer.Name, gameID))
	e.noteAsking(gameID, peer, root, remoteData)
	e.questionsChanged(gameID)
	e.Transport.TriggerPeerPull(peer, gameID)
	return true
}

// peerWantsAnAnswer reports whether a sync that has decided d must ask here
// instead: the peer is asking its user about this location, and d would send
// it something, which it takes no notice of until it is answered. A decision
// that only takes the peer's copy is let through: the two then hold the same,
// and the peer's question goes by itself.
func peerWantsAnAnswer(remote ManifestResponse, root string, d Decision) bool {
	return remote.asks(root) && (d.HasPush() || len(d.FilesToDeleteOnPeer) > 0 || len(d.DirsToDeleteOnPeer) > 0)
}

// WaitingThere is a save location this device has answered for, "Keep mine",
// while the peer still holds its own copy and asks before it is replaced.
type WaitingThere struct {
	GameID string `json:"gameId"`
	// Root is the location's name, "" for the main save folder.
	Root string `json:"root"`
	Peer struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"peer"`
}

// WaitingThere lists the answers still wanted on other devices.
func (e *Engine) WaitingThere() []WaitingThere {
	out := []WaitingThere{}
	declined, err := e.Store.ListDeclined()
	if err != nil {
		return out
	}
	for _, d := range declined {
		e.mu.Lock()
		quiet := e.notAsking[askKey(d.GameID, d.PeerID, d.Root)]
		e.mu.Unlock()
		if quiet {
			continue
		}
		w := WaitingThere{GameID: d.GameID, Root: d.Root}
		w.Peer.ID, w.Peer.Name = d.PeerID, d.PeerName
		out = append(out, w)
	}
	return out
}

func askKey(gameID, peerID, root string) string {
	return strings.Join([]string{gameID, peerID, root}, "\x00")
}

// noteAsking remembers whether the peer is asking its user about a location,
// from its latest answer. Only a "no" is kept: a device that has not answered
// since this one started, or is of a version that does not say, is taken to
// be, as it still holds the copy declined here.
func (e *Engine) noteAsking(gameID string, peer Peer, root string, remote ManifestResponse) {
	quiet := remote.Undecided != nil && !remote.asks(root)
	key := askKey(gameID, peer.ID, root)
	e.mu.Lock()
	changed := e.notAsking[key] != quiet
	if quiet {
		if e.notAsking == nil {
			e.notAsking = map[string]bool{}
		}
		e.notAsking[key] = true
	} else {
		delete(e.notAsking, key)
	}
	e.mu.Unlock()
	if changed && e.Store.PeerNote(gameID, peer.ID, store.DeclinedNote(root)) != "" {
		e.questionsChanged(gameID)
	}
}

// questionsChanged has the interface look again at what waits on somebody.
func (e *Engine) questionsChanged(gameID string) {
	if e.Progress.OnConflict != nil {
		e.Progress.OnConflict(gameID)
	}
}
