package syncengine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/ignore"
	"github.com/opensave/opensave/internal/store"
)

// recordEnv is a game here with one snapshot of its save, and the record a
// daemon would keep of it.
type recordEnv struct {
	*engineEnv
	t    *testing.T
	game store.Game
	snap store.Snapshot
}

func setupRecord(t *testing.T) *recordEnv {
	t.Helper()
	env := setupEngine(t)
	write(t, env.localDir, "slot1.sav", "v1")
	snap, err := env.engine.Snapshots.Create("game1", "", true)
	if err != nil {
		t.Fatal(err)
	}
	game, err := env.store.GetGame("game1")
	if err != nil {
		t.Fatal(err)
	}
	r := &recordEnv{engineEnv: env, t: t, game: game, snap: snap}
	r.record(store.CloudHead{Snapshot: snap.ID, Chain: []string{snap.ID}})
	return r
}

func (r *recordEnv) record(rec store.CloudHead) {
	r.t.Helper()
	rec.GameID = "game1"
	if err := r.store.SetCloudHead(rec); err != nil {
		r.t.Fatal(err)
	}
}

func (r *recordEnv) manifest(dir string) delta.Manifest {
	r.t.Helper()
	m, err := delta.BuildManifest(dir)
	if err != nil {
		r.t.Fatal(err)
	}
	return filterManifest(m, ignore.Rules{})
}

func (r *recordEnv) carriedOn(theirs *SaveRecord) (string, bool) {
	r.t.Helper()
	local, remote := r.manifest(r.localDir), r.manifest(r.remoteDir)
	base, whose, ok := r.engine.carriedOn(context.Background(), r.game, local, remote, r.peer, theirs)
	want := map[string]string{"ours": local.ManifestHash(), "theirs": remote.ManifestHash()}[whose]
	if ok && base.ManifestHash() != want {
		r.t.Errorf("the base found is not the save it was said to be (%s)", whose)
	}
	return whose, ok
}

