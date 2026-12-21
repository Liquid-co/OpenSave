package snapshot

import (
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/fsx"
	"github.com/opensave/opensave/internal/store"
)

// What restoring a snapshot would do, worked out without doing it.
//
// Restore empties each save location and puts the snapshot's files back, so
// "Restore" on its own asks someone to trust a timestamp. This says, file by
// file, what would change: files the snapshot has in another version, files
// it would bring back, and files it would remove because they came later —
// all of which the safety snapshot taken first keeps.
//
// It mirrors UnzipRoots rather than approximating it: the same locations are
// emptied, a location the snapshot names but this device has no folder for is
// left alone (and listed as such), a single-file save is compared as that
// file, and the files a restore leaves alone (Keep) are counted rather than
// listed, since the restore does not touch them.

// Change kinds, as the preview names them.
const (
	ChangeModified = "changed"  // in both, with different contents
	ChangeRestored = "restored" // in the snapshot only: it comes back
	ChangeRemoved  = "removed"  // on disk only: restoring removes it
)

// FileChange is one file a restore would touch.
type FileChange struct {
	// Location is the extra save location the file belongs to; empty for the
	// game's main save folder.
	Location     string `json:"location,omitempty"`
	Path         string `json:"path"`
	Change       string `json:"change"`
	CurrentSize  int64  `json:"currentSize"`
	SnapshotSize int64  `json:"snapshotSize"`
}

// RestorePreview is everything a restore would change.
type RestorePreview struct {
	SnapshotID string       `json:"snapshotId"`
	Changes    []FileChange `json:"changes"`
	// Unchanged counts the files a restore would write back exactly as they
	// already are.
	Unchanged int `json:"unchanged"`
	// Unplaced names locations the snapshot has files for and this device has
	// no folder for; a restore leaves them out, and so does this.
	Unplaced []string `json:"unplaced,omitempty"`
	// Kept counts the files here a restore leaves as they are, because this
	// device's restore rules leave them alone (Keep).
	Kept int `json:"kept"`
	// NotWritten counts the files the snapshot holds that a restore leaves
	// alone and that are missing here: the restore does not bring them back.
	// NotWrittenFiles names them.
	NotWritten      int       `json:"notWritten"`
	NotWrittenFiles []LeftOut `json:"notWrittenFiles,omitempty"`
}

// LeftOut is a file a snapshot holds that a restore leaves alone and that is
// missing here, so the restore does not write it back.
type LeftOut struct {
	// Location is the extra save location it belongs to; empty for the main
	// save folder.
	Location string `json:"location,omitempty"`
	Path     string `json:"path"`
}

// ArchivePath is the file's name in the snapshot: what restoring it on its
// own (RestoreSingleFile, `opensave files`) takes.
func (f LeftOut) ArchivePath() string {
	if f.Location == "" {
		return f.Path
	}
	return RootPrefix + f.Location + "/" + f.Path
}

// KeptReport is what a restore of a snapshot leaves alone: Kept files here
// stay as they are, and NotWritten ones, held by the snapshot but missing
// here, are not written back.
type KeptReport struct {
	Kept       int       `json:"kept"`
	NotWritten []LeftOut `json:"notWritten,omitempty"`
}

// KeptByRestore is the part of PreviewRestore that says what a restore leaves
// alone, without reading any file's content: cheap enough to report alongside
// a restore.
func (m *Manager) KeptByRestore(gameID, snapshotID string) (KeptReport, error) {
	preview, err := m.planRestore(gameID, snapshotID, false)
	if err != nil {
		return KeptReport{}, err
	}
	return KeptReport{Kept: preview.Kept, NotWritten: preview.NotWrittenFiles}, nil
}

// Identical reports whether restoring would change nothing at all, and leave
// nothing out that the snapshot holds.
func (p RestorePreview) Identical() bool { return len(p.Changes) == 0 && p.NotWritten == 0 }

type archived struct {
	size uint64
	crc  uint32
}

// PreviewRestore works out what Restore(gameID, snapshotID) would change.
func (m *Manager) PreviewRestore(gameID, snapshotID string) (RestorePreview, error) {
	return m.planRestore(gameID, snapshotID, true)
}

