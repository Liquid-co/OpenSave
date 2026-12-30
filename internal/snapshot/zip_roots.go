package snapshot

import (
	"archive/zip"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// RootPrefix is the directory inside a snapshot archive under which a game's
// extra save locations are stored, one folder per location name. The primary
// location's files stay at the top level, exactly where they have always
// been, so every archive ever written still restores unchanged.
//
// The leading dot is doing real work. A build that predates save locations,
// handed one of these archives, extracts the prefix as a literal folder
// inside the save directory — and a dot-prefixed directory is already
// excluded from manifests, so it is never hashed, never synced, and never
// propagates to a peer. It is inert clutter in one folder rather than a
// game's configuration files scattered through its saves.
const RootPrefix = ".opensave-locations/"

// ZipRoots archives a game's primary save location plus any extra ones.
//
// extra maps location name to this device's path for it; only mapped
// locations belong in it. A location that cannot be read is recorded in
// skipped and the archive is still written — losing the config folder from
// one snapshot is a smaller harm than having no snapshot of the save at all,
// which is what returning an error here would mean.
func ZipRoots(primary string, extra map[string]string, outPath string) (skipped []string, err error) {
	skipped, _, err = ZipRootsCapturing(primary, extra, outPath)
	return skipped, err
}

// ZipRootsCapturing is ZipRoots, also reporting what it archived: for every
// file, which save location it came from, its path within that location, and
// the hash of its contents. Recording that lets a later question — "is this
// exact content recoverable from some snapshot?" — be answered exactly,
// instead of inferred from a single whole-save hash that nothing reliably
// kept current.
func ZipRootsCapturing(primary string, extra map[string]string, outPath string) (skipped []string, captured []store.CapturedFile, err error) {
	return zipRootsCapturing(primary, extra, outPath, nil)
}

// zipRootsCapturing is ZipRootsCapturing, copying unchanged files straight
// out of reuse (the previous snapshot) when it is given. See reuse.go.
func zipRootsCapturing(primary string, extra map[string]string, outPath string, reuse *reuseSource) (skipped []string, captured []store.CapturedFile, err error) {
	if len(extra) == 0 {
		return zipPathCapturing(primary, outPath, reuse)
	}

	// One archive, written in a single pass.
	//
	// Not two passes appended together: a zip has exactly one central
	// directory, at the end, and writing a second archive onto the tail of the
	// first leaves a file whose only readable index is the second one. The
	// primary save's entries are still in the bytes, and completely invisible
	// to every reader. A snapshot that silently contains no save is worse than
	// one that fails to be written.
	names := make([]string, 0, len(extra))
	for name := range extra {
		names = append(names, name)
	}
	sort.Strings(names) // stable entry order between runs
	if err := checkOutside(outPath, primary, extra); err != nil {
		return nil, nil, err
	}

	err = writeArchive(outPath, func(w *zip.Writer) error {
		var err error
		if skipped, captured, err = archiveInto(w, primary, "", "", reuse); err != nil {
			return fmt.Errorf("archive save folder: %w", err)
		}
		for _, name := range names {
			path := extra[name]
			if strings.TrimSpace(path) == "" {
				continue
			}
			sub, subFiles, subErr := archiveInto(w, path, RootPrefix+name+"/", name, reuse)
			skipped = append(skipped, sub...)
			captured = append(captured, subFiles...)
			if subErr != nil {
				// One unreadable location must not cost the snapshot of the save.
				skipped = append(skipped, path)
			}
		}
		return nil
	})
	return skipped, captured, err
}

// archiveInto writes one directory tree into an open zip under prefix.
func archiveInto(w *zip.Writer, sourcePath, prefix, root string, reuse *reuseSource) (skipped []string, captured []store.CapturedFile, err error) {
	info, err := os.Stat(sourcePath)
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() {
		name := filepath.Base(sourcePath)
		hash, addErr := reuse.addFileEntry(w, sourcePath, prefix+name, info)
		if addErr != nil {
			return nil, nil, addErr
		}
		return nil, []store.CapturedFile{{Root: root, Path: name, Hash: hash}}, nil
	}
	// An empty location still needs its folder recorded, or restoring would
	// not know the location was captured at all. The primary location writes
	// no such marker: its entries sit at the archive root, where an empty
	// name would be meaningless.
	if prefix != "" {
		if _, err := w.CreateHeader(&zip.FileHeader{Name: prefix, Method: zip.Store}); err != nil {
			return nil, nil, err
		}
	}

	// WalkDir, not Walk: Walk's extra Lstat per entry opens every file on
	// Windows, which on a save of a quarter-million files cost more than the
	// archiving itself once unchanged files are copied (reuse.go).
	sourcePath = delta.RealRoot(sourcePath) // a linked save folder is walked where it points (delta.RealRoot)
	walkErr := filepath.WalkDir(sourcePath, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			// Unreadable subtree — record it and move on.
			if path != sourcePath {
				skipped = append(skipped, path)
				return nil
			}
			return walkErr
		}
		if path == sourcePath {
			return nil
		}
		rel, err := filepath.Rel(sourcePath, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			// Explicit directory entries keep empty dirs restorable.
			_, err := w.CreateHeader(&zip.FileHeader{Name: prefix + rel + "/", Method: zip.Store})
			return err
		}
		// OpenSave's own temporary file for a file being pulled: never part
		// of the save, and gone by the time it is read.
		if strings.HasSuffix(rel, delta.TmpSuffix) {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			skipped = append(skipped, path)
			return nil
		}
		hash, addErr := reuse.addFileEntry(w, path, prefix+rel, info)
		if addErr != nil {
			// The file, or the archive: a full disk is no file's fault.
			if err := w.Flush(); err != nil {
				return err
			}
			skipped = append(skipped, path)
			return nil
		}
		captured = append(captured, store.CapturedFile{Root: root, Path: rel, Hash: hash})
		return nil
	})
	return skipped, captured, walkErr
}

