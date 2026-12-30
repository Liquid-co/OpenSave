package snapshot

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/fsx"
	"github.com/opensave/opensave/internal/owntouch"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/winreg"
)

// A save is replaced file by file. A restore and a switch of branch empty the
// folder and fill it again, and a sync puts in place what it fetched. Closed in
// between — the PC turned off, the process ended — OpenSave left a save that is
// part one version and part the other. No game wrote that. The next sync took
// it for a change made on this device: it asked which of two saves to keep, one
// of them nobody's, or passed on as deleted the files the restore had not got
// round to yet.
//
// So what is about to be put in place is recorded first (Changing). When
// OpenSave starts and finds such a record, it puts the save back as it was
// before (UndoUnfinished), from the copy it keeps anyway. The sync then runs
// again, from the beginning.

// Incoming is what a change puts in place: the files by save location ("" for
// the main one) and path, each with what it is to hold — its SHA-256, or its
// checksum and size as an archive lists them. A folder ends in a slash.
type Incoming map[string]map[string]string

// Changing records that a game's save is about to be replaced: with target, the
// ID of a snapshot, or "" for a sync, which brings the files in incoming.
// safety is the ID of the snapshot kept of the save as it is, or "" when there
// is no save. Called with the save held (WriteGate), just before the first file
// is touched.
//
// done is called when it is over, whichever way that went.
func (m *Manager) Changing(gameID, safety, target string, incoming Incoming) (c store.UnfinishedChange, done func()) {
	said, err := json.Marshal(incoming)
	if err == nil {
		var game store.Game
		if game, err = m.Store.GetGame(gameID); err == nil {
			c = store.UnfinishedChange{GameID: gameID, StartedAt: time.Now().UnixNano(), SafetyID: safety,
				TargetID: target, Branch: game.ActiveBranch, Incoming: string(said)}
			err = m.Store.BeginChange(c)
		}
	}
	if err != nil {
		// The change is no worse for it, unless OpenSave is closed half-way.
		m.warn(err.Error())
		return c, func() {}
	}
	return c, func() {
		if err := m.Store.EndChange(c); err != nil {
			m.warn(err.Error())
		}
	}
}

func (m *Manager) warn(msg string) {
	if m.Log != nil {
		m.Log("warn", msg)
	}
}

// Undone is a save put back as it was before a change that was cut short.
type Undone struct {
	Game  store.Game
	Files int // put back, or removed again
}

// UndoUnfinished puts back every save that OpenSave was replacing when it was
// closed. Called once, before anything is watched, synced or served. Each is
// tried once: later on, the save has moved on.
func (m *Manager) UndoUnfinished() []Undone {
	unfinished, err := m.Store.UnfinishedChanges()
	if err != nil {
		m.warn(err.Error())
		return nil
	}
	var out []Undone
	for _, c := range unfinished {
		undone, err := m.Undo(c)
		if err != nil {
			m.warn(fmt.Sprintf("the save of %s was being replaced when OpenSave was closed, and could not be put back: %v", c.GameID, err))
		}
		if err := m.Store.EndChange(c); err != nil {
			m.warn(err.Error())
		}
		if undone.Files > 0 {
			out = append(out, undone)
		}
	}
	return out
}

