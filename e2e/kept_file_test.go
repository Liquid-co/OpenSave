package e2e

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/opensave/opensave/testutil"
)

// A file deleted on one device while the two disagree, and then the other
// device's save, which has it, is chosen on both. It arrives with that save,
// and stays where it came from.
func TestKeptSave_AFileDeletedOnTheOtherDeviceStays(t *testing.T) {
	extra := strings.Repeat("kept on A. ", 60000)
	a, b, gameID := pairAndTrack(t, "KeptFile", map[string]string{"slot1.sav": "shared", "extra.sav": extra})
	snapshotOf(b, gameID, "by hand")
	time.Sleep(syncSettleWindow)
	resume := suppressSyncOnTrack(a, b)
	pauseAutoSync(t, a, b, gameID)
	b.RemoveSave("extra.sav")
	b.WriteSave("slot1.sav", "B-version")
	a.WriteSave("slot1.sav", "A-version")
	snapshotOf(b, gameID, "by hand")
	resume()
	if gone, _ := b.Daemon.Store.DeletedFiles(gameID, ""); len(gone) != 1 {
		t.Fatalf("setup: B should remember one deletion, remembers %d", len(gone))
	}
	if !testutil.WaitFor(30*time.Second, func() bool {
		syncTo(a, gameID, b.NodeID())
		syncTo(b, gameID, a.NodeID())
		return hasConflict(a, gameID) && hasConflict(b, gameID)
	}) {
		t.Fatal("setup: both should ask")
	}
	resolve(a, b, gameID, "keep-local")
	testutil.WaitFor(20*time.Second, func() bool { return !hasConflict(a, gameID) })
	resolve(b, a, gameID, "keep-remote")
	testutil.WaitFor(30*time.Second, func() bool { return !hasConflict(b, gameID) })
	for i := 0; i < 3; i++ {
		syncTo(b, gameID, a.NodeID())
		syncTo(a, gameID, b.NodeID())
		time.Sleep(300 * time.Millisecond)
	}
	for name, d := range map[string]*testutil.TestDaemon{"A, whose save was chosen,": a, "B": b} {
		if d.ReadSave("slot1.sav") != "A-version" || d.ReadSave("extra.sav") != extra {
			t.Errorf("%s holds slot1=%q and %d bytes of the other file, want %d", name, d.ReadSave("slot1.sav"), len(d.ReadSave("extra.sav")), len(extra))
		}
	}
}

// A file deleted on one device, the deletion passed on, and then the file
// brought back from a snapshot, on either device, a while later or at once:
// it is back, on both. In 2.5.0 it was deleted again, on both.
func TestDeletedFile_BroughtBack(t *testing.T) {
	type pair func(t *testing.T, name string, files map[string]string) (*testutil.TestDaemon, *testutil.TestDaemon, string)
	for _, c := range []struct {
		name          string
		pair          pair
		other, atOnce bool
	}{
		{"where it was deleted, later", pairAndTrack, false, false},
		{"where it was deleted, at once", pairAndTrack, false, true},
		{"on the other device, later", pairAndTrack, true, false},
		{"on the other device, at once", pairAndTrack, true, true},
		{"over the internet, on the other device", trackBothOverRelay, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, b, gameID := c.pair(t, "BroughtBack", map[string]string{"slot1.sav": "shared", "extra.sav": "extra"})
			ids := map[*testutil.TestDaemon]string{a: snapshotOf(a, gameID, "with it"), b: snapshotOf(b, gameID, "with it")}
			time.Sleep(syncSettleWindow)
			b.RemoveSave("extra.sav")
			if !testutil.WaitFor(60*time.Second, func() bool { return a.ReadSave("extra.sav") == "" }) {
				t.Fatal("setup: the deletion never reached A")
			}
			// Each has a snapshot without it, as after playing on.
			snapshotOf(a, gameID, "without it")
			snapshotOf(b, gameID, "without it")
			if !c.atOnce {
				if !testutil.WaitFor(20*time.Second, func() bool {
					one, _ := syncTo(a, gameID, b.NodeID())
					two, _ := syncTo(b, gameID, a.NodeID())
					return one == "in_sync" && two == "in_sync"
				}) {
					t.Fatal("setup: the two never came to rest")
				}
				time.Sleep(syncSettleWindow)
			}
			where, other := b, a
			if c.other {
				where, other = a, b
			}
			where.API(http.MethodPost, "/api/games/"+gameID+"/rollback", map[string]string{"snapshotId": ids[where]}, nil)
			testutil.WaitFor(20*time.Second, func() bool { return other.ReadSave("extra.sav") == "extra" })
			for i := 0; i < 3; i++ {
				syncTo(other, gameID, where.NodeID())
				syncTo(where, gameID, other.NodeID())
				time.Sleep(300 * time.Millisecond)
			}
			if where.ReadSave("extra.sav") != "extra" || other.ReadSave("extra.sav") != "extra" {
				t.Errorf("brought back, and then: %q where it was brought back, %q on the other", where.ReadSave("extra.sav"), other.ReadSave("extra.sav"))
			}
		})
	}
}

