package e2e

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opensave/opensave/testutil"
)

// One save played on three devices in turn, never on two at once. Each takes
// what the one before it left, and plays on as soon as it has it.
//
// The two that took a save from the third had not said to each other that both
// hold it, and still went by what they had agreed on before. The one that
// played on read as changed, and so did the other: somebody was asked to
// choose between a save and the one it carried on from.
func TestBaton_NobodyIsAsked(t *testing.T) {
	for _, how := range []string{"changes", "deletions", "restores"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			all, gameID := manyDevices(t, "Baton"+how, 3)
			held := map[string]string{"slot1.sav": "shared"}
			read := func(d *testutil.TestDaemon) string {
				var out []string
				for _, f := range []string{"slot1.sav", "auto1.sav", "auto2.sav"} {
					out = append(out, f+"="+d.ReadSave(f))
				}
				return strings.Join(out, " ")
			}
			passOn := func(what string) {
				t.Helper()
				want := fmt.Sprintf("slot1.sav=%s auto1.sav=%s auto2.sav=%s", held["slot1.sav"], held["auto1.sav"], held["auto2.sav"])
				arrived := testutil.WaitFor(45*time.Second, func() bool {
					for i, d := range all {
						if hasConflict(d, gameID) {
							q := d.Daemon.P2P.Sync.ActiveConflicts()[gameID]
							t.Fatalf("%s: %c is asked to choose between its save and %s's", what, 'A'+i, q.Peer.Name)
						}
					}
					return read(all[0]) == want && read(all[1]) == want && read(all[2]) == want
				})
				if !arrived {
					t.Fatalf("%s: want %s\nA has %s\nB has %s\nC has %s", what, want, read(all[0]), read(all[1]), read(all[2]))
				}
			}
			write := func(d *testutil.TestDaemon, f, content string) { d.WriteSave(f, content); held[f] = content }
			kept := map[int]string{}
			for round := 0; round < 7; round++ {
				at := round % 3
				d, name := all[at], fmt.Sprintf("round %d, played on %c", round, 'A'+at)
				switch {
				case how == "deletions" && round%2 == 1:
					// The very file that has just arrived, before a snapshot has it.
					d.RemoveSave("auto1.sav")
					held["auto1.sav"] = ""
				case how == "restores" && round%3 == 2:
					d.API(http.MethodPost, "/api/games/"+gameID+"/rollback", map[string]string{"snapshotId": kept[round-2]}, nil)
					held = map[string]string{"slot1.sav": fmt.Sprintf("round %d", round-2), "auto1.sav": fmt.Sprintf("auto %d", round-2)}
				default:
					if how != "restores" {
						write(d, "auto2.sav", fmt.Sprintf("older %d", round))
					}
					write(d, "slot1.sav", fmt.Sprintf("round %d", round))
					write(d, "auto1.sav", fmt.Sprintf("auto %d", round))
				}
				passOn(name)
				if how == "restores" { // by the device that plays the round after next
					kept[round] = snapshotOf(all[(at+2)%3], gameID, "round")
				}
			}
		})
	}
}

// Three devices, two of which only know the third: what one changes reaches
// the other through it, at once, whichever it syncs with first.
func TestHub_PassesOnWhatItTakes(t *testing.T) {
	hub := testutil.NewTestDaemon(t, "Hub")
	others := []*testutil.TestDaemon{testutil.NewTestDaemon(t, "Left"), testutil.NewTestDaemon(t, "Right")}
	all := append([]*testutil.TestDaemon{hub}, others...)
	for _, d := range others {
		hub.PairWith(d)
	}
	restore := suppressSyncOnTrack(all...)
	hub.WriteSave("slot1.sav", "shared")
	gameID := hub.TrackGame("Hub")
	for _, d := range others {
		d.API(http.MethodPost, "/api/games", map[string]string{"name": "Hub", "savePath": d.SaveDir}, nil)
	}
	restore()
	for _, d := range others {
		if !testutil.WaitFor(60*time.Second, func() bool {
			syncTo(hub, gameID, d.NodeID())
			return hub.Daemon.Store.GetAgreedHash(gameID, d.NodeID()) != "" && d.ReadSave("slot1.sav") == "shared"
		}) {
			t.Fatal("setup: the devices never came to hold one save")
		}
	}
	time.Sleep(syncSettleWindow)
	for i, d := range others {
		for _, how := range []string{"changed", "deleted"} {
			rel, want := fmt.Sprintf("from%d.sav", i), "new"
			start := time.Now()
			if how == "deleted" {
				d.RemoveSave(rel)
				want = ""
			} else {
				d.WriteSave(rel, want)
			}
			// The routine check comes once a minute.
			if !testutil.WaitFor(20*time.Second, func() bool { return others[1-i].ReadSave(rel) == want && hub.ReadSave(rel) == want }) {
				t.Fatalf("%s on %c is not on the other after %v", how, "LR"[i], time.Since(start).Round(time.Second))
			}
			time.Sleep(syncSettleWindow)
		}
	}
}