// Undo puts a game's save back as it was before a change that was cut short.
//
// Only OpenSave's own doing is undone. Every file still has to be as it was
// before, or as the change was to leave it, or partly written. With any other
// one there, somebody has used the save since, and what is there stays. Then
// only files that are missing are put in place: the change had removed them,
// and nobody else asked for that.
func (m *Manager) Undo(c store.UnfinishedChange) (Undone, error) {
	defer m.writing(c.GameID)()
	if m.PlaceGate != nil {
		defer m.PlaceGate(c.GameID)()
	}
	game, err := m.Store.GetGame(c.GameID)
	if err != nil {
		return Undone{}, err
	}
	undone := Undone{Game: game}
	keep, err := m.keepFor(game)
	if err != nil {
		return undone, err
	}
	roots, err := m.Store.GameRootPaths(c.GameID)
	if err != nil {
		return undone, err
	}
	said := Incoming{}
	if err := json.Unmarshal([]byte(c.Incoming), &said); err != nil {
		return undone, err
	}
	u := undoing{targets: restoreTargets(game.SavePath, roots), keep: keep}
	// A main save that is one file is gone while it is being replaced.
	u.oneFile = len(filepath.Ext(game.SavePath)) > 1
	if info, err := os.Stat(game.SavePath); err == nil {
		u.oneFile = !info.IsDir()
	} else if _, err := os.Stat(filepath.Dir(game.SavePath)); err != nil || !u.oneFile {
		return undone, fmt.Errorf("%s is not there", game.SavePath)
	}
	for name, dir := range u.targets {
		info, err := os.Stat(dir)
		if delta.DangerousSyncRoot(dir) != "" || name != "" && (err != nil || !info.IsDir()) {
			delete(u.targets, name)
		}
	}
	defer func() {
		for _, dir := range u.targets {
			delta.InvalidateRoot(dir)
		}
	}()

	before, done, err := u.archive(m.Store, c.SafetyID)
	if err != nil {
		return undone, fmt.Errorf("the copy kept of it cannot be read: %w", err)
	}
	defer done()
	// Without the snapshot that was being put in place, a file it was in the
	// middle of is taken for somebody's own.
	after, done, err := u.archive(m.Store, c.TargetID)
	if err != nil {
		after = savedFiles{}
	} else {
		defer done()
	}
	incoming := map[string]string{}
	made := map[string]bool{} // the folders the change may have made
	for location, files := range said {
		for rel, mark := range files {
			if key := u.place(location, strings.TrimSuffix(rel, "/")); strings.HasSuffix(rel, "/") {
				made[key] = true
			} else {
				incoming[key] = mark
			}
			for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
				made[u.place(location, dir)] = true
			}
		}
	}
	now, err := u.onDisk()
	if err != nil {
		return undone, err
	}

	var remove []string
	var write []extractJob
	others, brought, whole := 0, 0, 0
	for key, file := range now {
		is, err := marksOf(file)
		if err != nil {
			return undone, err
		}
		was, had := before.files[key]
		mark, coming := incoming[key]
		if coming && is[mark] {
			whole++
		}
		switch {
		case had && is[archiveMark(was.f)]:
			continue
		case coming && is[mark]:
			brought++
		case had && partOf(file, was.f), coming && partOf(file, after.files[key].f):
		default:
			others++
			continue
		}
		if had {
			write = append(write, was)
		} else {
			remove = append(remove, file)
		}
	}
	// A snapshot that is there whole, and nothing else: the change was finished,
	// and only saying so was not.
	if c.TargetID != "" && whole > 0 && whole == len(incoming) && whole == len(now) {
		return undone, nil
	}
	from := before
	if others > 0 {
		remove, write = nil, nil
		// Used since, as the version that was being put in place if any of it
		// had arrived: that one's files are what is missing.
		if c.TargetID != "" && brought > 0 || game.ActiveBranch != c.Branch {
			from = after
		}
	}
	for key, was := range from.files {
		if _, there := now[key]; !there {
			write = append(write, was)
		}
	}
	undone.Files = len(remove) + len(write)

	for _, file := range remove {
		_ = os.Chmod(file, 0o666)
		owntouch.MarkRemoved(file)
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			return undone, err
		}
	}
	if others == 0 {
		for location, dir := range u.targets {
			if location != "" || !u.oneFile {
				removeEmptied(dir, "", func(rel string) bool {
					key := u.place(location, rel)
					return made[key] && !before.dirs[key]
				})
			}
		}
		write = append(write, before.folders...)
	}
	for _, j := range write {
		if dest, err := entryDest(j.f.Name, j.destDir, j.rel); err == nil && !j.f.FileInfo().IsDir() {
			_ = os.Chmod(dest, 0o666) // written over in place, which a read-only one refuses
		}
	}
	if err := extractAll(write, game.SavePath, nil); err != nil {
		return undone, err
	}
	if others == 0 && game.ActiveBranch != c.Branch {
		if err := m.Store.SwitchActiveBranch(c.GameID, c.Branch); err != nil {
			return undone, err
		}
	}
	if dir := u.targets[winreg.LocationName]; dir != "" && c.TargetID != "" {
		for _, w := range RestoreRegistryCapture(game.Name, dir) { // as Restore
			m.warn(w)
		}
	}
	return undone, nil
}

// undoing is where the files of a save go, for Undo.
type undoing struct {
	targets map[string]string // folder by save location, "" for the main save
	oneFile bool              // the main save is one file
	keep    Keep
}

// place names a file or folder of a save, however its name is spelt. A main
// save that is one file has one place, whatever it is called.
func (u undoing) place(location, rel string) string {
	if location == "" && u.oneFile {
		return placeKey("", "")
	}
	return placeKey(location, filepath.FromSlash(delta.NormalizeRelPath(rel)))
}

// savedFiles is what a snapshot has for the places of a save.
type savedFiles struct {
	files   map[string]extractJob
	dirs    map[string]bool
	folders []extractJob
}

