package snapshot

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/fsx"
)

// A restore and a switch of branch empty the save folder first, and on Windows
// a file that another program has open can be neither deleted nor replaced. It
// was found when its turn came, with the files before it gone already; putting
// the save back began by emptying the folder again, and failed at the same
// file. The game itself is such a program, and so was OpenSave, while a sync
// was fetching a save into its temporary files.

// ErrOpenElsewhere is what a restore or a switch of branch fails with then,
// before it has changed anything.
var ErrOpenElsewhere = errors.New("is open in another program. Close it and try again; nothing was changed")

// openWait is how long such a file is waited for: a virus scanner or a backup
// is done sooner.
var openWait = 3 * time.Second

// checkFree reports a file that emptying the save locations would not be able
// to remove.
func checkFree(targets map[string]string, keep Keep) error {
	keep, err := guardKeep(keep)
	if err != nil {
		return err
	}
	until := time.Now().Add(openWait)
	for name, path := range targets {
		if path == "" {
			continue
		}
		if err := checkFreeIn(path, "", keepIn(keep, name), until); err != nil {
			return err
		}
	}
	return nil
}

func checkFreeIn(path, rel string, keep func(rel string) bool, until time.Time) error {
	info, err := os.Lstat(path)
	if err != nil {
		return nil // not there, or not to be read: for what follows to say
	}
	if info.IsDir() {
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil
		}
		for _, e := range entries {
			if err := checkFreeIn(filepath.Join(path, e.Name()), strings.TrimPrefix(rel+"/"+e.Name(), "/"), keep, until); err != nil {
				return err
			}
		}
		return nil
	}
	if rel != "" && keep(rel) || isSyncTemp(path) {
		return nil
	}
	for fsx.HeldOpen(path) {
		if time.Now().After(until) {
			return fmt.Errorf("%s %w", filepath.Base(path), ErrOpenElsewhere)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}

// isSyncTemp reports whether a file is one a sync is fetching into, or left.
// It is no part of the save, and the sync may have it open.
func isSyncTemp(path string) bool { return strings.HasSuffix(path, delta.TmpSuffix) }

// fillMissing puts back the files of an archive that are not on disk, and
// touches none that is.
func fillMissing(archive, savePath string, roots map[string]string, keep Keep) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer r.Close()
	defer delta.InvalidateRoot(savePath)
	oneFile := len(filepath.Ext(savePath)) > 1
	if info, err := os.Stat(savePath); err == nil {
		oneFile = !info.IsDir()
	}
	var jobs []extractJob
	for _, f := range r.File {
		location, dir, rel := "", savePath, f.Name
		if name, isRoot := rootOfEntry(f.Name); isRoot {
			if location, dir, rel = name, roots[name], ArchiveEntryRelPath(f.Name); dir == "" || rel == "" {
				continue
			}
			defer delta.InvalidateRoot(dir)
		} else if oneFile {
			dir, rel = filepath.Dir(savePath), filepath.Base(savePath)
		}
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil ||
			(location != "" || !oneFile) && keep(location, rel) {
			continue
		}
		jobs = append(jobs, extractJob{f: f, destDir: dir, rel: rel})
	}
	return extractAll(jobs, savePath, nil)
}
