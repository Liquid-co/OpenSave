package syncengine

import (
	"errors"
	"sync"
)

// An answer to a question about a save takes as long as the other device's save
// takes to come, and until then the question is still open. Answered again
// meanwhile, in another window or in the terminal, both answers were carried out
// at once: each put its files in place over the other's, and the first to fail
// left the save part-way.

// ErrAnswering is what a question answered again fails with while the first
// answer is being carried out.
var ErrAnswering = errors.New("the answer you gave is still being carried out")

// answers are the questions being answered: by game, the lock that lets one be
// carried out at a time, and by game and save location, those under way.
type answers struct {
	mu    sync.Mutex
	games map[string]*sync.Mutex
	open  map[string]bool
}

// answering holds a question for one answer: of a game's save location, ""
// being the main one. An answer about another location of the game is waited
// for. done is nil when the question is being answered already.
func (e *Engine) answering(gameID, root string) (done func()) {
	key := rootConflictKey(gameID, root)
	a := &e.answers
	a.mu.Lock()
	if a.open[key] {
		a.mu.Unlock()
		return nil
	}
	if a.open == nil {
		a.open, a.games = map[string]bool{}, map[string]*sync.Mutex{}
	}
	a.open[key] = true
	game := a.games[gameID]
	if game == nil {
		game = &sync.Mutex{}
		a.games[gameID] = game
	}
	a.mu.Unlock()
	game.Lock()
	return func() {
		game.Unlock()
		a.mu.Lock()
		delete(a.open, key)
		a.mu.Unlock()
	}
}

// Answering reports whether an answer about a game's save location is being
// carried out.
func (e *Engine) Answering(gameID, root string) bool {
	e.answers.mu.Lock()
	defer e.answers.mu.Unlock()
	return e.answers.open[rootConflictKey(gameID, root)]
}