// archive reads what a snapshot has. "" is no snapshot, and has nothing.
func (u undoing) archive(s *store.Store, snapshotID string) (out savedFiles, done func(), err error) {
	out = savedFiles{files: map[string]extractJob{}, dirs: map[string]bool{}}
	if snapshotID == "" {
		return out, func() {}, nil
	}
	snap, err := s.GetSnapshot(snapshotID)
	if err != nil {
		return out, nil, err
	}
	file, closeArchive, err := OpenArchive(snap.ZipPath)
	if err != nil {
		return out, nil, err
	}
	r, err := zip.OpenReader(file)
	if err != nil {
		closeArchive()
		return out, nil, err
	}
	for _, f := range r.File {
		location, rel := entryPlace(f.Name)
		dir, ok := u.targets[location]
		if !ok {
			continue
		}
		if location == "" && u.oneFile {
			dir, rel = filepath.Dir(dir), filepath.Base(dir)
		}
		job := extractJob{f: f, destDir: dir, rel: rel}
		if f.FileInfo().IsDir() {
			if rel = strings.TrimSuffix(rel, "/"); rel != "" {
				out.dirs[u.place(location, rel)] = true
				out.folders = append(out.folders, job)
			}
			continue
		}
		if (location != "" || !u.oneFile) && u.keep(location, rel) {
			continue
		}
		out.files[u.place(location, rel)] = job
		for in := path.Dir(rel); in != "."; in = path.Dir(in) {
			out.dirs[u.place(location, in)] = true
		}
	}
	return out, func() { r.Close(); closeArchive() }, nil
}

// onDisk is every file of the save as it is now, by its place.
func (u undoing) onDisk() (map[string]string, error) {
	now := map[string]string{}
	for location, root := range u.targets {
		if location == "" && u.oneFile {
			if _, err := os.Stat(root); err == nil {
				now[u.place("", "")] = root
			}
			continue
		}
		root = delta.RealRoot(root)
		err := filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() || isSyncTemp(file) {
				return err
			}
			rel, err := filepath.Rel(root, file)
			if err != nil {
				return err
			}
			if rel = filepath.ToSlash(rel); !u.keep(location, rel) {
				now[u.place(location, rel)] = file
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return now, nil
}

// removeEmptied removes the folders in dir that made names and that hold
// nothing, the deepest first.
func removeEmptied(dir, rel string, made func(rel string) bool) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() {
			removeEmptied(filepath.Join(dir, e.Name()), strings.TrimPrefix(rel+"/"+e.Name(), "/"), made)
		}
	}
	if rel == "" || !made(rel) {
		return
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
		owntouch.MarkRemoved(dir)
		_ = os.Remove(dir)
	}
}

// IncomingOf is what putting a snapshot's archive in place brings, as Changing
// is told.
func IncomingOf(zipPath string) (Incoming, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := Incoming{}
	for _, f := range r.File {
		location, rel := entryPlace(f.Name)
		if rel == "" {
			continue
		}
		if out[location] == nil {
			out[location] = map[string]string{}
		}
		if f.FileInfo().IsDir() {
			out[location][strings.TrimSuffix(rel, "/")+"/"] = ""
			continue
		}
		out[location][rel] = archiveMark(f)
	}
	return out, nil
}

// archiveMark is what a file of an archive holds, as the archive lists it.
func archiveMark(f *zip.File) string {
	return fmt.Sprintf("%08x:%d", f.CRC32, f.UncompressedSize64)
}

// marksOf is what a file holds, both ways Incoming can say it.
func marksOf(file string) (map[string]bool, error) {
	f, err := fsx.OpenShared(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	whole, sum := sha256.New(), crc32.NewIEEE()
	n, err := io.Copy(io.MultiWriter(whole, sum), f)
	if err != nil {
		return nil, err
	}
	return map[string]bool{
		hex.EncodeToString(whole.Sum(nil)):          true,
		fmt.Sprintf("%08x:%d", sum.Sum32(), n): true,
	}, nil
}

// partOf reports whether a file is one that OpenSave was in the middle of
// writing out of an archive: the beginning of it, with nothing after that but
// the zeros a file system leaves where the rest never got to the disk.
func partOf(file string, of *zip.File) bool {
	if of == nil {
		return false
	}
	have, err := fsx.OpenShared(file)
	if err != nil {
		return false
	}
	defer have.Close()
	if info, err := have.Stat(); err != nil || info.Size() > int64(of.UncompressedSize64) {
		return false
	}
	want, err := of.Open()
	if err != nil {
		return false
	}
	defer want.Close()
	a, b := make([]byte, 64<<10), make([]byte, 64<<10)
	for zeros := false; ; {
		n, err := io.ReadFull(have, a)
		if _, wantErr := io.ReadFull(want, b[:n]); wantErr != nil && n > 0 {
			return false
		}
		if !zeros {
			same := 0
			for same < n && a[same] == b[same] {
				same++
			}
			zeros = same < n && len(bytes.Trim(a[same:n], "\x00")) == 0
			if same < n && !zeros {
				return false
			}
		} else if len(bytes.Trim(a[:n], "\x00")) > 0 {
			return false
		}
		if err != nil {
			return err == io.EOF || err == io.ErrUnexpectedEOF
		}
	}
}
