package snapshot

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/store"
)

// receive is a save arriving from another device: the one here is kept, and
// the one that came is recorded with the time the other device made it.
func receive(t *testing.T, env *testEnv, slot string, made time.Time) store.Snapshot {
	t.Helper()
	if _, err := env.mgr.CreateBeforeReplacing("game1", "before sync replaced local files"); err != nil {
		t.Fatal(err)
	}
	writeSave(t, env.saveDir, "slot1.sav", slot)
	now := env.mgr.now
	env.mgr.now = func() time.Time { return made }
	defer func() { env.mgr.now = now }()
	s, err := env.mgr.Create("game1", "Synced from peer: Deck (Auto backup)", true)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func saveOf(t *testing.T, env *testEnv, branch string) store.Snapshot {
	t.Helper()
	s, ok, err := env.mgr.SaveOf("game1", branch, nil)
	if err != nil || !ok {
		t.Fatalf("no save on %s: %v", branch, err)
	}
	return s
}

// The save that arrived is the save, not the copy of the one it replaced,
// which is dated later: the other device made it before it was sent.
func TestSaveOf_TheOneThatArrived(t *testing.T) {
	env := setup(t)
	writeSave(t, env.saveDir, "slot1.sav", "one")
	if _, err := env.mgr.Create("game1", "Auto backup", true); err != nil {
		t.Fatal(err)
	}
	came := receive(t, env, "two", env.mgr.now())
	replaced, err := env.mgr.CreateBeforeReplacing("game1", "before sync replaced local files")
	if err != nil {
		t.Fatal(err)
	}
	if s := saveOf(t, env, "main"); s.ID != came.ID {
		t.Errorf("the save is said to be %q (%s), want the one that arrived", s.Comment, s.Timestamp)
	}
	// Nor is it deleted for its age while the copy stays.
	env.mgr.now = func() time.Time { return time.Now().Add(300 * 24 * time.Hour) }
	env.mgr.PruneOlderThan(30)
	for _, s := range []store.Snapshot{came, replaced} {
		if _, err := env.store.GetSnapshot(s.ID); err != nil {
			t.Errorf("%q was deleted for its age", s.Comment)
		}
	}
}

// Back on a branch, its save is the one it was left with, also where another
// device's clock ran ahead and dated an earlier one later.
func TestSwitchBranch_BackToTheSaveItWasLeftWith(t *testing.T) {
	env := setup(t)
	writeSave(t, env.saveDir, "slot1.sav", "one")
	receive(t, env, "from the Deck", time.Now().Add(6*time.Hour))
	writeSave(t, env.saveDir, "slot1.sav", "played on here")
	if _, err := env.mgr.Create("game1", "Auto backup", true); err != nil {
		t.Fatal(err)
	}
	if _, err := env.mgr.CreateBranch("game1", "fresh", false); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"fresh", "main"} {
		if err := env.mgr.SwitchBranch("game1", b); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(env.saveDir, "slot1.sav")); string(got) != "played on here" {
		t.Errorf("back on main with %q", got)
	}
	// What is recorded there after that is its save again.
	writeSave(t, env.saveDir, "slot1.sav", "and on")
	receive(t, env, "newer yet", time.Now().Add(7*time.Hour))
	if s := saveOf(t, env, "main"); s.Comment != "Synced from peer: Deck (Auto backup)" {
		t.Errorf("the save is said to be %q", s.Comment)
	}
}
