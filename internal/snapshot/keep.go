package snapshot

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/opensave/opensave/internal/ignore"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/winreg"
)

// Keep reports whether a restore must leave a file alone: not delete it, not
// overwrite it, not write it when it is missing. location is "" for the game's
// main save folder or the name of an extra save location; rel is the file's
// path relative to that location, with forward slashes.
//
// The files kept are the ones this device's rules exclude from syncing: its
// graphics settings, its logs, whatever someone has said belongs to this
// machine. Syncing never touches them (see syncengine/ignore.go), and neither
// does a restore. Snapshots still capture them, so any one of them can still
// be brought back on its own.
//
// Every function that empties a save folder before writing a snapshot back
// takes one, with no default, so a restore added later has to decide what it
// leaves alone rather than forget to. Only files are kept: a folder is removed
// when clearing leaves it empty, and kept when something kept is inside it.
type Keep func(location, rel string) bool

// KeepNothing keeps no file. It is only for restoring into a game that has no
// rules on this device — a backup of a game not tracked here — and never for a
// tracked game, whose excluded files a restore must leave alone.
func KeepNothing(location, rel string) bool { return false }

// KeepMatching keeps the files rules match, in every location.
func KeepMatching(rules ignore.Rules) Keep {
	if rules.Empty() {
		return KeepNothing
	}
	return func(_, rel string) bool { return rules.Match(rel) }
}

// errNoKeep refuses a restore that was given no Keep at all, before it touches
// anything: a nil rule would keep nothing, which is the one mistake this type
// exists to prevent.
var errNoKeep = errors.New("no rule for the files a restore leaves alone was given")

// ErrKeptInTheWay is a restore refused because a file it leaves alone stands
// where the snapshot needs a folder, or a folder holding such files stands
// where the snapshot has a file.
var ErrKeptInTheWay = errors.New("a file restores leave alone is in the way")

// guardKeep checks keep and applies what no rule can change: the registry
// location is never kept, because its capture file is how a restore writes the
// registry half back (RestoreRegistryCapture), and keeping it would pair the
// restored files with whatever the registry holds now.
func guardKeep(keep Keep) (Keep, error) {
	if keep == nil {
		return nil, errNoKeep
	}
	return func(location, rel string) bool {
		if location == winreg.LocationName {
			return false
		}
		return keep(location, rel)
	}, nil
}

// keepFor is the Keep a restore of game uses, from KeepFor.
func (m *Manager) keepFor(game store.Game) (Keep, error) {
	if m.KeepFor == nil {
		return nil, errors.New("the rules for what a restore leaves alone are not set up, so nothing was changed")
	}
	return guardKeep(m.KeepFor(game))
}

// keepIn is keep for one location.
func keepIn(keep Keep, location string) func(rel string) bool {
	return func(rel string) bool { return keep(location, rel) }
}

// clearDir empties dir of everything keep does not name, and reports whether
// anything is left in it. prefix is dir's path relative to its location.
//
// Links are never followed: a link or junction is an entry like a file, removed
// as itself unless kept, so clearing can never reach outside the save folder.
// A folder is descended into and removed when nothing is left in it. A folder
// that cannot be read fails the clear rather than being skipped, because
// skipping it would turn the restore into a merge.
func clearDir(dir, prefix string, keep func(rel string) bool) (left bool, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true, err
	}
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		rel := e.Name()
		if prefix != "" {
			rel = prefix + "/" + e.Name()
		}
		if e.Type().IsDir() { // the entry itself, not what a link points at
			sub, err := clearDir(full, rel, keep)
			if err != nil {
				return true, err
			}
			if sub {
				left = true
				continue
			}
			// Marked as OpenSave's own, so the watcher does not take the
			// removal for the game's (owntouch).
			markRemovedTree(full)
			if err := os.Remove(full); err != nil {
				return true, err
			}
			continue
		}
		if keep(rel) {
			left = true
			continue
		}
		markRemovedTree(full)
		if err := os.Remove(full); err != nil {
			if isSyncTemp(full) {
				left = true // open: the sync fetching into it removes it (openfiles.go)
				continue
			}
			return true, err
		}
	}
	return left, nil
}

// keptOnDisk is what a restore will leave in one location: the entries kept
// (files, links, anything that is not a real folder) and the folders that
// survive clearing because something kept is inside them. Both are keyed by
// placeKey.
type keptOnDisk struct {
	entries map[string]string // place → path relative to the location
	folders map[string]string
}

