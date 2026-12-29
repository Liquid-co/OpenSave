package p2p

// "Same look on my other devices": how the app looks, passed between paired
// devices that both have it on (store.SharedLook).
//
// Asked for, like play sessions (playsessions.go): each device asks the
// paired devices online for their look every few minutes, over the same
// signed path as everything else, and takes one that was changed later than
// its own. A device answers with its look only while it shares it, and takes
// another's only while it shares its own. The look is the app's JSON; the app
// checks it again before using it (lib/sharedlook.js), as it does a theme
// file someone sent.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/opensave/opensave/internal/store"
)

const lookRoute = "/look"

// lookReply is a device's answer: its look when it shares it, and otherwise
// only that it does not.
type lookReply struct {
	Shared    bool   `json:"shared"`
	Look      string `json:"look,omitempty"`
	ChangedMs int64  `json:"changedMs,omitempty"`
}

// errLookUnsupported is a device on a build without the route.
var errLookUnsupported = errors.New("this device's version does not share its look")

// lookForPeers is this device's answer.
func (e *Engine) lookForPeers() lookReply {
	l, err := e.Store.GetSharedLook()
	if err != nil || !l.Shared || l.Look == "" {
		return lookReply{}
	}
	return lookReply{Shared: true, Look: l.Look, ChangedMs: l.ChangedMs}
}

// handleLook answers a paired device on the LAN (requirePairedPeer).
func (e *Engine) handleLook(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 1024))
	jsonOK(w, e.lookForPeers())
}

func (e *Engine) fetchLook(ctx context.Context, peer store.Peer) (lookReply, error) {
	var out lookReply
	if peer.Address == "relay" {
		if e.Wan == nil {
			return out, errors.New("no relay connection")
		}
		raw, err := e.Wan.Request(ctx, peer.ID, lookRoute, http.MethodPost, map[string]any{})
		if err != nil {
			if strings.Contains(err.Error(), "not supported over WAN") {
				return out, errLookUnsupported
			}
			return out, err
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return out, fmt.Errorf("unreadable look: %w", err)
		}
		return out, nil
	}
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	body := []byte("{}")
	url := fmt.Sprintf("http://%s:%d/api/p2p%s", peer.Address, peer.Port, lookRoute)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	e.signLANRequest(req, peer.ID, body)
	if err := doJSON(req, &out); err != nil {
		if strings.Contains(err.Error(), "returned 404") || strings.Contains(err.Error(), "returned 405") {
			return out, errLookUnsupported
		}
		return out, err
	}
	return out, nil
}

// lookSkips remembers devices without the route, as playSkips does.
var lookSkips = &playUnsupported{until: map[string]time.Time{}}

// PullLooks takes the newest look among the paired devices online that share
// theirs, when this one shares its own. Reports whether it took one.
func (e *Engine) PullLooks(ctx context.Context) bool {
	mine, err := e.Store.GetSharedLook()
	if err != nil || !mine.Shared {
		return false
	}
	peers, err := e.Store.ListPeers()
	if err != nil {
		return false
	}
	newest := mine
	from := ""
	for _, p := range peers {
		if ctx.Err() != nil {
			break
		}
		if p.Status != "online" || lookSkips.skip(p.ID, time.Now()) {
			continue
		}
		reply, err := e.fetchLook(ctx, p)
		if errors.Is(err, errLookUnsupported) {
			lookSkips.mark(p.ID, time.Now())
			continue
		}
		if err != nil || !reply.Shared || reply.Look == "" || len(reply.Look) > store.MaxLookBytes || !json.Valid([]byte(reply.Look)) {
			continue
		}
		if reply.ChangedMs > newest.ChangedMs {
			newest = store.SharedLook{Look: reply.Look, ChangedMs: reply.ChangedMs, Shared: true}
			from = p.Name
		}
	}
	if from == "" {
		return false
	}
	if err := e.Store.SetSharedLook(newest); err != nil {
		e.Log("warn", fmt.Sprintf("could not take the look from %s: %v", from, err))
		return false
	}
	e.Log("info", fmt.Sprintf("took the app's look from %s, changed there more recently", from))
	if e.OnLookChanged != nil {
		e.OnLookChanged(newest)
	}
	return true
}