// Which of two saves is only behind, and when neither can be said to be.
func TestCarriedOn(t *testing.T) {
	const older, newer = "snap_1000", "snap_9000000000000"
	for _, tc := range []struct {
		name   string
		setup  func(r *recordEnv) // after the snapshot of v1 here
		theirs func(r *recordEnv) *SaveRecord
		whose  string // "" when nothing can be said
	}{
		{"theirs carries on from ours", nil,
			func(r *recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: newer, Chain: []string{r.snap.ID, newer}, Exact: true}
			}, "ours"},
		{"theirs carries on from ours, and has changed since", nil,
			func(r *recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: newer, Chain: []string{r.snap.ID, newer}}
			}, "ours"},
		{"theirs carries on from ours, which has changed since",
			func(r *recordEnv) { write(r.t, r.localDir, "slot1.sav", "played on here") },
			func(r *recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: newer, Chain: []string{r.snap.ID, newer}, Exact: true}
			}, ""},
		{"theirs carries on from ours, which was put back on purpose",
			func(r *recordEnv) {
				r.record(store.CloudHead{Snapshot: r.snap.ID, Chain: []string{r.snap.ID}, PutBack: true})
			},
			func(r *recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: newer, Chain: []string{r.snap.ID, newer}, Exact: true}
			}, ""},
		{"ours carries on from theirs",
			func(r *recordEnv) {
				write(r.t, r.localDir, "slot1.sav", "played on here")
				r.record(store.CloudHead{Snapshot: r.snap.ID, Chain: []string{older, r.snap.ID}})
			},
			func(*recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: older, Chain: []string{older}, Exact: true}
			}, "theirs"},
		{"ours carries on from theirs, which has changed since",
			func(r *recordEnv) {
				r.record(store.CloudHead{Snapshot: r.snap.ID, Chain: []string{older, r.snap.ID}})
			},
			func(*recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: older, Chain: []string{older}}
			}, ""},
		{"ours carries on from theirs, which was put back on purpose",
			func(r *recordEnv) {
				r.record(store.CloudHead{Snapshot: r.snap.ID, Chain: []string{older, r.snap.ID}})
			},
			func(*recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: older, Chain: []string{older}, Exact: true, PutBack: true}
			}, ""},
		// The snapshots of a game untracked and tracked again are still there,
		// and its record can begin from one. A file that left the folder in
		// between was not deleted by anybody this could ask.
		{"ours carries on from theirs, but by a snapshot from before an untrack",
			func(r *recordEnv) {
				r.record(store.CloudHead{Snapshot: r.snap.ID, Chain: []string{older, r.snap.ID}})
				if err := r.store.ForgetGameSyncState("game1"); err != nil {
					r.t.Fatal(err)
				}
			},
			func(*recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: older, Chain: []string{older}, Exact: true}
			}, ""},
		// Both had moved on from it, and the peer is back at it without saying
		// how: a device that went back before it kept note of that.
		{"ours carries on from theirs, but from before the two last synced",
			func(r *recordEnv) {
				r.record(store.CloudHead{Snapshot: r.snap.ID, Chain: []string{older, r.snap.ID}})
				r.engine.recordSynced("game1", r.peer.ID)
			},
			func(*recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: older, Chain: []string{older}, Exact: true}
			}, ""},
		{"ours carries on from theirs, made since the two last synced",
			func(r *recordEnv) {
				r.engine.recordSynced("game1", r.peer.ID)
				r.record(store.CloudHead{Snapshot: r.snap.ID, Chain: []string{newer, r.snap.ID}})
			},
			func(*recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: newer, Chain: []string{newer}, Exact: true}
			}, "theirs"},
		// An id is the millisecond a snapshot was taken in, and two devices can
		// each take one in the same. What this device kept under it tells the
		// two apart.
		{"theirs is another save, under the id of the one here", nil,
			func(r *recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: r.snap.ID, Chain: []string{r.snap.ID}, Exact: true}
			}, ""},
		{"ours carries on from another save, under the id of theirs",
			func(r *recordEnv) {
				write(r.t, r.localDir, "slot1.sav", "played on here")
				r.record(store.CloudHead{Snapshot: newer, Chain: []string{r.snap.ID, newer}})
			},
			func(r *recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: r.snap.ID, Chain: []string{r.snap.ID}, Exact: true}
			}, ""},
		{"theirs has a file the save of that id here never had",
			func(r *recordEnv) {
				write(r.t, r.remoteDir, "slot1.sav", "v1")
				write(r.t, r.remoteDir, "slot2.sav", "theirs alone")
			},
			func(r *recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: r.snap.ID, Chain: []string{r.snap.ID}, Exact: true}
			}, ""},
		{"theirs has files, and the save of that id here had none",
			func(r *recordEnv) {
				if err := os.Remove(filepath.Join(r.localDir, "slot1.sav")); err != nil {
					r.t.Fatal(err)
				}
				snap, err := r.engine.Snapshots.Create("game1", "", true)
				if err != nil {
					r.t.Fatal(err)
				}
				r.snap = snap
				r.record(store.CloudHead{Snapshot: snap.ID, Chain: []string{snap.ID}})
			},
			func(r *recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: r.snap.ID, Chain: []string{r.snap.ID}, Exact: true}
			}, ""},
		{"ours carries on from theirs, which is kept here too",
			func(r *recordEnv) {
				write(r.t, r.remoteDir, "slot1.sav", "v1")
				write(r.t, r.localDir, "slot1.sav", "played on here")
				r.record(store.CloudHead{Snapshot: newer, Chain: []string{r.snap.ID, newer}})
			},
			func(r *recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: r.snap.ID, Chain: []string{r.snap.ID}, Exact: true}
			}, "theirs"},
		// A file the peer's rules leave out is in the snapshot and not in what
		// the peer serves. That is no other save.
		{"ours carries on from theirs, which leaves out a file kept here",
			func(r *recordEnv) {
				write(r.t, r.localDir, "session.log", "not synced there")
				snap, err := r.engine.Snapshots.Create("game1", "", true)
				if err != nil {
					r.t.Fatal(err)
				}
				write(r.t, r.remoteDir, "slot1.sav", "v1")
				write(r.t, r.localDir, "slot1.sav", "played on here")
				r.snap = snap
				r.record(store.CloudHead{Snapshot: newer, Chain: []string{snap.ID, newer}})
			},
			func(r *recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: r.snap.ID, Chain: []string{r.snap.ID}, Exact: true}
			}, "theirs"},
		// The copy a sync keeps here of a peer's save goes by its snapshot's id.
		// All a third device has to tell two saves of one id apart.
		{"ours carries on from the one of two saves of that id that a sync kept",
			func(r *recordEnv) {
				if err := r.store.CreateSnapshot(store.Snapshot{ID: older, GameID: "game1", BranchName: "main",
					Comment: MirrorCommentPrefix + "Deck", IsSystemAuto: true}); err != nil {
					r.t.Fatal(err)
				}
				if err := r.store.RecordSnapshotFiles(older, []store.CapturedFile{{Path: "slot1.sav", Hash: "of another version"}}); err != nil {
					r.t.Fatal(err)
				}
				write(r.t, r.localDir, "slot1.sav", "played on here")
				r.record(store.CloudHead{Snapshot: r.snap.ID, Chain: []string{older, r.snap.ID}})
			},
			func(*recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: older, Chain: []string{older}, Exact: true}
			}, ""},
		{"the two parted", nil,
			func(*recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: newer, Chain: []string{older, newer}, Exact: true}
			}, ""},
		{"a device that sends no record", nil, func(*recordEnv) *SaveRecord { return nil }, ""},
		{"nothing recorded here",
			func(r *recordEnv) { r.record(store.CloudHead{}) },
			func(r *recordEnv) *SaveRecord {
				return &SaveRecord{Snapshot: newer, Chain: []string{r.snap.ID, newer}, Exact: true}
			}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := setupRecord(t)
			write(t, r.remoteDir, "slot1.sav", "theirs")
			if tc.setup != nil {
				tc.setup(r)
			}
			whose, ok := r.carriedOn(tc.theirs(r))
			if whose != tc.whose || ok != (tc.whose != "") {
				t.Errorf("found %q (%v), want %q", whose, ok, tc.whose)
			}
		})
	}
}