// ArchivedRoots lists the extra location names stored in an archive.
func ArchivedRoots(zipPath string) ([]string, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	seen := map[string]bool{}
	for _, f := range r.File {
		name, ok := rootOfEntry(f.Name)
		if ok {
			seen[name] = true
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// rootOfEntry reports which extra location an archive entry belongs to, and
// whether it belongs to one at all. Entries outside the prefix are the
// primary location's, as they always were.
func rootOfEntry(entry string) (string, bool) {
	if !strings.HasPrefix(entry, RootPrefix) {
		return "", false
	}
	rest := strings.TrimPrefix(entry, RootPrefix)
	name, _, _ := strings.Cut(rest, "/")
	if name == "" {
		return "", false
	}
	return name, true
}

// UnzipRoots restores an archive, sending each location's files to that
// location's own directory on this device.
//
// A location the archive contains but this device has no path for is skipped
// and named in unplaced. It is emphatically NOT extracted into the primary
// save folder: that would put a config file among the saves, which is the
// failure this whole layout exists to avoid, and it would do so during a
// restore — the operation someone reaches for when things have already gone
// wrong.
//
// The files keep names are left as they are in every location: not removed,
// not written over, not written when missing. A main save that is one file is
// the save, and is never kept.
func UnzipRoots(zipPath, primary string, extra map[string]string, keep Keep) (unplaced []string, err error) {
	return UnzipRootsProgress(zipPath, primary, extra, keep, nil)
}

// UnzipRootsProgress is UnzipRoots telling progress how far it is.
func UnzipRootsProgress(zipPath, primary string, extra map[string]string, keep Keep, progress Progress) (unplaced []string, err error) {
	keep, err = guardKeep(keep)
	if err != nil {
		return nil, err
	}
	// Every location this can write into, dropped from the hash cache. See
	// UnzipTo for why this is defence in depth rather than the guard that is
	// currently doing the work.
	defer func() {
		delta.InvalidateRoot(primary)
		for _, path := range extra {
			delta.InvalidateRoot(path)
		}
	}()

	// Before anything is cleared: an archive that cannot be laid out on disk
	// is refused here, for every caller — a restore, a branch switch, an
	// imported backup — rather than found part-way through, with the folders
	// already emptied (GitHub #60).
	if err := CheckExtractable(zipPath); err != nil {
		return nil, err
	}
	// And one that would have to write where a file it leaves alone stands.
	if err := checkKeptClashes(zipPath, restoreTargets(primary, extra), isFilePath(primary), keep); err != nil {
		return nil, err
	}

	// And one that would have to remove a file another program has open.
	if err := checkFree(restoreTargets(primary, extra), keep); err != nil {
		return nil, err
	}

	roots, err := ArchivedRoots(zipPath)
	if err != nil {
		return nil, err
	}
	if len(roots) == 0 {
		return nil, unzipTo(zipPath, primary, keep, progress)
	}

	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	// Every location is emptied before its files go back — the primary one
	// included, which the single-root path gets from UnzipTo and this one has
	// to do for itself. Restoring means "make this folder look like it did",
	// and leaving behind files that were not in the snapshot silently merges
	// two states: the thing someone restoring a save is trying to undo.
	primaryIsFile := false
	if info, statErr := os.Stat(primary); statErr == nil {
		primaryIsFile = !info.IsDir()
	}
	if primaryIsFile {
		_ = os.Chmod(primary, 0o666)
		markRemovedTree(primary)
		if err := os.Remove(primary); err != nil {
			return nil, fmt.Errorf("remove old save file: %w", err)
		}
		if err := mkdirMarked(filepath.Dir(primary)); err != nil {
			return nil, err
		}
	} else {
		if err := mkdirMarked(primary); err != nil {
			return nil, err
		}
		if err := clearSavePathGuarded(primary, keepIn(keep, "")); err != nil {
			return nil, fmt.Errorf("clear %s: %w", primary, err)
		}
	}

	cleared := map[string]bool{}
	missing := map[string]bool{}
	var jobs []extractJob
	for _, f := range r.File {
		name, isRoot := rootOfEntry(f.Name)
		target := primary
		entry := f.Name
		if !isRoot && primaryIsFile {
			// A single-file save restores as the file itself, not into a
			// directory named after it.
			target = filepath.Dir(primary)
			entry = filepath.Base(primary)
		}
		if isRoot {
			path, ok := extra[name]
			if !ok || strings.TrimSpace(path) == "" {
				missing[name] = true
				continue
			}
			target = path
			if !cleared[name] {
				if err := mkdirMarked(target); err != nil {
					return nil, err
				}
				if err := clearSavePathGuarded(target, keepIn(keep, name)); err != nil {
					return nil, fmt.Errorf("clear %s: %w", target, err)
				}
				cleared[name] = true
			}
			entry = strings.TrimPrefix(f.Name, RootPrefix+name+"/")
			if entry == "" {
				// The location's own folder marker.
				if err := mkdirMarked(target); err != nil {
					return nil, err
				}
				continue
			}
		}
		if !f.FileInfo().IsDir() && (isRoot || !primaryIsFile) {
			location := ""
			if isRoot {
				location = name
			}
			if keep(location, entry) {
				continue // left as it is on disk, or missing (see Keep)
			}
		}
		jobs = append(jobs, extractJob{f: f, destDir: target, rel: entry})
	}
	if err := extractAll(jobs, primary, progress); err != nil {
		return nil, err
	}

	for name := range missing {
		unplaced = append(unplaced, name)
	}
	sort.Strings(unplaced)
	return unplaced, nil
}

// RootOfArchiveEntry reports which extra save location an archive entry
// belongs to, and whether it belongs to one at all. Exported so callers that
// work on single entries — restoring one file out of a snapshot — can send it
// to the right folder instead of assuming the save folder.
func RootOfArchiveEntry(entry string) (string, bool) { return rootOfEntry(entry) }

// ArchiveEntryRelPath strips the location prefix from an entry, giving the
// path relative to that location's own folder. Entries outside the prefix are
// returned unchanged, since they are already relative to the save folder.
func ArchiveEntryRelPath(entry string) string {
	name, ok := rootOfEntry(entry)
	if !ok {
		return entry
	}
	return strings.TrimPrefix(entry, RootPrefix+name+"/")
}
