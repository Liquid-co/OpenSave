package syncengine

import "github.com/opensave/opensave/internal/store"

// A choice made on this device that a peer has not acted on yet, and that
// this device's own next sync must not undo (GitHub #81, #85). Since #42 a
// side equal to the agreed base counts as unchanged, so the other side's
// state, which simply hasn't caught up, read as a change to take:
//
//   - "Keep mine" records this device's save as agreed and asks the peer to
//     take it. The peer still held the version declined, and this device's
//     next sync took that version back. "Keep both" goes on with this device's
//     save too, and the same question is asked of an extra save location.
//   - A branch switch made by hand left the peer on the old branch, and this
//     device's next sync followed the peer back to it.
//
// So the choice is noted, per game and peer, kept across restarts
// (store.PeerNote), and while the peer still holds exactly what the choice
// was about, this device asks the peer to act on it instead of taking the
// peer's state. A note never outlives its reason: it is cleared as soon as the
// peer holds anything else (it took this device's save or branch, or moved on
// with a change of its own, which is then taken as usual), on untrack and
// unpair (store.ForgetGameSyncState, store.UnpairPeer), and on a further
// switch made by hand (NoteBranchSwitch).

// stillDeclined reports whether the peer still holds exactly the copy of one
// save location that "Keep mine" declined, and clears the note once it
// doesn't. root is "" for the main save folder.
func (e *Engine) stillDeclined(gameID string, peer Peer, root, localHash, remoteHash string) bool {
	declined := e.Store.PeerNote(gameID, peer.ID, store.DeclinedNote(root))
	if declined == "" {
		return false
	}
	if remoteHash != declined || remoteHash == localHash {
		e.Store.ClearPeerNote(gameID, peer.ID, store.DeclinedNote(root))
		return false
	}
	return true
}

// standoff is a save declined here that the peer goes on offering: the two
// states, how many times the peer had asked this device to pull when it was
// last looked at, and how many times in a row it has asked since.
type standoff struct {
	local, remote string
	asked, rounds int
}

// bothDeclined reports whether the peer has declined this device's save in
// turn: both were told "Keep mine". Each then asked the other to take its
// save and was answered with the same request, some twenty times a second,
// and neither said that the two still differ. The two answers contradict each
// other, so there is still something to decide, and the caller asks again.
//
// A peer whose user has not answered yet does not ask this device to pull, so
// being asked, again and again with neither save changed, is what tells the
// two apart (as in pushloop.go).
func (e *Engine) bothDeclined(gameID string, peer Peer, root, localHash, remoteHash string) bool {
	e.loopMu.Lock()
	defer e.loopMu.Unlock()
	asked := e.timesAsked[loopKey(gameID, peer.ID)]
	key := loopKey(gameID, peer.ID) + "\x00" + root
	if e.standoffs == nil {
		e.standoffs = map[string]standoff{}
	}
	prev, seen := e.standoffs[key]
	if !seen || prev.local != localHash || prev.remote != remoteHash {
		e.standoffs[key] = standoff{local: localHash, remote: remoteHash, asked: asked}
		return false
	}
	if asked == prev.asked {
		return false
	}
	prev.asked = asked
	prev.rounds++
	e.standoffs[key] = prev
	if prev.rounds < pushLoopRounds {
		return false
	}
	delete(e.standoffs, key)
	return true
}

// notFollowedYet reports whether the peer is still on the branch this device
// was switched away from by hand, and clears the note once it isn't: on this
// device's branch it has followed, and on any other it has moved on, and is
// followed as before.
func (e *Engine) notFollowedYet(gameID string, peer Peer, peerBranch string) bool {
	left := e.Store.PeerNote(gameID, peer.ID, store.NoteLeftBranch)
	if left == "" {
		return false
	}
	if peerBranch != left {
		e.Store.ClearPeerNote(gameID, peer.ID, store.NoteLeftBranch)
		return false
	}
	return true
}

// NoteBranchSwitch records that a game was switched by hand away from branch
// from: each peer still there is asked to follow, not followed back. It
// replaces every note the game had, a "Keep mine" included: that was about a
// save on the branch left behind.
func (e *Engine) NoteBranchSwitch(gameID, from string) {
	e.Store.ClearDeclined(gameID)
	e.Store.ClearGameNotes(gameID, store.NoteLeftBranch)
	if from == "" {
		return
	}
	peers, err := e.Store.ListPeers()
	if err != nil {
		return
	}
	for _, p := range peers {
		_ = e.Store.SetPeerNote(gameID, p.ID, store.NoteLeftBranch, from)
	}
}