// What a peer sends is written to this device's own record and names a file in
// the cloud, so only snapshot ids are taken from it.
func TestSaveRecord_OnlySnapshotIDsAreTaken(t *testing.T) {
	good := &SaveRecord{Snapshot: "snap_2", Chain: []string{"snap_1", "snap_2"}}
	if !good.usable() {
		t.Fatal("an ordinary record was refused")
	}
	for name, r := range map[string]*SaveRecord{
		"none":            nil,
		"no snapshot":     {Chain: []string{"snap_1"}},
		"a path":          {Snapshot: "../../snap_1", Chain: []string{"snap_1"}},
		"a path in chain": {Snapshot: "snap_1", Chain: []string{"snap_1/../../x", "snap_1"}},
		"a line more":     {Snapshot: "snap_1\n", Chain: nil},
		"endless":         {Snapshot: "snap_1", Chain: strings.Split(strings.Repeat("snap_1 ", maxPeerChain+1), " ")},
	} {
		if r.usable() {
			t.Errorf("%s: taken at its word", name)
		}
	}
}

// Whether the save still is a snapshot, in every location and by the game's
// rules.
func TestSaveIs(t *testing.T) {
	r := setupRecord(t)
	is := func() bool {
		t.Helper()
		m, err := delta.BuildManifest(r.localDir)
		if err != nil {
			t.Fatal(err)
		}
		return r.engine.saveIs("game1", r.snap.ID, m)
	}
	if !is() || !is() { // the second time from memory
		t.Fatal("the save just snapshotted is not recognised")
	}
	write(t, r.localDir, "slot2.sav", "another")
	if is() {
		t.Error("a file more, and it is still taken for the snapshot")
	}
	game := r.game
	game.SyncIgnore = "slot2.sav"
	if err := r.store.UpdateGame(game); err != nil {
		t.Fatal(err)
	}
	if !is() {
		t.Error("a file this device keeps for itself counts as a change of the save")
	}
	write(t, r.localDir, "slot1.sav", "v2")
	if is() {
		t.Error("changed, and it is still taken for the snapshot")
	}
	write(t, r.localDir, "slot1.sav", "v1")
	m, _ := delta.BuildManifest(r.localDir)
	m.Extra = map[string]delta.RootManifest{"config": {Files: map[string]delta.FileEntry{"a.ini": {Hash: "x"}}}}
	if r.engine.saveIs("game1", r.snap.ID, m) {
		t.Error("a second location the snapshot does not hold was not noticed")
	}
	if r.engine.saveIs("game1", "snap_1", m) {
		t.Error("a snapshot not held here was matched")
	}
}