// The same for a switch of branch, to and fro between two that hold the very
// same save, so that nothing is fetched.
func TestHub_PassesOnABranch(t *testing.T) {
	hub := testutil.NewTestDaemon(t, "BranchHub")
	others := []*testutil.TestDaemon{testutil.NewTestDaemon(t, "BranchLeft"), testutil.NewTestDaemon(t, "BranchRight")}
	all := append([]*testutil.TestDaemon{hub}, others...)
	for _, d := range others {
		hub.PairWith(d)
	}
	hub.WriteSave("slot1.sav", "shared")
	gameID := hub.TrackGame("BranchHub")
	for _, d := range others {
		d.API(http.MethodPost, "/api/games", map[string]string{"name": "BranchHub", "savePath": d.SaveDir}, nil)
	}
	if !testutil.WaitFor(60*time.Second, func() bool {
		return others[0].ReadSave("slot1.sav") == "shared" && others[1].ReadSave("slot1.sav") == "shared"
	}) {
		t.Fatal("setup: the devices never came to hold one save")
	}
	var made struct{ Name string }
	others[0].API(http.MethodPost, "/api/games/"+gameID+"/branch", map[string]any{"name": "copy"}, &made)
	for i, name := range []string{made.Name, "main", made.Name, "main"} {
		testutil.SettleSync(t, gameID, all...)
		others[i%2].API(http.MethodPost, "/api/games/"+gameID+"/branch/switch", map[string]string{"name": name}, nil)
		start := time.Now()
		// The routine check comes once a minute.
		for _, other := range all {
			if !testutil.WaitFor(20*time.Second, func() bool {
				game, err := other.Daemon.Store.GetGame(gameID)
				return err == nil && game.ActiveBranch == name
			}) {
				t.Fatalf("%s has not followed to %q after %v", other.Name(), name, time.Since(start).Round(time.Second))
			}
		}
	}
}

// One device's record of what the two last agreed on is behind: the report
// was lost. The other then goes back to the save from before, which is the
// very one in that record. It read as a device that had not moved, each asked
// the other to take its save, and then the person was asked.
func TestLostReport_ARestoreAfterItIsNotAsked(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "LostReport", map[string]string{"slot1.sav": "one"})
	time.Sleep(syncSettleWindow)
	syncTo(a, gameID, b.NodeID())
	first, behind := snapshotOf(b, gameID, "first"), a.Daemon.Store.AgreementWith(gameID, b.NodeID(), "")
	a.WriteSave("slot1.sav", "two")
	if !testutil.WaitFor(45*time.Second, func() bool {
		return b.ReadSave("slot1.sav") == "two" && a.Daemon.Store.GetAgreedHash(gameID, b.NodeID()) != behind.Hash &&
			b.Daemon.Store.GetAgreedHash(gameID, a.NodeID()) != behind.Hash
	}) {
		t.Fatal("setup: the change never reached B")
	}
	time.Sleep(syncSettleWindow)
	if err := a.Daemon.Store.PutBackAgreementForTest(gameID, b.NodeID(), behind); err != nil {
		t.Fatal(err)
	}
	b.API(http.MethodPost, "/api/games/"+gameID+"/rollback", map[string]string{"snapshotId": first}, nil)
	testutil.WaitFor(30*time.Second, func() bool {
		return a.ReadSave("slot1.sav") == "one" || hasConflict(a, gameID) || hasConflict(b, gameID)
	})
	if hasConflict(a, gameID) || hasConflict(b, gameID) || a.ReadSave("slot1.sav") != "one" || b.ReadSave("slot1.sav") != "one" {
		t.Fatalf("A has %q, B %q; asked on A: %v, on B: %v", a.ReadSave("slot1.sav"), b.ReadSave("slot1.sav"), hasConflict(a, gameID), hasConflict(b, gameID))
	}
}

