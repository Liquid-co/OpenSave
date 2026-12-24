package e2e

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/opensave/opensave/testutil"
)

// One device deletes a file and the other follows. Whatever happens on the
// other device next is that device's change alone: it arrives, and nobody is
// asked to choose. In 2.5.0 the device that deleted did not write down that
// the two agreed again, and took its own deletion for a second change.
func TestAfterADeletion_NobodyIsAsked(t *testing.T) {
	type pair func(t *testing.T, name string, files map[string]string) (*testutil.TestDaemon, *testutil.TestDaemon, string)
	openIn := func(d *testutil.TestDaemon) int { return len(d.Daemon.P2P.Sync.ActiveRootConflicts()) }
	files := map[string]string{"slot1.sav": "one", "slot2.sav": "two", "slot3.sav": "three", "big.dat": "stays"}
	for _, c := range []struct {
		name string
		pair pair
		next string
	}{
		{"a change", pairAndTrack, "change"},
		{"a new file", pairAndTrack, "new"},
		{"another deletion and a change", pairAndTrack, "both"},
		{"a restore", pairAndTrack, "restore"},
		{"a change, over the internet", trackBothOverRelay, "change"},
		{"a restore, over the internet", trackBothOverRelay, "restore"},
		{"a change, Steam's own file being in both", pairAndTrack, "launcher"},
		{"a change in another location", pairAndTrack, "location"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, b, gameID := c.pair(t, "AfterDeletion", files)
			first := snapshotOf(a, gameID, "at first")
			if c.next == "restore" {
				a.WriteSave("slot2.sav", "two, later")
				if !testutil.WaitFor(60*time.Second, func() bool { return b.ReadSave("slot2.sav") == "two, later" }) {
					t.Fatal("setup: the change never reached B")
				}
			}
			config := map[*testutil.TestDaemon]string{}
			switch c.next {
			case "launcher":
				a.WriteSave("remotecache.vdf", "of A")
				b.WriteSave("remotecache.vdf", "of B")
			case "location":
				for _, d := range []*testutil.TestDaemon{a, b} {
					config[d] = filepath.Join(testutil.TempDir(t), "config")
					writeIn(t, config[d], "one.cfg", "one")
					writeIn(t, config[d], "two.cfg", "two")
					addRoot(t, d, gameID, "config", config[d])
				}
				if !testutil.WaitFor(30*time.Second, func() bool { s, _ := syncTo(a, gameID, b.NodeID()); return s == "in_sync" }) {
					t.Fatal("setup: the two never came to rest")
				}
				syncTo(b, gameID, a.NodeID())
			}
			time.Sleep(syncSettleWindow)
			if c.next == "location" {
				if err := os.Remove(filepath.Join(config[b], "one.cfg")); err != nil {
					t.Fatal(err)
				}
				gone := func() bool { return readIn(config[a], "one.cfg") == "" }
				if !testutil.WaitFor(60*time.Second, func() bool { syncTo(b, gameID, a.NodeID()); return gone() }) {
					t.Fatal("setup: the deletion never reached A")
				}
				writeIn(t, config[a], "two.cfg", "two, changed")
				testutil.WaitFor(30*time.Second, func() bool {
					syncTo(a, gameID, b.NodeID())
					return readIn(config[b], "two.cfg") == "two, changed" || openIn(b) > 0
				})
				if got := readIn(config[b], "two.cfg"); got != "two, changed" || openIn(a)+openIn(b) > 0 {
					t.Fatalf("B's other location holds %q; questions open: %d on A, %d on B", got, openIn(a), openIn(b))
				}
				return
			}
			b.RemoveSave("slot1.sav")
			if !testutil.WaitFor(60*time.Second, func() bool { return a.ReadSave("slot1.sav") == "" }) {
				t.Fatal("setup: the deletion never reached A")
			}
			time.Sleep(2 * time.Second)

			want := map[string]string{"slot1.sav": "", "slot2.sav": "two", "slot3.sav": "three", "slot4.sav": "", "big.dat": "stays"}
			switch c.next {
			case "change", "launcher":
				a.WriteSave("slot2.sav", "two, changed")
				want["slot2.sav"] = "two, changed"
			case "new":
				a.WriteSave("slot4.sav", "four")
				want["slot4.sav"] = "four"
			case "both":
				a.RemoveSave("slot3.sav")
				a.WriteSave("slot2.sav", "two, changed")
				want["slot2.sav"], want["slot3.sav"] = "two, changed", ""
			case "restore":
				a.API(http.MethodPost, "/api/games/"+gameID+"/rollback", map[string]string{"snapshotId": first}, nil)
				want["slot1.sav"] = "one"
			}
			arrived := func() bool {
				for rel, content := range want {
					if b.ReadSave(rel) != content || a.ReadSave(rel) != content {
						return false
					}
				}
				return true
			}
			testutil.WaitFor(30*time.Second, func() bool { return arrived() || hasConflict(a, gameID) || hasConflict(b, gameID) })
			if hasConflict(a, gameID) || hasConflict(b, gameID) {
				t.Fatalf("asked which save to keep (on A: %v, on B: %v), though only A changed", hasConflict(a, gameID), hasConflict(b, gameID))
			}
			if !arrived() {
				t.Fatalf("B does not have what A has: slot1=%q slot2=%q slot3=%q slot4=%q", b.ReadSave("slot1.sav"), b.ReadSave("slot2.sav"), b.ReadSave("slot3.sav"), b.ReadSave("slot4.sav"))
			}
		})
	}
}