// planRestore is PreviewRestore. Without compare, a file the same size as its
// copy in the snapshot is taken as unchanged rather than read to be sure: what
// is left alone comes out the same, and nothing is read.
func (m *Manager) planRestore(gameID, snapshotID string, compare bool) (RestorePreview, error) {
	game, err := m.Store.GetGame(gameID)
	if err != nil {
		return RestorePreview{}, err
	}
	snap, err := m.Store.GetSnapshot(snapshotID)
	if err != nil {
		return RestorePreview{}, err
	}
	if snap.GameID != gameID {
		return RestorePreview{}, fmt.Errorf("snapshot %q does not belong to game %q: %w", snapshotID, gameID, store.ErrNotFound)
	}
	roots, err := m.Store.GameRootPaths(gameID)
	if err != nil {
		roots = nil
	}
	keep, err := m.keepFor(game)
	if err != nil {
		return RestorePreview{}, err
	}

	entries, err := ArchiveEntries(snap.ZipPath)
	if err != nil {
		return RestorePreview{}, fmt.Errorf("open snapshot %s: %w", snapshotID, err)
	}

	primaryIsFile := false
	if info, statErr := os.Stat(game.SavePath); statErr == nil {
		primaryIsFile = !info.IsDir()
	}
	// A restore the files it leaves alone would stand in the way of is
	// refused; so is its preview, with the same words.
	if err := keptClashes(entries, restoreTargets(game.SavePath, roots), primaryIsFile, keep); err != nil {
		return RestorePreview{}, err
	}
	// kept is keep, except for a main save that is one file: that file is the
	// save, and a restore always writes it.
	kept := func(location, rel string) bool {
		if location == "" && primaryIsFile {
			return false
		}
		return keep(location, rel)
	}

	// What the snapshot holds, per location, and which locations a restore
	// would empty: the main folder always, an extra one when the snapshot
	// has anything for it and this device has a folder to put it in.
	inSnapshot := map[string]map[string]archived{"": {}}
	unplaced := map[string]bool{}
	for _, f := range entries {
		location, isRoot := rootOfEntry(f.Name)
		rel := f.Name
		if isRoot {
			if path, ok := roots[location]; !ok || strings.TrimSpace(path) == "" {
				unplaced[location] = true
				continue
			}
			rel = strings.TrimPrefix(f.Name, RootPrefix+location+"/")
			if inSnapshot[location] == nil {
				inSnapshot[location] = map[string]archived{}
			}
		} else if primaryIsFile {
			rel = filepath.Base(game.SavePath)
		}
		if rel == "" || strings.HasSuffix(rel, "/") {
			continue // a folder, not a file
		}
		inSnapshot[location][rel] = archived{size: f.Size, crc: f.CRC32}
	}

	preview := RestorePreview{SnapshotID: snapshotID, Changes: []FileChange{}}
	for location, files := range inSnapshot {
		dir := game.SavePath
		if location != "" {
			dir = roots[location]
		}
		onDisk, err := filesUnder(dir)
		if err != nil {
			return RestorePreview{}, fmt.Errorf("read %s: %w", dir, err)
		}
		for rel, a := range files {
			size, present := onDisk[rel]
			if kept(location, rel) {
				if present {
					preview.Kept++
				} else {
					preview.NotWritten++
					preview.NotWrittenFiles = append(preview.NotWrittenFiles, LeftOut{Location: location, Path: rel})
				}
				continue
			}
			switch {
			case !present:
				preview.Changes = append(preview.Changes, FileChange{Location: location, Path: rel, Change: ChangeRestored, SnapshotSize: int64(a.size)})
			case uint64(size) != a.size || (compare && !sameContent(filepath.Join(pathBase(dir, primaryIsFile && location == ""), filepath.FromSlash(rel)), a.crc)):
				preview.Changes = append(preview.Changes, FileChange{Location: location, Path: rel, Change: ChangeModified, CurrentSize: size, SnapshotSize: int64(a.size)})
			default:
				preview.Unchanged++
			}
		}
		for rel, size := range onDisk {
			if _, inSnap := files[rel]; inSnap {
				continue
			}
			if kept(location, rel) {
				preview.Kept++
				continue
			}
			preview.Changes = append(preview.Changes, FileChange{Location: location, Path: rel, Change: ChangeRemoved, CurrentSize: size})
		}
	}
	for name := range unplaced {
		preview.Unplaced = append(preview.Unplaced, name)
	}
	sort.Strings(preview.Unplaced)
	sort.Slice(preview.Changes, func(i, j int) bool {
		a, b := preview.Changes[i], preview.Changes[j]
		if a.Location != b.Location {
			return a.Location < b.Location
		}
		return a.Path < b.Path
	})
	sort.Slice(preview.NotWrittenFiles, func(i, j int) bool {
		a, b := preview.NotWrittenFiles[i], preview.NotWrittenFiles[j]
		if a.Location != b.Location {
			return a.Location < b.Location
		}
		return a.Path < b.Path
	})
	return preview, nil
}

// filesUnder lists the files in a save location by slash-separated path
// relative to it, with their sizes. A save that is a single file is listed as
// that file; a location that does not exist yet holds nothing.
func filesUnder(root string) (map[string]int64, error) {
	out := map[string]int64{}
	info, err := os.Stat(root)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		out[filepath.Base(root)] = info.Size()
		return out, nil
	}
	root = delta.RealRoot(root) // a linked save folder is walked where it points (delta.RealRoot)
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if path == root {
				return walkErr
			}
			return nil // unreadable below the root: the same skip a snapshot makes
		}
		if d.IsDir() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = fi.Size()
		return nil
	})
	return out, err
}

// pathBase is the folder a location's relative paths are joined to: the
// location itself, or the folder holding a single-file save.
func pathBase(dir string, singleFile bool) string {
	if singleFile {
		return filepath.Dir(dir)
	}
	return dir
}

// sameContent compares a file on disk with an archived one by the checksum
// the archive already holds, so nothing is extracted. Read shared, the way a
// snapshot reads it, so a game holding the file open does not fail this.
func sameContent(path string, want uint32) bool {
	f, err := fsx.OpenShared(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := crc32.NewIEEE()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return h.Sum32() == want
}
