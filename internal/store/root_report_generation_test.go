package store

import (
	"path/filepath"
	"testing"
)

func TestMappedRootReportGenerationSurvivesRemoveReadd(t *testing.T) {
	s := openTestStore(t)
	if err := s.CreateGame(Game{ID: "generation", Name: "Generation", SavePath: filepath.Join(t.TempDir(), "main")}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGameRoot("generation", "config", filepath.Join(t.TempDir(), "one")); err != nil {
		t.Fatal(err)
	}
	old, err := s.GameRootsMappedSince("generation")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveGameRoot("generation", "config"); err != nil {
		t.Fatal(err)
	}
	missing, err := s.GameRootsMappedSince("generation")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := missing["config"]; ok {
		t.Fatal("removed root still shown mapped")
	}
	if err := s.AddGameRoot("generation", "config", filepath.Join(t.TempDir(), "two")); err != nil {
		t.Fatal(err)
	}
	now, err := s.GameRootsMappedSince("generation")
	if err != nil {
		t.Fatal(err)
	}
	if now["config"] <= old["config"] {
		t.Fatalf("reused generation: %v then %v", old, now)
	}
	ok, err := s.SetSyncStateForRootIfMapped("generation", "peer", "config", "main", old["config"], []string{"old.sav"}, nil)
	if err != nil || ok {
		t.Fatalf("accepted stale report: %v %v", ok, err)
	}
	ok, err = s.SetSyncStateForRootIfMapped("generation", "peer", "config", "main", now["config"], []string{"new.sav"}, nil)
	if err != nil || !ok {
		t.Fatalf("rejected current report: %v %v", ok, err)
	}
	files, _, err := s.GetSyncStateForRoot("generation", "peer", "config")
	if err != nil || len(files) != 1 || files[0] != "new.sav" {
		t.Fatalf("wrong lineage: %v %v", files, err)
	}
}

// An asynchronous RefreshLineage must not write either files or an agreed
// base after RemoveRoot/AddRoot changes the mapping during manifest reads.
func TestRefreshedRootLineageRejectsOldGeneration(t *testing.T) {
	s := openTestStore(t)
	gameID := "refresh-generation"
	if err := s.CreateGame(Game{ID: gameID, Name: "Refresh", SavePath: filepath.Join(t.TempDir(), "main")}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGameRoot(gameID, "config", filepath.Join(t.TempDir(), "first")); err != nil {
		t.Fatal(err)
	}
	before, err := s.GameRootsMappedSince(gameID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveGameRoot(gameID, "config"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGameRoot(gameID, "config", filepath.Join(t.TempDir(), "second")); err != nil {
		t.Fatal(err)
	}
	committed, err := s.CommitRefreshedRootLineage(gameID, "peer", "config", before["config"], []string{"obsolete.sav"}, nil, "old-agreed")
	if err != nil || committed {
		t.Fatalf("old refresh committed: %v, %v", committed, err)
	}
	if files, _, err := s.GetSyncStateForRoot(gameID, "peer", "config"); err != nil || len(files) != 0 {
		t.Fatalf("stale refresh changed root lineage: %v, %v", files, err)
	}
	if hash := s.GetAgreedHashForRoot(gameID, "peer", "config"); hash != "" {
		t.Fatalf("stale refresh manufactured agreed hash: %q", hash)
	}
	current, err := s.GameRootsMappedSince(gameID)
	if err != nil {
		t.Fatal(err)
	}
	committed, err = s.CommitRefreshedRootLineage(gameID, "peer", "config", current["config"], []string{"new.sav"}, nil, "current-agreed")
	if err != nil || !committed {
		t.Fatalf("valid refresh was rejected: %v, %v", committed, err)
	}
	if hash := s.GetAgreedHashForRoot(gameID, "peer", "config"); hash != "current-agreed" {
		t.Fatalf("valid refresh did not advance agreed base: %q", hash)
	}
}

func TestRefreshedRootLineageLegacyZeroGeneration(t *testing.T) {
	s := openTestStore(t)
	gameID := "legacy-refresh"
	if err := s.CreateGame(Game{ID: gameID, Name: "Legacy", SavePath: filepath.Join(t.TempDir(), "main")}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGameRoot(gameID, "config", filepath.Join(t.TempDir(), "legacy")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM game_root_mapped WHERE game_id = ? AND name = ?`, gameID, "config"); err != nil {
		t.Fatal(err)
	}
	committed, err := s.CommitRefreshedRootLineage(gameID, "peer", "config", 0, []string{"legacy.sav"}, nil, "")
	if err != nil || !committed {
		t.Fatalf("legacy mapped root cannot refresh: %v, %v", committed, err)
	}
	if err := s.RemoveGameRoot(gameID, "config"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGameRoot(gameID, "config", filepath.Join(t.TempDir(), "replacement")); err != nil {
		t.Fatal(err)
	}
	committed, err = s.CommitRefreshedRootLineage(gameID, "peer", "config", 0, []string{"stale.sav"}, nil, "")
	if err != nil || committed {
		t.Fatalf("legacy refresh contaminated re-added root: %v, %v", committed, err)
	}
}

// Exercise the real upgrade runner, including repeated startup migration checks.
// Unmapped locations must stay unadmitted and existing generations/tombstones
// must survive; otherwise an upgrade could accept an obsolete report.
func TestLegacyRootGenerationMigration(t *testing.T) {
	s := openTestStore(t)
	trackGames(t, s, "upgrade")
	for _, name := range []string{"legacy", "current", "removed"} {
		if err := s.AddGameRoot("upgrade", name, filepath.Join(t.TempDir(), name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddGameRoot("upgrade", "unmapped", ""); err != nil {
		t.Fatal(err)
	}
	before, err := s.GameRootsMappedSince("upgrade")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveGameRoot("upgrade", "removed"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DELETE FROM game_root_mapped WHERE game_id = ? AND name = ?", "upgrade", "legacy"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DELETE FROM schema_migrations WHERE name = ?", "0047_legacy_root_generations.sql"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.migrate(); err != nil {
			t.Fatal(err)
		}
		got, err := s.GameRootsMappedSince("upgrade")
		if err != nil {
			t.Fatal(err)
		}
		if got["legacy"] != 1 || got["current"] != before["current"] || len(got) != 2 {
			t.Fatalf("migration mappings: %v", got)
		}
		var tombstone int64
		if err := s.db.Get(&tombstone, "SELECT mapped_ms FROM game_root_mapped WHERE game_id = ? AND name = ?", "upgrade", "removed"); err != nil {
			t.Fatal(err)
		}
		if tombstone != before["removed"] {
			t.Fatal("migration changed removal tombstone")
		}
	}
	ok, err := s.SetSyncStateForRootIfMapped("upgrade", "peer", "legacy", "main", 1, []string{"save.bin"}, nil)
	if err != nil || !ok {
		t.Fatalf("migrated immediate ack: %v %v", ok, err)
	}
	files, _, err := s.GetSyncStateForRoot("upgrade", "peer", "legacy")
	if err != nil || len(files) != 1 || files[0] != "save.bin" {
		t.Fatalf("migrated lineage: %v %v", files, err)
	}
	if err := s.RemoveGameRoot("upgrade", "legacy"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGameRoot("upgrade", "legacy", filepath.Join(t.TempDir(), "replacement")); err != nil {
		t.Fatal(err)
	}
	ok, err = s.SetSyncStateForRootIfMapped("upgrade", "peer", "legacy", "main", 1, []string{"stale.bin"}, nil)
	if err != nil || ok {
		t.Fatalf("accepted pre-remap migration token: %v %v", ok, err)
	}
}

// Clock rollback (and therefore same-millisecond re-add) cannot reuse a
// generation; saving the same prepared path identity must not advance it.
func TestRootGenerationAdvancesBeyondClockAndPreservesSameFolder(t *testing.T) {
	s := openTestStore(t)
	trackGames(t, s, "clock")
	path := filepath.Join(t.TempDir(), "config")
	if err := s.AddGameRoot("clock", "config", path); err != nil {
		t.Fatal(err)
	}
	const future = int64(1 << 60)
	if _, err := s.db.Exec("UPDATE game_root_mapped SET mapped_ms = ? WHERE game_id = ?", future, "clock"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGameRoot("clock", "config", path+string(filepath.Separator)+"."); err != nil {
		t.Fatal(err)
	}
	got, err := s.GameRootsMappedSince("clock")
	if err != nil || got["config"] != future {
		t.Fatalf("same folder advanced generation: %v %v", got, err)
	}
	if err := s.RemoveGameRoot("clock", "config"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGameRoot("clock", "config", path); err != nil {
		t.Fatal(err)
	}
	got, err = s.GameRootsMappedSince("clock")
	if err != nil || got["config"] != future+1 {
		t.Fatalf("re-add failed to advance: %v %v", got, err)
	}
}