// Sent with a manifest that leaves a location out, the record does not say the
// save is that snapshot.
func TestSaveRecordFor_APartIsNotTheWhole(t *testing.T) {
	r := setupRecord(t)
	m := r.manifest(r.localDir)
	if rec := r.engine.SaveRecordFor("game1", m, true); rec == nil || !rec.Exact || rec.Snapshot != r.snap.ID {
		t.Errorf("record = %+v, want the snapshot, exactly", rec)
	}
	if rec := r.engine.SaveRecordFor("game1", m, false); rec == nil || rec.Exact {
		t.Errorf("record = %+v for a save described in part", rec)
	}
	r.record(store.CloudHead{})
	if rec := r.engine.SaveRecordFor("game1", m, true); rec != nil {
		t.Errorf("record = %+v, though none is kept", rec)
	}
}

// Answering a conflict with the other device's version gives this one up, and
// its record goes before its files do.
func TestKeepRemote_TheRecordGoesBeforeTheFiles(t *testing.T) {
	r := setupRecord(t)
	write(t, r.remoteDir, "slot1.sav", "theirs")
	r.transport.record = &SaveRecord{Snapshot: "snap_9000000000000", Chain: []string{"snap_9000000000000"}, Exact: true}
	var order []string
	r.engine.ForgetSaveRecord = func(_, was string) {
		order = append(order, "forget "+was)
		r.record(store.CloudHead{})
	}
	r.engine.TakeSaveRecord = func(_, was string, theirs SaveRecord, both bool) {
		order = append(order, "take "+theirs.Snapshot+" from "+was)
	}
	r.transport.onFetchBlocks = func() { order = append(order, "files") }

	if res, err := r.engine.SyncWithPeer(context.Background(), "game1", r.peer); err != nil || res.Status != "conflict" {
		t.Fatalf("setup: sync = %+v, %v, want a conflict", res, err)
	}
	if _, err := r.engine.ResolveConflict(context.Background(), "game1", r.peer.ID, "keep-remote"); err != nil {
		t.Fatal(err)
	}
	want := "forget " + r.snap.ID + ", files, take snap_9000000000000 from "
	if got := strings.Join(order, ", "); got != want {
		t.Errorf("in order: %q, want %q", got, want)
	}
}

// Two devices save at the same moment, and their snapshots get the same id.
// The one meets a device that carries on from the save of the other: at it,
// but without a copy that proves it, or already further.
func TestSaveRecord_CarriedOnFromTheOtherSaveOfTheSameID(t *testing.T) {
	const newer = "snap_9000000000000"
	for name, theirs := range map[string]func(id string) *SaveRecord{
		"at it": func(id string) *SaveRecord { return &SaveRecord{Snapshot: id, Chain: []string{id}} },
		"further": func(id string) *SaveRecord {
			return &SaveRecord{Snapshot: newer, Chain: []string{id, newer}, Exact: true}
		},
	} {
		for maker, want := range map[string]string{"laptop": "", "here": "ours", "": "ours"} {
			t.Run(name+", made by "+maker, func(t *testing.T) {
				r := setupRecord(t)
				id := r.snap.ID
				r.record(store.CloudHead{Snapshot: id, Chain: []string{id}, Makers: map[string]string{id: "here"}})
				write(t, r.remoteDir, "slot1.sav", "theirs")
				rec := theirs(id)
				rec.Makers = map[string]string{id: maker}
				if whose, _ := r.carriedOn(rec); whose != want {
					t.Errorf("found %q behind, want %q", whose, want)
				}
			})
		}
	}
}

// Two devices save at the same moment, and their snapshots get the same id.
// A third has taken one of the two saves, and meets the device with the other.
func TestSaveRecord_ACopyOfOneOfTwoSavesOfTheSameID(t *testing.T) {
	r := setupRecord(t)
	const id = "snap_1700000000000"
	taken := []store.CapturedFile{{Path: "slot1.sav", Hash: manifestIn(t, r.localDir).Files["slot1.sav"].Hash}}
	if err := r.store.CreateSnapshot(store.Snapshot{ID: id, GameID: "game1", BranchName: "main",
		Comment: MirrorCommentPrefix + "Deck", IsSystemAuto: true}); err != nil {
		t.Fatal(err)
	}
	if err := r.store.RecordSnapshotFiles(id, taken); err != nil {
		t.Fatal(err)
	}
	r.record(store.CloudHead{Snapshot: id, Chain: []string{id}})
	write(t, r.remoteDir, "slot1.sav", "theirs")
	if whose, ok := r.carriedOn(&SaveRecord{Snapshot: id, Chain: []string{id}, Exact: true}); ok {
		t.Errorf("found %q behind, and there are two saves nobody chose between", whose)
	}
}
