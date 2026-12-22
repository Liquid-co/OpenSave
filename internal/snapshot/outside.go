package snapshot

import (
	"fmt"
	"path/filepath"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/logging"
)

// checkOutside refuses an archive that would be written inside one of the
// folders it is made of. Reading that folder, it comes to itself and takes in
// what it has just written, for as long as the disk has room: a save of 200 kB
// made 25 GB in two minutes. And each one kept there would be part of the save
// from then on, in every later snapshot and on every device.
func checkOutside(outPath, primary string, extra map[string]string) error {
	folders := []string{primary}
	for _, folder := range extra {
		folders = append(folders, folder)
	}
	for _, folder := range folders {
		if delta.Within(filepath.Dir(outPath), folder) {
			return fmt.Errorf("snapshots would be kept inside the save itself, in %s: choose another folder for them in Settings",
				logging.Quote(filepath.Dir(outPath)))
		}
	}
	return nil
}
