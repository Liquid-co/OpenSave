package watcher

import (
	"os"
	"path/filepath"
	"testing"
)

// The look with no event behind it does not open the files of a save that is
// as it was: only a changed one is waited on.
func TestReconcile_UnchangedIsRecognised(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.sav"), []byte("a"), 0o666); err != nil {
		t.Fatal(err)
	}
	hash, _, err := buildForTest(dir)
	if err != nil {
		t.Fatal(err)
	}
	col := newCollector()
	eng := New(col.callbacks())
	t.Cleanup(eng.Stop)
	gw := &gameWatch{gameID: "g", savePath: dir}
	if eng.unchanged(gw) {
		t.Error("a game with no recorded hash was called unchanged")
	}
	col.mu.Lock()
	col.manifestHashes["g"] = hash
	col.mu.Unlock()
	if !eng.unchanged(gw) {
		t.Error("an unchanged save was not recognised")
	}
	if err := os.WriteFile(filepath.Join(dir, "b.sav"), []byte("b"), 0o666); err != nil {
		t.Fatal(err)
	}
	if eng.unchanged(gw) {
		t.Error("a changed save was called unchanged")
	}
}