// Two devices take a file from a third, and one of them deletes it at once,
// before it has synced with the other or taken a snapshot. They never shared
// it, so the other's copy read as a new file, and was taken back.
func TestArrivedAndDeleted_IsNotTakenBackFromAThird(t *testing.T) {
	all, gameID := manyDevices(t, "ArrivedGone", 3)
	a, b, c := all[0], all[1], all[2]
	b.API(http.MethodPost, "/api/sync/pause", map[string]any{"untilRestart": true}, nil)
	c.API(http.MethodPost, "/api/sync/pause", map[string]any{"untilRestart": true}, nil)
	a.WriteSave("new.sav", "of A")
	take := func(d *testutil.TestDaemon) {
		t.Helper()
		d.API(http.MethodPost, "/api/sync/resume", nil, nil)
		if !testutil.WaitFor(30*time.Second, func() bool { return d.ReadSave("new.sav") == "of A" }) {
			t.Fatal("setup: the file never arrived")
		}
		d.API(http.MethodPost, "/api/sync/pause", map[string]any{"untilRestart": true}, nil)
	}
	take(c)
	take(b)
	b.RemoveSave("new.sav")
	b.API(http.MethodPost, "/api/sync/resume", nil, nil)
	c.API(http.MethodPost, "/api/sync/resume", nil, nil)
	syncTo(b, gameID, c.NodeID())
	time.Sleep(syncSettleWindow)
	if !testutil.WaitFor(30*time.Second, func() bool {
		return a.ReadSave("new.sav") == "" && b.ReadSave("new.sav") == "" && c.ReadSave("new.sav") == ""
	}) {
		t.Errorf("deleted on B: A has %q, B %q, C %q", a.ReadSave("new.sav"), b.ReadSave("new.sav"), c.ReadSave("new.sav"))
	}
}

// B deleted a file because A did. When A then goes back to a save with it, the
// snapshot B takes before it writes that notes the file as deleted, with what
// its last snapshot held: the very version A went back to. B refused it: "it
// was deleted here while this sync was running".
func TestRestore_OfAFileDeletedSinceArrives(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "RestoreDeleted", map[string]string{"slot1.sav": "one", "auto.sav": "one"})
	time.Sleep(syncSettleWindow)
	syncTo(a, gameID, b.NodeID())
	first := snapshotOf(a, gameID, "first")
	snapshotOf(b, gameID, "first")
	reaches := func(what, want string) {
		t.Helper()
		if !testutil.WaitFor(45*time.Second, func() bool { return b.ReadSave("auto.sav") == want }) {
			t.Fatalf("%s: B has %q, want %q; asked on A: %v, on B: %v", what, b.ReadSave("auto.sav"), want, hasConflict(a, gameID), hasConflict(b, gameID))
		}
		time.Sleep(syncSettleWindow)
	}
	a.WriteSave("slot1.sav", "two")
	a.WriteSave("auto.sav", "two")
	reaches("changed", "two")
	a.RemoveSave("auto.sav")
	reaches("deleted", "")
	a.API(http.MethodPost, "/api/games/"+gameID+"/rollback", map[string]string{"snapshotId": first}, nil)
	reaches("put back", "one")
	if a.ReadSave("auto.sav") != "one" {
		t.Errorf("A has %q", a.ReadSave("auto.sav"))
	}
}

// What goes and what comes of a save reach the other device in one step: it
// never holds a save that is part of both, for a third one to find.
func TestDeletions_ArriveWithTheSave(t *testing.T) {
	a, b, gameID := pairAndTrack(t, "WithTheSave", map[string]string{"slot1.sav": "one", "old/slot2.sav": "two", "slot3.sav": "three"})
	time.Sleep(syncSettleWindow)
	syncTo(a, gameID, b.NodeID())
	saveOf := func(d *testutil.TestDaemon) string {
		m, err := d.Daemon.P2P.Sync.ReadManifest(t.Context(), gameID, d.SaveDir)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(slices.Sorted(maps.Keys(m.Files)), " ") + " in " + strings.Join(m.Dirs, " ")
	}
	was := saveOf(b)
	a.RemoveSave("old/slot2.sav")
	a.RemoveSave("old")
	a.RemoveSave("slot3.sav")
	a.WriteSave("slot4.sav", "four")
	is := saveOf(a)
	for start := time.Now(); ; {
		now := saveOf(b)
		if now == is {
			break
		}
		if now != was {
			t.Fatalf("B came to hold %q, between %q and %q", now, was, is)
		}
		if time.Since(start) > 45*time.Second {
			t.Fatalf("B still holds %q, want %q", now, is)
		}
	}
}
