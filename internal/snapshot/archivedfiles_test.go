package snapshot

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/opensave/opensave/internal/store"
)

// Read back from its archive, a snapshot lists what taking it recorded: the
// same paths, locations and hashes.
func TestArchivedFiles_AsTakingItRecorded(t *testing.T) {
	primary, config := t.TempDir(), t.TempDir()
	for path, content := range map[string]string{
		filepath.Join(primary, "slot1.sav"):         "one",
		filepath.Join(primary, "deep", "slot2.sav"): "two",
		filepath.Join(config, "settings.ini"):       "three",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	zipPath := filepath.Join(t.TempDir(), "snap_1.zip")
	_, taken, err := ZipRootsCapturing(primary, map[string]string{"config": config}, zipPath)
	if err != nil {
		t.Fatal(err)
	}
	read, err := ArchivedFiles(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range [][]store.CapturedFile{taken, read} {
		sort.Slice(l, func(i, j int) bool { return l[i].Root+"/"+l[i].Path < l[j].Root+"/"+l[j].Path })
	}
	if len(read) != 3 || !reflect.DeepEqual(read, taken) {
		t.Errorf("read back %+v, recorded %+v", read, taken)
	}
}
