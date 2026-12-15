package syncengine

import (
	"context"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// The snapshot recorded under the peer's id after a pull records what it
// holds, like any snapshot here: the next snapshot reuses it rather than
// compressing the whole save again.
func TestSync_TheSnapshotAfterAPullRecordsItsFiles(t *testing.T) {
	env := setupEngine(t)
	write(t, env.remoteDir, "save.dat", "remote progress")
	write(t, env.remoteDir, "profile.dat", "remote profile")
	env.transport.latestSnap = &SnapshotInfo{ID: "snap_777", Timestamp: "2026-06-01T00:00:00.000Z", Comment: "peer snap"}

	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.GetSnapshot("snap_777"); err != nil {
		t.Fatalf("mirror snapshot not recorded: %v", err)
	}
	files, err := env.store.SnapshotFiles("snap_777")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Errorf("the snapshot after the pull records %d file(s), want 2: %+v", len(files), files)
	}
}

// The snapshot recorded after a pull is the save as it now stands here, and
// goes to the cloud like any new snapshot. It used not to, so a device that
// took its save from another by syncing never had it backed up.
func TestSync_TheSnapshotAfterAPullIsUploaded(t *testing.T) {
	env := setupEngine(t)
	var sent []string
	env.engine.Snapshots.OnUpload = func(zipPath, remoteName string) { sent = append(sent, remoteName) }
	write(t, env.remoteDir, "save.dat", "remote progress")
	env.transport.latestSnap = &SnapshotInfo{ID: "snap_778", Timestamp: "2026-06-01T00:00:00.000Z", Comment: "peer snap"}

	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	want := "game1__main__snap_778.zip"
	for _, n := range sent {
		if n == want {
			return
		}
	}
	t.Fatalf("uploads %v, want %s among them", sent, want)
}

// Which branch the other device answered with is kept, for the game page to
// say which devices are on which branch as of the last sync.
func TestSync_NotesTheBranchThePeerIsOn(t *testing.T) {
	env := setupEngine(t)
	write(t, env.remoteDir, "save.dat", "remote progress")
	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	got, err := env.store.PeerBranches("game1")
	if err != nil || got[env.peer.ID].Branch != "main" || got[env.peer.ID].SeenMs == 0 {
		t.Fatalf("peer branches %+v (err %v), want main with a time", got, err)
	}
}

// Somebody on the other device went back to an older save. Its newest snapshot
// is then the copy kept of the save they left, not the save it is at: the copy
// kept here goes by the one it is of, and nothing goes up to a cloud the two
// may share under the name of the other.
func TestSync_TheCopyKeptGoesByTheSaveThePeerIsAt(t *testing.T) {
	env := setupEngine(t)
	var sent []string
	env.engine.Snapshots.OnUpload = func(zipPath, remoteName string) { sent = append(sent, remoteName) }
	write(t, env.remoteDir, "save.dat", "the older save")
	env.transport.latestSnap = &SnapshotInfo{ID: "snap_900", Timestamp: "2026-06-02T00:00:00.000Z", Comment: "Pre-rollback safety restore point"}
	env.transport.record = &SaveRecord{Snapshot: "snap_800", Chain: []string{"snap_800"}, Exact: true, PutBack: true}

	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.GetSnapshot("snap_900"); err == nil {
		t.Error("the older save is kept under the name of the one it replaced there")
	}
	if snap, err := env.store.GetSnapshot("snap_800"); err != nil || snap.Comment != MirrorCommentPrefix+env.peer.Name {
		t.Errorf("the copy kept = %+v, %v, want it under snap_800", snap, err)
	}
	if len(sent) != 1 || sent[0] != "game1__main__snap_800.zip" {
		t.Errorf("uploaded %v, want the save under its own name alone", sent)
	}
}

// The peer has changed its save since its newest snapshot, or this sync merged
// two saves: what is here is no snapshot of the peer's, and does not go up
// under the name of one.
func TestSync_ASaveThatIsNoSnapshotOfThePeersIsNotUploadedAsOne(t *testing.T) {
	for name, setup := range map[string]func(env *engineEnv){
		"changed since": func(env *engineEnv) {
			env.transport.record = &SaveRecord{Snapshot: "snap_700", Chain: []string{"snap_700"}}
		},
		"merged": func(env *engineEnv) {
			env.transport.record = &SaveRecord{Snapshot: "snap_700", Chain: []string{"snap_700"}, Exact: true}
			write(t, env.localDir, "mine.dat", "only here")
			// Last synced since: each side has a file the other has yet to get,
			// and neither has changed one.
			time.Sleep(5 * time.Millisecond)
			env.engine.recordSynced("game1", env.peer.ID)
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := setupEngine(t)
			var sent []string
			env.engine.Snapshots.OnUpload = func(zipPath, remoteName string) { sent = append(sent, remoteName) }
			write(t, env.remoteDir, "save.dat", "remote progress")
			env.transport.latestSnap = &SnapshotInfo{ID: "snap_700", Timestamp: "2026-06-01T00:00:00.000Z"}
			setup(env)
			if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
				t.Fatal(err)
			}
			for _, n := range sent {
				if n == "game1__main__snap_700.zip" {
					t.Errorf("uploaded as the peer's snapshot: %v", sent)
				}
			}
			if readSaveFile(t, env.localDir, "save.dat") != "remote progress" {
				t.Error("setup: the save never arrived")
			}
		})
	}
}

// A file the peer has that could not be kept here leaves the copy short of it.
func TestIsMirror_AMissingFileIsNotTheSnapshot(t *testing.T) {
	env := setupEngine(t)
	served := ManifestResponse{
		Manifest:   delta.Manifest{Files: map[string]delta.FileEntry{"a.sav": {Hash: "1"}, "b.sav": {Hash: "2"}}},
		SaveRecord: &SaveRecord{Snapshot: "snap_1", Chain: []string{"snap_1"}, Exact: true},
	}
	all := []store.CapturedFile{{Path: "a.sav", Hash: "1"}, {Path: "b.sav", Hash: "2"}}
	if !env.engine.isMirror("game1", "snap_1", all, served) {
		t.Error("the peer's snapshot, file for file, is not taken for it")
	}
	if env.engine.isMirror("game1", "snap_1", all[:1], served) {
		t.Error("a file short, and still taken for the peer's snapshot")
	}
}
