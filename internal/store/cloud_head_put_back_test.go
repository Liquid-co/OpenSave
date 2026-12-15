package store

import (
	"path/filepath"
	"testing"
)

// The records kept before there was a put-back column: a save that became this
// device's later than it was taken was put there, the others were played to.
func TestCloudHeadsFromBeforePutBackWasKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opensave.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// snap_1764583200000 is 2025-12-01T10:00:00Z.
	for id, since := range map[string]string{
		"played":   "2025-12-01T10:00:00.000Z",
		"put-back": "2025-12-03T18:30:00.000Z",
		"no-time":  "",
	} {
		if err := s.CreateGame(Game{ID: id, Name: id, SavePath: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
		if err := s.SetCloudHead(CloudHead{GameID: id, Snapshot: "snap_1764583200000", Since: since, Chain: []string{"snap_1764583200000"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`ALTER TABLE cloud_heads DROP COLUMN put_back`,
		`DELETE FROM schema_migrations WHERE name = '0050_cloud_head_put_back.sql'`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for id, want := range map[string]bool{"played": false, "put-back": true, "no-time": false} {
		rec, ok, err := s.GetCloudHead(id)
		if err != nil || !ok || rec.PutBack != want || rec.Snapshot != "snap_1764583200000" {
			t.Errorf("%s: record = %+v (%v, %v), want put back = %v", id, rec, ok, err, want)
		}
	}
}
