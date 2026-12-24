package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/opensave/opensave/testutil"
)

// Five devices that share one game, each paired with each. A question is
// always between two saves, so what matters with this many is how often
// somebody is asked before all of them hold the one save that person wants.

func manyDevices(t *testing.T, name string, n int) ([]*testutil.TestDaemon, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("many-daemon test; skipped under -short")
	}
	all := make([]*testutil.TestDaemon, n)
	for i := range all {
		all[i] = testutil.NewTestDaemon(t, fmt.Sprintf("%s-%c", name, 'A'+i))
		for _, other := range all[:i] {
			other.PairWith(all[i])
		}
	}
	defer suppressSyncOnTrack(all...)()
	all[0].WriteSave("slot1.sav", "shared")
	gameID := all[0].TrackGame(name)
	for _, d := range all[1:] {
		d.API(http.MethodPost, "/api/games", map[string]string{"name": name, "savePath": d.SaveDir}, nil)
	}
	if !testutil.WaitFor(90*time.Second, func() bool {
		agreed := true
		for _, d := range all {
			for _, other := range all {
				if d != other && d.Daemon.Store.GetAgreedHash(gameID, other.NodeID()) == "" {
					agreed = false
					syncTo(d, gameID, other.NodeID())
				}
			}
		}
		return agreed && all[n-1].ReadSave("slot1.sav") == "shared"
	}) {
		t.Fatal("setup: the devices never came to hold one save")
	}
	time.Sleep(syncSettleWindow)
	return all, gameID
}

// whoAsks waits until the devices that ask are the wanted ones ("BC"), and
// reports which did.
func whoAsks(all []*testutil.TestDaemon, gameID, wanted string) (asks string) {
	testutil.WaitFor(45*time.Second, func() bool {
		asks = ""
		for i, d := range all {
			if hasConflict(d, gameID) {
				asks += string(rune('A' + i))
			}
		}
		return asks == wanted
	})
	return asks
}

// answerAll goes from one device to the next, the one with the wanted save
// first, and answers each until it stops asking: "This device" where that
// save is, the other device's where it isn't. It returns how many answers it
// took until all of them held it.
func answerAll(t *testing.T, all []*testutil.TestDaemon, gameID, want string) int {
	t.Helper()
	answers := 0
	log := []string{}
	settled := func() bool {
		for _, d := range all {
			if d.ReadSave("slot1.sav") != want || hasConflict(d, gameID) {
				return false
			}
		}
		return true
	}
	for start := time.Now(); !settled() && time.Since(start) < 90*time.Second*testutil.TimeoutScale; {
		for i, d := range all {
			for testutil.WaitFor(2*time.Second, func() bool { return hasConflict(d, gameID) }) {
				q := d.Daemon.P2P.Sync.ActiveConflicts()[gameID]
				answer := "keep-remote"
				if d.ReadSave("slot1.sav") == want {
					answer = "keep-local"
				}
				log = append(log, fmt.Sprintf("%c, about %s: %s", 'A'+i, q.Peer.Name, answer))
				d.APIStatus(http.MethodPost, "/api/games/"+gameID+"/resolve-conflict", map[string]string{"peerId": q.Peer.ID, "resolution": answer}, nil)
				answers++
				// Applied in the background: the next question is another one.
				testutil.WaitFor(20*time.Second, func() bool {
					now, asks := d.Daemon.P2P.Sync.ActiveConflicts()[gameID]
					return !asks || now.Peer.ID != q.Peer.ID
				})
				if answers > 40 {
					t.Fatalf("asked without end:\n%s", strings.Join(log, "\n"))
				}
			}
			for _, w := range waitingThere(d) {
				log = append(log, fmt.Sprintf("  %c says %s is waiting", 'A'+i, w.Peer.Name))
			}
		}
	}
	t.Logf("%d answers:\n%s", answers, strings.Join(log, "\n"))
	for i, d := range all {
		if got := d.ReadSave("slot1.sav"); got != want {
			t.Errorf("%c holds %q, want %q", 'A'+i, got, want)
		}
		// One that took it from a third device says so at the next check, here
		// made by hand.
		for _, w := range waitingThere(d) {
			syncTo(d, gameID, w.Peer.ID)
		}
		if n := len(waitingThere(d)); n != 0 {
			t.Errorf("all is settled, and %c still says that %d answers are wanted elsewhere", 'A'+i, n)
		}
	}
	return answers
}

// Two of the five played on their own. They are the ones that ask; the other
// three just take the outcome.
func TestManyDevices_OnlyThoseThatChangedAsk(t *testing.T) {
	all, gameID := manyDevices(t, "ManyTwo", 5)
	all[0].WriteSave("slot1.sav", "A-version")
	all[1].WriteSave("slot1.sav", "B-version")
	if got := whoAsks(all, gameID, "AB"); got != "AB" {
		t.Errorf("asking: %q, want only the two that changed", got)
	}
	if n := answerAll(t, all, gameID, "A-version"); n > 2 {
		t.Errorf("%d answers for two saves", n)
	}
}

// Every one of the five played on its own.
func TestManyDevices_AllChanged(t *testing.T) {
	all, gameID := manyDevices(t, "ManyFive", 5)
	for i, d := range all {
		d.WriteSave("slot1.sav", fmt.Sprintf("%c-version", 'A'+i))
	}
	if got := whoAsks(all, gameID, "ABCDE"); got != "ABCDE" {
		t.Errorf("asking: %q, want all five", got)
	}
	// Four saves to decline where the wanted one is, and one answer on each of
	// the other devices.
	if n := answerAll(t, all, gameID, "A-version"); n > 8 {
		t.Errorf("%d answers for five saves", n)
	}
}

// One was away while the other four went on together, and comes back with
// changes of its own. It is asked once, not about each of the four copies of
// the other save; and its save being the wanted one, one answer on any of the
// four is enough for all of them.
func TestManyDevices_OneWasAway(t *testing.T) {
	all, gameID := manyDevices(t, "ManyAway", 5)
	b := all[1]
	b.API(http.MethodPost, "/api/sync/pause", map[string]any{"untilRestart": true}, nil)
	all[0].WriteSave("slot1.sav", "A-version")
	b.WriteSave("slot1.sav", "B-version")
	if !testutil.WaitFor(45*time.Second, func() bool {
		for i, d := range all {
			if i != 1 && d.ReadSave("slot1.sav") != "A-version" {
				return false
			}
		}
		return true
	}) {
		t.Fatal("setup: the others never took A's save")
	}
	time.Sleep(syncSettleWindow)
	b.API(http.MethodPost, "/api/sync/resume", nil, nil)
	b.API(http.MethodPost, "/api/games/"+gameID+"/sync", nil, nil)
	if !testutil.WaitFor(45*time.Second, func() bool { return hasConflict(b, gameID) }) {
		t.Fatal("the device that was away has its own save, and nobody is asked")
	}
	if n := answerAll(t, all, gameID, "B-version"); n > 2 {
		t.Errorf("%d answers for two saves", n)
	}
}
