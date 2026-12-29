package api

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/opensave/opensave/internal/store"
)

// "Same look on my other devices" (p2p/look.go). The window keeps how the app
// looks; when it shares it, it hands it here, and takes back whichever look is
// newest — its own, or one another device sent since.

// GET /api/look
func (s *Server) handleGetLook(w http.ResponseWriter, r *http.Request) {
	l, err := s.Daemon.Store.GetSharedLook()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// POST /api/look {look, changedMs, shared}. A look older than the one kept is
// not taken: the answer is the newer one, for the window to use instead.
func (s *Server) handlePutLook(w http.ResponseWriter, r *http.Request) {
	var body store.SharedLook
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, store.MaxLookBytes+4096)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "a look is {look, changedMs, shared}")
		return
	}
	if body.Look != "" && !json.Valid([]byte(body.Look)) {
		writeError(w, http.StatusBadRequest, "the look is not JSON")
		return
	}
	kept, err := s.Daemon.Store.GetSharedLook()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	turnedOn := body.Shared && !kept.Shared
	next := kept
	next.Shared = body.Shared
	if body.Look != "" && body.ChangedMs >= kept.ChangedMs {
		next.Look, next.ChangedMs = body.Look, body.ChangedMs
	}
	if err := s.Daemon.Store.SetSharedLook(next); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Just turned on: the other devices' looks may be newer, so ask now rather
	// than at the next pull.
	if turnedOn {
		s.Daemon.P2P.GoSync(func(ctx context.Context) { s.Daemon.P2P.PullLooks(ctx) })
	}
	writeJSON(w, http.StatusOK, next)
}
