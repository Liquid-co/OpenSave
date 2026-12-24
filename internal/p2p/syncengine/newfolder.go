package syncengine

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/opensave/opensave/internal/delta"
)

// A save location given another folder, and the devices this one syncs with
// (internal/store/new_folder.go).
//
// On this device the old agreement is gone with the folder, and its next sync
// meets the peer as it would the first time: an empty folder is filled, the
// same save is agreed on, and another one is asked about.
//
// The peer still has its side of that agreement. Asking for the save, it would
// find that this device had changed some files and deleted others, and do the
// same — and one on an earlier version cannot be told otherwise. So until the
// folder is settled it is not given the location to read. This device is the
// one that syncs, and whoever is at it is the one who knows why the folder
// changed.

// NewFolderMessage is the answer to a manifest request for a save in a folder
// not yet settled with the asker. It contains HeldMessage, by which versions
// from before it pass the game over for now and take nothing.
const NewFolderMessage = "This device keeps this game in another save folder now, and has not settled what it holds with yours yet. " + HeldMessage

func isNewFolder(err error) bool {
	return err != nil && strings.Contains(err.Error(), NewFolderMessage)
}

// WithholdFrom is what to answer a manifest request for the game from a peer
// that is to be turned away, and "" where it is not. Its main save folder is
// another one now, or the save in it was put back and the peer can have a later
// one (putback.go). theirs is ManifestQuery.NewFolders.
func (e *Engine) WithholdFrom(gameID, peerID string, theirs []string) string {
	switch {
	case e.Store.NewFolder(gameID, peerID, delta.PrimaryRoot) && !slices.Contains(theirs, delta.PrimaryRoot):
		return NewFolderMessage
	case e.Store.WithheldPutBack(gameID, peerID):
		return HeldMessage
	}
	return ""
}

// WithoutNewFolders is a manifest to serve a peer, without the locations that
// are in another folder now: to the peer, one this device cannot read for the
// moment, and leaves alone. whole is false when one was left out.
func (e *Engine) WithoutNewFolders(gameID, peerID string, theirs []string, m delta.Manifest) (out delta.Manifest, whole bool) {
	if len(m.Extra) == 0 {
		return m, true
	}
	fresh := e.Store.NewFolders(gameID, peerID)
	extra := make(map[string]delta.RootManifest, len(m.Extra))
	for name, root := range m.Extra {
		if !slices.Contains(fresh, name) || slices.Contains(theirs, name) {
			extra[name] = root
		}
	}
	if len(extra) == len(m.Extra) {
		return m, true
	}
	m.Extra = extra
	return m, false
}

// GivenNewFolders lists the locations of the game in another folder than when
// this device last synced with the peer: ManifestResponse.NewFolders. Not one
// merely tracked again where it was, which is to be settled too.
func (e *Engine) GivenNewFolders(gameID, peerID string) (out []string) {
	since := e.Store.FoldersSince(gameID)
	for _, root := range e.Store.NewFolders(gameID, peerID) {
		if since[root] > 0 {
			out = append(out, root)
		}
	}
	return out
}

// fetchManifest asks a peer for its save, saying which folders of the game
// this device has yet to settle with it, and whether the game syncs by itself
// here. What the peer says of that is taken from its answer.
func (e *Engine) fetchManifest(ctx context.Context, peer Peer, gameID string, q ManifestQuery) (ManifestResponse, error) {
	q.NewFolders = e.Store.NewFolders(gameID, peer.ID)
	q.AutoSync = e.AutoSyncOf(gameID)
	asked := time.Now().UnixMilli()
	answer, err := e.Transport.FetchManifest(ctx, peer, gameID, q)
	answer.asked = asked
	if err == nil {
		e.TakeAutoSync(gameID, peer.ID, answer.AutoSync)
	}
	return answer, err
}

// SaveFolderChanged drops what is remembered, outside the database, of the
// save in the folder the game was in: what was served of it, and a question
// about it, which would go on showing files that are not the game's any more.
func (e *Engine) SaveFolderChanged(gameID string) {
	e.ForgetServed(gameID)
	e.clearConflict(gameID)
}

// inFolder runs record, which writes down what a comparison found, if the
// game's main save folder is still the one it was compared in: since is
// store.SaveFolderSince from before it was read. A folder cannot be changed
// while this runs (TryTopologyMutation waits for readers). It reports whether
// record ran.
func (e *Engine) inFolder(ctx context.Context, gameID string, since int64, record func()) bool {
	done, err := e.Reading(ctx, gameID)
	if err != nil {
		return false
	}
	defer done()
	if e.Store.SaveFolderSince(gameID) != since {
		return false
	}
	record()
	return true
}