// findKept walks dir the way clearDir does, without changing anything.
func findKept(dir, location, prefix string, keep func(rel string) bool, into keptOnDisk) (left bool, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true, err
	}
	for _, e := range entries {
		rel := e.Name()
		if prefix != "" {
			rel = prefix + "/" + e.Name()
		}
		if e.Type().IsDir() {
			sub, err := findKept(filepath.Join(dir, e.Name()), location, rel, keep, into)
			if err != nil {
				return true, err
			}
			if sub {
				into.folders[placeKey(location, filepath.FromSlash(rel))] = rel
				left = true
			}
			continue
		}
		if keep(rel) {
			into.entries[placeKey(location, filepath.FromSlash(rel))] = rel
			left = true
		}
	}
	return left, nil
}

// checkKeptClashes refuses a restore that could not write the archive around
// the files it leaves alone, before anything is cleared: a kept file (or
// link) where an entry needs a folder above it, or where a folder entry goes,
// and a folder that survives clearing because it holds kept files where a file
// entry goes. targets maps each location to its folder here, "" for the main
// save; primaryIsFile says the main save is one file, which is never kept and
// needs no check.
//
// Because a kept link on an entry's way is refused here, extraction never
// writes through a link to somewhere outside the save folder.
func checkKeptClashes(zipPath string, targets map[string]string, primaryIsFile bool, keep Keep) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("%w: its archive cannot be opened: %v", ErrDamaged, err)
	}
	defer r.Close()
	entries := make([]ArchiveEntry, 0, len(r.File))
	for _, f := range r.File {
		entries = append(entries, ArchiveEntry{Name: f.Name, IsDir: f.FileInfo().IsDir()})
	}
	return keptClashes(entries, targets, primaryIsFile, keep)
}

// keptClashes is checkKeptClashes over an archive's entries.
func keptClashes(entries []ArchiveEntry, targets map[string]string, primaryIsFile bool, keep Keep) error {
	keep, err := guardKeep(keep)
	if err != nil {
		return err
	}
	// Only the locations this archive writes into are looked at.
	writes := map[string]bool{}
	for _, f := range entries {
		location, _ := entryPlace(f.Name)
		writes[location] = true
	}
	kept := keptOnDisk{entries: map[string]string{}, folders: map[string]string{}}
	for location := range writes {
		dir, ok := targets[location]
		if !ok || strings.TrimSpace(dir) == "" || (location == "" && primaryIsFile) {
			continue
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue // nothing there yet, so nothing in the way
		}
		if _, err := findKept(dir, location, "", keepIn(keep, location), kept); err != nil {
			return fmt.Errorf("read %s: %w", dir, err)
		}
	}
	if len(kept.entries) == 0 && len(kept.folders) == 0 {
		return nil
	}

	for _, f := range entries {
		location, rel := entryPlace(f.Name)
		if rel == "" {
			continue
		}
		if dir, ok := targets[location]; !ok || strings.TrimSpace(dir) == "" || (location == "" && primaryIsFile) {
			continue
		}
		isDir := f.IsDir || strings.HasSuffix(f.Name, "/")
		rel = strings.TrimSuffix(rel, "/")
		if !isDir && keep(location, rel) {
			continue // not written, so in nobody's way
		}
		clean := filepath.Clean(filepath.FromSlash(rel))
		for parent := filepath.Dir(clean); parent != "." && parent != string(filepath.Separator); parent = filepath.Dir(parent) {
			if path, ok := kept.entries[placeKey(location, parent)]; ok {
				return fmt.Errorf("%w: %s needs a folder where %s is", ErrKeptInTheWay, f.Name, path)
			}
		}
		if isDir {
			if path, ok := kept.entries[placeKey(location, clean)]; ok {
				return fmt.Errorf("%w: %s needs a folder where %s is", ErrKeptInTheWay, f.Name, path)
			}
		} else if path, ok := kept.folders[placeKey(location, clean)]; ok {
			return fmt.Errorf("%w: %s is a file, but %s is a folder holding files restores leave alone", ErrKeptInTheWay, f.Name, path)
		}
	}
	return nil
}

// entryPlace splits an archive entry into its location ("" for the main save)
// and its path there.
func entryPlace(name string) (location, rel string) {
	if root, ok := rootOfEntry(name); ok {
		return root, strings.TrimPrefix(name, RootPrefix+root+"/")
	}
	return "", name
}
