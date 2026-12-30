package api

import (
	"context"
	"net/http"
	"sort"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/opensave/opensave/internal/store"
)

// What the conflict dialog shows beside the two saves, each from a record
// rather than a guess (the board's rules, ConflictV4):
//
//   - since when: this device's record of the last sync both sides agreed
//     on with that device;
//   - play: the sessions each device saw from then on. None seen reads "Not
//     recorded", never 0 — a game that was not recognised was still played;
//   - the other device's clock against this one's, because its times are its
//     own: the dialog says so when they are more than two minutes apart;
//   - for a file only one side has, whether both held it at that sync, which
//     makes it gone from the other side rather than new on this one.
//
// File dates are not among them, and nothing here picks a side.

// conflictSide is one device's play since the last sync.
type conflictSide struct {
	// Recorded is whether any session was seen; without one, the rest say
	// nothing.
	Recorded     bool  `json:"recorded"`
	PlayedMs     int64 `json:"playedMs"`
	LastPlayedMs int64 `json:"lastPlayedMs"`
	PlayingNow   bool  `json:"playingNow"`
	// Sessions are [start, end] on that device's clock, oldest first.
	Sessions [][2]int64 `json:"sessions"`
}

type conflictFacts struct {
	// LastSyncedMs is 0 when the two never finished a sync of this game.
	LastSyncedMs int64 `json:"lastSyncedMs"`
	// NewFolder is whether the save here is in a folder the game was given
	// since: the two synced before, but not this save.
	NewFolder bool         `json:"newFolder"`
	Here      conflictSide `json:"here"`
	Peer      conflictSide `json:"peer"`
	// ClockSkewMs is the other device's clock minus this one's, when known.
	ClockKnown  bool  `json:"clockKnown"`
	ClockSkewMs int64 `json:"clockSkewMs"`
	// LineageKnown: SharedBefore can be trusted. Paths among the differing
	// files that only one side has and that both held at the last sync.
	LineageKnown bool     `json:"lineageKnown"`
	SharedBefore []string `json:"sharedBefore"`
}

// conflictSessionsShown caps the sessions drawn per device.
const conflictSessionsShown = 60

// peerPlayWait bounds asking the other device for its newest sessions: the
// dialog opens with what is kept if it does not answer in time.
const peerPlayWait = 4 * time.Second

// GET /api/games/{gameId}/conflict-facts?peer=<id>[&root=<name>]
func (s *Server) handleConflictFacts(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	peerID := r.URL.Query().Get("peer")
	root := r.URL.Query().Get("root")
	if _, err := s.Daemon.Store.GetGame(gameID); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if _, err := s.Daemon.Store.GetPeer(peerID); err != nil {
		writeError(w, http.StatusNotFound, "no paired device with that id")
		return
	}

	facts := conflictFacts{SharedBefore: []string{}}
	// A game tracked again is to be settled with the device too, in the folder
	// it always had as like as not.
	folderSince := s.Daemon.Store.FoldersSince(gameID)[root]
	facts.NewFolder = s.Daemon.Store.NewFolder(gameID, peerID, root) && folderSince > 0
	if synced, err := s.Daemon.Store.GameLastSynced(gameID); err == nil {
		if at, err := time.Parse(time.RFC3339Nano, synced[peerID]); err == nil {
			facts.LastSyncedMs = at.UnixMilli()
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), peerPlayWait)
	skew, known := s.Daemon.P2P.RefreshPeerPlay(ctx, peerID)
	cancel()
	facts.ClockKnown, facts.ClockSkewMs = known, skew.Milliseconds()

	// What was played here before the folder changed was played on the save in
	// the old one. Counted for the one in this, a save nobody had touched was
	// the one with the most play time.
	hereSince := facts.LastSyncedMs
	if facts.NewFolder {
		hereSince = max(hereSince, folderSince)
	}
	if here, err := s.Daemon.Store.SessionsOfGameSince(gameID, hereSince, 0); err == nil {
		facts.Here = sideOf(here, hereSince)
	}
	if since := s.Daemon.PlayingSince(gameID); !since.IsZero() {
		facts.Here.PlayingNow = true
		facts.Here.Recorded = true
		start := max(since.UnixMilli(), hereSince)
		facts.Here.PlayedMs += time.Now().UnixMilli() - start
		facts.Here.LastPlayedMs = time.Now().UnixMilli()
	}
	// The other device's sessions are on its clock and the mark on this one's;
	// within the two minutes the dialog lets pass without a word, that is
	// close enough to say which came after it.
	if there, err := s.Daemon.Store.PeerSessionsOfGame(peerID, gameID, facts.LastSyncedMs, 0); err == nil {
		facts.Peer = sideOf(there, facts.LastSyncedMs)
	}

	// Only the save folder has a record per device of what both held; a
	// game's other locations are told apart by content alone.
	if root == "" && facts.LastSyncedMs > 0 {
		if conflict, ok := s.Daemon.P2P.Sync.ActiveConflicts()[gameID]; ok && conflict.Peer.ID == peerID {
			if files, dirs, err := s.Daemon.Store.GetSyncState(gameID, peerID); err == nil {
				shared := make(map[string]bool, len(files)+len(dirs))
				for _, f := range files {
					shared[f] = true
				}
				for _, d := range dirs {
					shared[d] = true
				}
				facts.LineageKnown = true
				for _, d := range conflict.DiffFiles {
					if d.Status != "changed" && shared[d.Path] {
						facts.SharedBefore = append(facts.SharedBefore, d.Path)
					}
				}
				sort.Strings(facts.SharedBefore)
			}
		}
	}
	writeJSON(w, http.StatusOK, facts)
}

// sideOf sums a device's sessions from the mark, counting only the part of a
// session that came after it.
func sideOf(list []store.PlaySession, sinceMs int64) conflictSide {
	side := conflictSide{Sessions: [][2]int64{}}
	for _, p := range list {
		start := max(p.StartedMs, sinceMs)
		if p.EndedMs < start {
			continue
		}
		side.Recorded = true
		side.PlayedMs += p.EndedMs - start
		side.LastPlayedMs = max(side.LastPlayedMs, p.EndedMs)
		side.Sessions = append(side.Sessions, [2]int64{start, p.EndedMs})
	}
	if n := len(side.Sessions); n > conflictSessionsShown {
		side.Sessions = side.Sessions[n-conflictSessionsShown:]
	}
	return side
}
