package snapshot

import (
	"fmt"
	"os"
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
		info, err := os.Stat(folder)
		if err != nil || !info.IsDir() {
			continue
		}
		if isWithin(filepath.Dir(outPath), info) {
			return fmt.Errorf("snapshots would be kept inside the save itself, in %s: choose another folder for them in Settings",
				logging.Quote(filepath.Dir(outPath)))
		}
	}
	return nil
}

// isWithin reports whether dir is the given folder or is below it, whatever
// links lead there. dir need not exist yet.
func isWithin(dir string, folder os.FileInfo) bool {
	for i := 0; i < 255; i++ {
		dir = delta.RealRoot(dir)
		if at, err := os.Stat(dir); err == nil && os.SameFile(at, folder) {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
	return false
}
