package delta

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// cachedUnder builds a save whose files are all cached, then changes every
// file's bytes behind the cache's back, so a file read again gives itself away.
func cachedUnder(t *testing.T, root string, rels ...string) (before map[string]string) {
	t.Helper()
	ClearHashCache()
	stamp := time.Now().Add(-time.Hour).Truncate(time.Second)
	before = map[string]string{}
	for _, rel := range rels {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
			t.Fatal(err)
		}
		writeAt(t, full, "AAAA", stamp)
	}
	m, err := BuildManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range rels {
		before[rel] = m.Files[rel].Hash
		writeAt(t, filepath.Join(root, filepath.FromSlash(rel)), "BBBB", stamp)
	}
	return before
}

func reread(t *testing.T, root string, before map[string]string) map[string]bool {
	t.Helper()
	m, err := BuildManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for rel, h := range before {
		out[rel] = m.Files[rel].Hash != h
	}
	return out
}

func TestInvalidateFiles_OnlyTheNamedOnesAreReadAgain(t *testing.T) {
	root := t.TempDir()
	before := cachedUnder(t, root, "a.bin", "map/1.bin", "map/2.bin", "map2/1.bin", "old/deep/x.bin")
	InvalidateFiles(root, []string{
		filepath.Join(root, "map", "1.bin"),
		filepath.Join(root, "old"), // a folder: everything in it
	})
	want := map[string]bool{"map/1.bin": true, "old/deep/x.bin": true}
	for rel, again := range reread(t, root, before) {
		if again != want[rel] {
			t.Errorf("%s: read again = %v, want %v", rel, again, want[rel])
		}
	}
	// What the cache says it holds must still add up, or it would evict too
	// soon, or never.
	hashCache.Lock()
	sum := 0
	for _, e := range hashCache.entries {
		sum += e.cost
	}
	held := hashCache.bytes
	hashCache.Unlock()
	if sum != held {
		t.Errorf("the cache counts %d bytes, its entries come to %d", held, sum)
	}
}

// Names that may not be the ones the cache used drop the whole save.
func TestInvalidateFiles_DoubtDropsTheWholeSave(t *testing.T) {
	for name, path := range map[string]string{
		"outside the save": filepath.Join(os.TempDir(), "elsewhere.bin"),
		"not ASCII":        "sävé.bin",
		"the save itself":  "",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			before := cachedUnder(t, root, "a.bin", "map/1.bin")
			if !filepath.IsAbs(path) {
				path = filepath.Join(root, path)
			}
			InvalidateFiles(root, []string{path})
			for rel, again := range reread(t, root, before) {
				if !again {
					t.Errorf("%s was served from the cache", rel)
				}
			}
		})
	}
}

func TestInvalidateFiles_LinkedSaveFolder(t *testing.T) {
	base := t.TempDir()
	real, link := filepath.Join(base, "real"), filepath.Join(base, "link")
	if err := os.MkdirAll(real, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	for _, named := range []string{link, real} { // a pull names the one, the watcher the other
		before := cachedUnder(t, link, "a.bin", "b.bin")
		InvalidateFiles(link, []string{filepath.Join(named, "a.bin")})
		got := reread(t, link, before)
		if !got["a.bin"] || got["b.bin"] {
			t.Errorf("named under %s: read again a=%v b=%v, want true, false", named, got["a.bin"], got["b.bin"])
		}
	}
}
