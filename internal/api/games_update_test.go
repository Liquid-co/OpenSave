package api

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestSoon_GathersAsksAndLosesNone(t *testing.T) {
	wasSoon, wasGap := gamesUpdateSoon, gamesUpdateGap
	gamesUpdateSoon, gamesUpdateGap = 20*time.Millisecond, 200*time.Millisecond
	defer func() { gamesUpdateSoon, gamesUpdateGap = wasSoon, wasGap }()
	var s soon
	var sent atomic.Int32
	send := func() { sent.Add(1) }
	waitFor := func(n int32) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); sent.Load() < n; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("sent %d times, want %d", sent.Load(), n)
			}
		}
	}
	for range 200 {
		s.ask(send)
	}
	waitFor(1)
	first := time.Now()
	s.ask(send) // after the send: a change of its own
	waitFor(2)
	if gap := time.Since(first); gap < 150*time.Millisecond {
		t.Errorf("sent again after %v, want the gap kept", gap)
	}
	time.Sleep(300 * time.Millisecond)
	if n := sent.Load(); n != 2 {
		t.Errorf("sent %d times for two bursts, want 2", n)
	}
}
