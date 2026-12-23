package watcher

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/delta"
)

// One file written costs reading that file again, not the save. The other
// file's bytes are changed behind the cache's back, on the same size and time:
// were it read again, its hash would move.
func TestAChange_RereadsOnlyWhatChanged(t *testing.T) {
	saveDir := t.TempDir()
	still, sub := filepath.Join(saveDir, "still.bin"), filepath.Join(saveDir, "map", "1.bin")
	stamp := time.Now().Add(-time.Hour).Truncate(time.Second)
	put := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	put(still, "AAAA")
	put(sub, "AAAA")
	delta.ClearHashCache()
	put(still, "BBBB") // before the watch: no event will name it
	first, err := delta.BuildManifest(saveDir)
	if err != nil {
		t.Fatal(err)
	}
	put(still, "CCCC")

	col := newCollector()
	eng := New(col.callbacks())
	defer eng.Stop()
	if err := eng.Watch("game1", saveDir); err != nil {
		t.Fatal(err)
	}
	// Twice: a new file, and a change that keeps size and time, which only the
	// event tells apart.
	if err := os.WriteFile(filepath.Join(saveDir, "map", "2.bin"), []byte("new"), 0o666); err != nil {
		t.Fatal(err)
	}
	put(sub, "ZZZZ")
	if !waitFor(t, 15*time.Second, func() bool { return col.snapshotCount() >= 1 }) {
		t.Fatal("the change was not snapshotted")
	}
	after, err := delta.BuildManifest(saveDir)
	if err != nil {
		t.Fatal(err)
	}
	if after.Files["map/1.bin"].Hash == first.Files["map/1.bin"].Hash {
		t.Error("map/1.bin changed and the filesystem said so, but its old hash was served")
	}
	if after.Files["still.bin"].Hash != first.Files["still.bin"].Hash {
		t.Error("still.bin was read again for a change to other files")
	}
}

// Events were lost, so it is not known what changed: everything is read again.
func TestTouched_UnknownDropsEverything(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.bin")
	stamp := time.Now().Add(-time.Hour).Truncate(time.Second)
	write := func(s string) string {
		_ = os.WriteFile(path, []byte(s), 0o666)
		_ = os.Chtimes(path, stamp, stamp)
		m, err := delta.BuildManifest(dir)
		if err != nil {
			t.Fatal(err)
		}
		return m.Files["a.bin"].Hash
	}
	delta.ClearHashCache()
	first := write("AAAA")
	gw := &gameWatch{savePath: dir}
	gw.dropTouched()
	if write("BBBB") != first {
		t.Fatal("nothing was named, but the file was read again")
	}
	gw.touchRegistered() // asked to look again without being told where
	gw.dropTouched()
	if write("BBBB") == first {
		t.Error("it was not known what changed, but the old hash was served")
	}
	if gw.touchedAll || gw.touched != nil {
		t.Error("the next burst starts with the last one's list")
	}
}