// Three devices; one is away while a file is deleted. Back again, it is told,
// and does not bring the file back to the others.
func TestDeletedFile_TheDeviceThatWasAwayIsTold(t *testing.T) {
	all, gameID := manyDevices(t, "WasAway", 3)
	for _, d := range all {
		d.WriteSave("extra.sav", "extra")
	}
	if !testutil.WaitFor(60*time.Second, func() bool {
		still := true
		for _, d := range all {
			for _, o := range all {
				if d != o {
					if s, _ := syncTo(d, gameID, o.NodeID()); s != "in_sync" {
						still = false
					}
				}
			}
			snapshotOf(d, gameID, "with it")
		}
		return still
	}) {
		t.Fatal("setup: the three never held the same")
	}
	a, b, away := all[0], all[1], all[2]
	away.API(http.MethodPost, "/api/sync/pause", map[string]any{"untilRestart": true}, nil)
	b.RemoveSave("extra.sav")
	if !testutil.WaitFor(60*time.Second, func() bool { return a.ReadSave("extra.sav") == "" }) {
		t.Fatal("setup: the deletion never reached A")
	}
	snapshotOf(a, gameID, "without it")
	snapshotOf(b, gameID, "without it")
	syncTo(a, gameID, b.NodeID())
	syncTo(b, gameID, a.NodeID())
	away.API(http.MethodPost, "/api/sync/resume", nil, nil)
	testutil.WaitFor(40*time.Second, func() bool {
		syncTo(away, gameID, a.NodeID())
		return away.ReadSave("extra.sav") == ""
	})
	for i := 0; i < 2; i++ {
		for _, d := range all {
			for _, o := range all {
				if d != o {
					syncTo(d, gameID, o.NodeID())
				}
			}
		}
	}
	for _, d := range all {
		if d.ReadSave("extra.sav") != "" {
			t.Errorf("%s has the deleted file again", d.Name())
		}
	}
}

// A save put back on one device is the one to go on with, whichever way it was
// put back, and reaches the others right away: not at the next check, up to a
// minute later, by when someone can have picked up the other device and played
// the old one.
func TestPutBack_ReachesTheOtherDeviceAtOnce(t *testing.T) {
	for _, c := range []struct {
		name    string
		putBack func(t *testing.T, a *testutil.TestDaemon, gameID, old, file string)
	}{
		{"snapshot", func(t *testing.T, a *testutil.TestDaemon, gameID, old, _ string) {
			a.API(http.MethodPost, "/api/games/"+gameID+"/rollback", map[string]string{"snapshotId": old}, nil)
		}},
		{"one file", func(t *testing.T, a *testutil.TestDaemon, gameID, old, _ string) {
			a.API(http.MethodPost, "/api/games/"+gameID+"/snapshot/"+old+"/restore-file", map[string]string{"relPath": "slot1.sav"}, nil)
		}},
		{"branch", func(t *testing.T, a *testutil.TestDaemon, gameID, _, _ string) {
			a.API(http.MethodPost, "/api/games/"+gameID+"/branch/switch", map[string]string{"name": "older"}, nil)
		}},
		{"backup file", func(t *testing.T, a *testutil.TestDaemon, _, _, file string) {
			a.API(http.MethodPost, "/api/backup/restore", map[string]string{"sourcePath": file, "mode": "overwrite"}, nil)
		}},
		{"cloud", func(t *testing.T, a *testutil.TestDaemon, gameID, old, _ string) {
			a.API(http.MethodPost, "/api/cloud/restore/"+gameID, map[string]string{"fileName": inCloud(a, gameID, old)}, nil)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, b, gameID := pairAndTrack(t, "PutBack", map[string]string{"slot1.sav": "old"})
			if c.name == "cloud" {
				useLocalCloud(t, a)
			}
			old := snapshotOf(a, gameID, "old")
			if c.name == "cloud" && !testutil.WaitFor(45*time.Second, func() bool { return inCloud(a, gameID, old) != "" }) {
				t.Fatal("setup: the snapshot never reached the cloud")
			}
			file := filepath.Join(testutil.TempDir(t), "old.sscb")
			a.API(http.MethodPost, "/api/games/"+gameID+"/branch", map[string]any{"name": "older"}, nil)
			a.API(http.MethodPost, "/api/backup/export", map[string]any{"targetPath": file, "games": []map[string]string{{"id": gameID}}}, nil)
			a.WriteSave("slot1.sav", "newer")
			if !testutil.WaitFor(60*time.Second, func() bool { return b.ReadSave("slot1.sav") == "newer" }) {
				t.Fatal("setup: the change never reached B")
			}
			time.Sleep(syncSettleWindow)
			start := time.Now()
			c.putBack(t, a, gameID, old, file)
			if got := a.ReadSave("slot1.sav"); got != "old" {
				t.Fatalf("setup: not put back here: %q (%s)", got, a.LastError())
			}
			if !testutil.WaitFor(10*time.Second, func() bool { return b.ReadSave("slot1.sav") == "old" }) {
				t.Fatalf("not on the other device after %s: %q", time.Since(start).Round(time.Second), b.ReadSave("slot1.sav"))
			}
			t.Logf("there after %s", time.Since(start).Round(100*time.Millisecond))
		})
	}
}

// inCloud is the name a snapshot's copy has in the cloud, "" without one.
func inCloud(td *testutil.TestDaemon, gameID, snapshotID string) string {
	var listed []struct{ Name, SnapshotID string }
	td.API(http.MethodGet, "/api/cloud/snapshots/"+gameID, nil, &listed)
	for _, l := range listed {
		if l.SnapshotID == snapshotID {
			return l.Name
		}
	}
	return ""
}
