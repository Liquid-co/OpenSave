package e2e

import (
	"testing"
	"time"

	"github.com/opensave/opensave/testutil"
)

// Two devices that have a game already sync it as soon as they are paired.
// They are online to each other from the start, so nothing set it off, and it
// waited for the next check, up to a minute.
func TestPairing_SyncsRightAway(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "Paired Again Game", map[string]string{"slot1.sav": "the first"})
	testutil.SettleSync(t, gameID, a, b)
	if err := a.Daemon.P2P.Unpair(b.NodeID()); err != nil {
		t.Fatal(err)
	}
	if !testutil.WaitFor(20*time.Second, func() bool {
		_, err := b.Daemon.Store.GetPeer(a.NodeID())
		return err != nil
	}) {
		t.Fatal("waited for the other device to hear it is no longer paired")
	}
	a.WriteSave("slot1.sav", "played on alone")
	time.Sleep(4 * time.Second) // for its snapshot, and the sync that finds nobody
	a.PairWith(b)
	if !testutil.WaitFor(15*time.Second, func() bool { return b.ReadSave("slot1.sav") == "played on alone" }) {
		t.Errorf("the other device has %q", b.ReadSave("slot1.sav"))
	}
	if hasConflict(a, gameID) || hasConflict(b, gameID) {
		t.Error("asked which save to keep")
	}
}
