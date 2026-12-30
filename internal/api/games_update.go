package api

import (
	"sync"
	"time"
)

// The dashboard's list of games, sent again after something changed.
//
// The list is the whole library, and making it reads every game, its branches
// and its snapshots: 70 ms for a hundred games. Sent for each of a hundred
// games two other devices confirm once a minute, that was fourteen seconds of
// work a minute to redraw a time of day.

// What a sync did or confirmed is on screen gamesUpdateSoon after it, and
// again at most every gamesUpdateGap while more keeps coming. What someone
// does in the window itself is sent at once (BroadcastGamesUpdate).
var (
	gamesUpdateSoon = 500 * time.Millisecond
	gamesUpdateGap  = 10 * time.Second
)

// soon runs send once for any number of asks.
type soon struct {
	mu      sync.Mutex
	pending bool
	last    time.Time
}

func (s *soon) ask(send func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending {
		return
	}
	s.pending = true
	time.AfterFunc(max(gamesUpdateSoon, time.Until(s.last.Add(gamesUpdateGap))), func() {
		// Before sending, so a change during it is sent again.
		s.mu.Lock()
		s.pending, s.last = false, time.Now()
		s.mu.Unlock()
		send()
	})
}

// BroadcastGamesUpdate pushes the current games state to all dashboard
// clients (called after any mutation). A client that connects later is sent
// everything (Hub.InitPayload).
func (s *Server) BroadcastGamesUpdate() {
	if s.Hub.ClientCount() == 0 {
		return
	}
	s.Hub.Broadcast("games-update", s.gamesPayload())
}

// gamesUpdateLater is BroadcastGamesUpdate for what happens by itself, and
// can happen many times in a row.
func (s *Server) gamesUpdateLater() {
	if s.Hub.ClientCount() == 0 {
		return
	}
	s.gamesUpdate.ask(s.BroadcastGamesUpdate)
}
