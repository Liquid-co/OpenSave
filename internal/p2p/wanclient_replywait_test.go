package p2p

import (
	"context"
	"testing"
	"time"
)

// A request waits wanRequestTimeout for its reply, however long the caller's
// own deadline: a sync runs under 30 minutes, and a request or reply the relay
// dropped kept the sync waiting all of that, where it should have failed and
// been retried.
func TestReplyWait_NotTheCallersWholeDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if got := replyWait(ctx); got != wanRequestTimeout {
		t.Errorf("under a 30-minute deadline a reply is waited for %v, want %v", got, wanRequestTimeout)
	}
	if got := replyWait(context.Background()); got != wanRequestTimeout {
		t.Errorf("with no deadline a reply is waited for %v, want %v", got, wanRequestTimeout)
	}
}

// A request whose answer legitimately takes longer asks for it, and gets it;
// asking for less than the floor changes nothing.
func TestReplyWait_LongerWhenAskedFor(t *testing.T) {
	if got := replyWait(withReplyWait(context.Background(), 3*time.Minute)); got != 3*time.Minute {
		t.Errorf("asked for 3m, waits %v", got)
	}
	if got := replyWait(withReplyWait(context.Background(), time.Second)); got != wanRequestTimeout {
		t.Errorf("asked for 1s, waits %v; want the floor %v", got, wanRequestTimeout)
	}
}

// Every frame from a paired peer is presence; only a change, or a last-seen
// time going stale, is written. A write per frame held up the one goroutine
// that reads the relay behind the disk.
func TestTrackPresence_WritesOnlyWhenDue(t *testing.T) {
	f := newRaceFixture(t, false)
	peer, err := f.s.GetPeer(f.peer.ID)
	if err != nil {
		t.Fatal(err)
	}
	peer.Status = "online"
	peer.Address = "relay"
	seen := time.Now().Add(-time.Second).UnixMilli()
	peer.LastSeenMs = seen
	if err := f.s.UpdatePeer(peer); err != nil {
		t.Fatal(err)
	}
	w := &WanClient{engine: f.e, discovered: map[string]WanPeer{}}
	ping := RelayMessage{Type: "ping", From: f.peer.ID, Port: peer.Port}

	w.trackPresence(ping)
	if got, _ := f.s.GetPeer(f.peer.ID); got.LastSeenMs != seen {
		t.Errorf("a heartbeat right after the last write was written again (last seen %d → %d)", seen, got.LastSeenMs)
	}

	stale := time.Now().Add(-wanPresenceWriteEvery - time.Second).UnixMilli()
	peer.LastSeenMs = stale
	if err := f.s.UpdatePeer(peer); err != nil {
		t.Fatal(err)
	}
	w.trackPresence(ping)
	if got, _ := f.s.GetPeer(f.peer.ID); got.LastSeenMs <= stale {
		t.Errorf("a stale last-seen time was not refreshed (%d)", got.LastSeenMs)
	}

	w.trackPresence(RelayMessage{Type: "ping", From: f.peer.ID, Port: peer.Port + 1})
	if got, _ := f.s.GetPeer(f.peer.ID); got.Port != peer.Port+1 {
		t.Errorf("a new port was not written at once: %d, want %d", got.Port, peer.Port+1)
	}
}

// A peer that restarts is asked nothing it still knows of, and is synced with
// at once. A device back within seconds never read as offline, and a sync that
// had asked it for its files waited out the whole reply wait.
func TestPeerRestarted(t *testing.T) {
	f := newRaceFixture(t, false)
	w := newWanClient(f.e)
	gone, others := make(chan struct{}), make(chan struct{})
	w.pending["a"] = pendingRequest{ch: make(chan RelayMessage, 1), peerID: f.peer.ID, gone: gone}
	w.pending["b"] = pendingRequest{ch: make(chan RelayMessage, 1), peerID: "another", gone: others}
	isClosed := func(ch chan struct{}) bool {
		select {
		case <-ch:
			return true
		default:
			return false
		}
	}
	hear := func(run string) bool { return w.peerRestarted(RelayMessage{Type: "ping", From: f.peer.ID, Run: run}) }

	if hear("") || hear("one") || hear("one") || hear("") {
		t.Error("a peer not known to have run before read as restarted")
	}
	if hear("two") || isClosed(gone) {
		t.Error("two restarts within moments were both believed")
	}
	w.runs[f.peer.ID] = peerRun{"one", time.Now().Add(-time.Minute)}
	if !hear("two") {
		t.Error("the restart was not noticed")
	}
	if !isClosed(gone) || isClosed(others) || len(w.pending) != 1 {
		t.Error("want the requests to that peer given up, and no others")
	}
	if hear("two") {
		t.Error("one restart was noticed twice")
	}

	// Seen in the room before it was paired, and closed right after.
	delete(w.runs, f.peer.ID)
	w.recordDiscovered(RelayMessage{Type: "hello", From: f.peer.ID, DeviceName: "Deck", Run: "two"})
	if !hear("three") {
		t.Error("the restart of a device paired just now was not noticed")
	}
}

// A device that says it is closing is offline from then on, and what it was
// asked is not waited for.
func TestPeerLeft(t *testing.T) {
	f := newRaceFixture(t, false)
	w := newWanClient(f.e)
	peer, err := f.s.GetPeer(f.peer.ID)
	if err != nil {
		t.Fatal(err)
	}
	peer.Address = "relay"
	if err := f.s.UpdatePeer(peer); err != nil {
		t.Fatal(err)
	}
	hear := func(kind, run string) {
		w.handleMessage(context.Background(), RelayMessage{Type: kind, From: peer.ID, Run: run, DeviceName: "Deck"})
	}
	online := func() bool {
		p, err := f.s.GetPeer(peer.ID)
		return err == nil && p.Status == "online" && w.HasDiscovered(peer.ID)
	}
	hear("ping", "one")
	gone := make(chan struct{})
	w.pending["a"] = pendingRequest{ch: make(chan RelayMessage, 1), peerID: peer.ID, gone: gone}
	hear("bye", "the one before")
	if !online() || len(w.pending) != 1 {
		t.Error("the goodbye of an earlier run was taken for this one's")
	}
	hear("bye", "one")
	if online() || len(w.pending) != 0 {
		t.Error("a device that said it closes still counts as there")
	}
	hear("ping", "two")
	if !online() {
		t.Error("not there again after it came back")
	}
}
