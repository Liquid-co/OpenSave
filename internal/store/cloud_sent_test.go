package store

import (
	"path/filepath"
	"testing"
)

// A database from before a device wrote down what it sends: the snapshots it
// took are its own in the cloud, by what kind they are, and the ones a sync kept
// belong to the device named in their comments.
func TestSnapshotsFromBeforeCloudCopiesWereRecorded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opensave.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateGame(Game{ID: "celeste", Name: "Celeste", SavePath: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	for id, name := range map[string]string{"node_deck": "Steam Deck", "node_docked": "Steam Deck (docked)", "node_odd": "100%_mine"} {
		if err := s.UpsertPeer(Peer{ID: id, Name: name, Address: "192.0.2.1", Port: 1, Status: "offline"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, snap := range []Snapshot{
		{ID: "auto", IsSystemAuto: true},
		{ID: "safety", IsSystemAuto: true, Safety: true},
		{ID: "manual", Comment: "before the boss"},
		{ID: "imported", IsSystemAuto: true, Comment: "Imported from backup"},
		{ID: "synced", IsSystemAuto: true, Comment: "Synced from peer: Steam Deck"},
		{ID: "synced-with-reason", IsSystemAuto: true, Comment: "Synced from peer: Steam Deck (before the boss)"},
		{ID: "synced-docked", IsSystemAuto: true, Comment: "Synced from peer: Steam Deck (docked)"},
		{ID: "synced-odd", IsSystemAuto: true, Comment: "Synced from peer: 100%_mine"},
		{ID: "synced-gone", IsSystemAuto: true, Comment: "Synced from peer: 100 is mine"},
	} {
		snap.GameID, snap.BranchName, snap.Timestamp, snap.ZipPath = "celeste", "main", "2026-01-01T00:00:00.000Z", "x.zip"
		if err := s.CreateSnapshot(snap); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`ALTER TABLE snapshots DROP COLUMN made_by`,
		`DROP TABLE cloud_sent`,
		`ALTER TABLE settings DROP COLUMN cloud_keep`,
		`DELETE FROM schema_migrations WHERE name = '0053_cloud_sent.sql'`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for id, want := range map[string]string{
		"auto": "", "safety": "", "manual": "", "imported": "",
		"synced": "node_deck", "synced-with-reason": "node_deck",
		"synced-odd": "node_odd", "synced-gone": "",
	} {
		if snap, err := s.GetSnapshot(id); err != nil || snap.MadeBy != want {
			t.Errorf("%s was taken by %q (%v), want %q", id, snap.MadeBy, err, want)
		}
	}
	// Either is right: the comment reads the same for both.
	if snap, _ := s.GetSnapshot("synced-docked"); snap.MadeBy != "node_docked" && snap.MadeBy != "node_deck" {
		t.Errorf("synced-docked was taken by %q", snap.MadeBy)
	}
	sent, err := s.CloudCopies("celeste")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"auto": CopyAuto, "safety": CopySafety, "manual": CopyManual}
	if len(sent) != len(want) {
		t.Errorf("recorded as sent: %+v, want only the ones taken here", sent)
	}
	for id, kind := range want {
		if c := sent["celeste__main__"+id+".zip"]; c.Kind != kind || c.MadeBy != "" {
			t.Errorf("%s is recorded as %+v, want kind %s", id, c, kind)
		}
	}
}

func TestCloudCopiesAreKeptByGame(t *testing.T) {
	s := openTestStore(t)
	for _, c := range []CloudCopy{
		{RemoteName: "celeste__main__snap_1.zip", GameID: "celeste", Kind: CopyAuto},
		{RemoteName: "celeste__main__snap_2.zip", GameID: "celeste", Kind: CopyAuto, MadeBy: "nodedeck"},
		{RemoteName: "hades__main__snap_1.zip", GameID: "hades", Kind: CopyManual},
		{RemoteName: "celeste__main__snap_1.zip", GameID: "celeste", Kind: CopyManual}, // sent again
	} {
		if err := s.NoteCloudCopy(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ForgetCloudCopy("celeste__main__snap_2.zip"); err != nil {
		t.Fatal(err)
	}
	got, err := s.CloudCopies("celeste")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["celeste__main__snap_1.zip"].Kind != CopyManual {
		t.Errorf("celeste's copies = %+v, want the one, as it was last sent", got)
	}
}

func TestCloudKeepIsStored(t *testing.T) {
	s := openTestStore(t)
	if err := s.EnsureDefaultSettings(t.TempDir(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	settings, err := s.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.CloudKeep != CloudKeepLikeHere {
		t.Errorf("starts at %d, want as many as are kept here", settings.CloudKeep)
	}
	settings.CloudKeep = 5
	if err := s.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	if again, err := s.GetSettings(); err != nil || again.CloudKeep != 5 {
		t.Errorf("read back %d (%v), want 5", again.CloudKeep, err)
	}
}
