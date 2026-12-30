package api

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/go-chi/chi/v5"
	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// handleSnapshotFiles lists the entries inside a snapshot ZIP (for the
// granular-restore browser in the UI).
func (s *Server) handleSnapshotFiles(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	snapshotID := chi.URLParam(r, "snapshotId")

	snap, err := s.Daemon.Store.GetSnapshot(snapshotID)
	if err != nil || snap.GameID != gameID {
		writeError(w, http.StatusNotFound, "snapshot not found")
		return
	}

	entries, err := snapshot.ArchiveEntries(snap.ZipPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("open snapshot zip: %v", err))
		return
	}

	type fileEntry struct {
		Path  string `json:"path"`
		Size  int64  `json:"size"`
		IsDir bool   `json:"isDir"`
	}
	files := []fileEntry{}
	for _, f := range entries {
		files = append(files, fileEntry{
			Path:  f.Name,
			Size:  int64(f.Size),
			IsDir: f.IsDir,
		})
	}
	writeJSON(w, http.StatusOK, files)
}

// handleRestoreFile restores a single file out of a snapshot into the live
// save location, taking a safety snapshot first.
func (s *Server) handleRestoreFile(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	snapshotID := chi.URLParam(r, "snapshotId")

	var body struct {
		RelPath string `json:"relPath"`
	}
	if err := readJSON(r, &body); err != nil || body.RelPath == "" {
		writeError(w, http.StatusBadRequest, "relPath is required")
		return
	}

	game, err := s.Daemon.Store.GetGame(gameID)
	if err != nil {
		writeError(w, notFoundToStatus(err), err.Error())
		return
	}
	snap, err := s.Daemon.Store.GetSnapshot(snapshotID)
	if err != nil || snap.GameID != gameID {
		writeError(w, http.StatusNotFound, "snapshot not found")
		return
	}
	// Which of the game's save locations the file belongs to. A path under
	// the archive's location prefix is NOT a file in the save folder, and
	// restoring it there would put a config file among the saves — the exact
	// misplacement the prefix exists to prevent. It goes to that location's
	// own folder, or nowhere.
	target := game.SavePath
	if rootName, isRoot := snapshot.RootOfArchiveEntry(body.RelPath); isRoot {
		paths, rootsErr := s.Daemon.Store.GameRootPaths(gameID)
		if rootsErr != nil {
			writeError(w, http.StatusInternalServerError, rootsErr.Error())
			return
		}
		path, ok := paths[rootName]
		if !ok {
			writeError(w, http.StatusBadRequest,
				"That file belongs to the "+strconv.Quote(rootName)+" save location, which this device has no folder for.")
			return
		}
		target = path
	}
	if !delta.IsSafePath(target, snapshot.ArchiveEntryRelPath(body.RelPath)) {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}

	// Nobody reads the save between the file going and the other one coming.
	defer s.Daemon.P2P.Sync.Writing(gameID)()
	defer s.Daemon.P2P.Sync.Placing(gameID)()

	// The archive before the safety snapshot, whose pruning could take it.
	archive, done, err := snapshot.OpenArchive(snap.ZipPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("open snapshot zip: %v", err))
		return
	}
	defer done()

	safetyComment := fmt.Sprintf("Safety snapshot before restoring file %q from %s", body.RelPath, snapshotID)
	if _, err := s.Daemon.Snapshots.CreateBeforeReplacing(gameID, safetyComment); err != nil {
		if !errors.Is(err, snapshot.ErrUnreadable) { // as Restore
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("the save as it is now could not be kept first, so nothing was changed: %v", err))
			return
		}
		s.Daemon.Log.Log("warn", "safety snapshot before file restore failed: "+err.Error())
	}

	if err := extractSingleFile(archive, body.RelPath, snapshot.ArchiveEntryRelPath(body.RelPath), target); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// extractSingleFile pulls one entry from a snapshot ZIP into the save
// location (savePath may be a directory root or, for single-file saves,
// the file itself).
// entryName is the path inside the archive; destRel is where it goes
// relative to savePath. They differ for a file belonging to an extra save
// location: the archive stores it under a prefix, and it must land in that
// location's folder without the prefix coming along.
func extractSingleFile(zipPath, entryName, destRel, savePath string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open snapshot zip: %w", err)
	}
	defer zr.Close()

	want := strings.ReplaceAll(entryName, "\\", "/")
	for _, f := range zr.File {
		if strings.ReplaceAll(f.Name, "\\", "/") != want {
			continue
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		defer src.Close()

		// The entry name decides where this is written, and a snapshot archive
		// is not always this machine's own — it can arrive from a peer or
		// inside an imported backup. An entry called "../x" wrote outside the
		// save folder entirely.
		//
		// The same check the whole-archive path has always made; this one
		// joined the name straight on. Matching an entry in the archive is not
		// protection when the archive is what an attacker controls.
		//
		// Written at destRel, not at the entry's own name: for a file of an
		// extra save location the name carries the location prefix, and joined
		// on whole it put the file in "<location>/.opensave-locations/<name>/",
		// where nothing reads it, while reporting the restore a success.
		clean := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(destRel, "\\", "/")))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || filepath.IsAbs(clean) {
			return fmt.Errorf("file %q in this snapshot points outside the save folder", entryName)
		}
		destPath := filepath.Join(savePath, clean)
		if info, statErr := os.Stat(savePath); statErr == nil && !info.IsDir() {
			destPath = savePath // single-file save mode
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0o777); err != nil {
			return err
		}
		_ = os.Chmod(destPath, 0o666)
		dst, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o666)
		if err != nil {
			return err
		}
		defer dst.Close()
		_, err = io.Copy(dst, src)
		return err
	}
	return fmt.Errorf("file %q not found in snapshot", entryName)
}

// ── .sscb format v2 ──────────────────────────────────────────────────
//
// A v2 export is still a Brotli-compressed ZIP, but instead of the whole
// snapshot library it carries the LIVE save of each selected game
// (captured at export time) plus a manifest that records where each save
// belongs — both the absolute path and a machine-portable tokenized form
// (%USERPROFILE%/…, $HOME/…) so a different user account or PC can
// restore to the right place. v1 archives (bare gameId__branch__snapId
// entries, no manifest) still import through the legacy path below.

const backupManifestName = "manifest.json"

type backupManifest struct {
	Version    int                  `json:"version"`
	ExportedAt string               `json:"exportedAt"`
	OS         string               `json:"os"`
	Games      []backupManifestGame `json:"games"`
}

type backupManifestGame struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	AppID        string `json:"appId,omitempty"`
	Tracked      bool   `json:"tracked"`
	SavePath     string `json:"savePath"`
	PortablePath string `json:"portablePath"`
	// SaveKind is "dir" or "file" — whether the save path is a folder or a
	// single file. Recorded because the archive alone cannot say: a folder
	// holding exactly one save (which is most of them) produces the same
	// single-entry zip as a save that IS one file, and restoring onto a
	// machine where the target does not exist yet has to choose between
	// creating the folder and writing the file where the folder should be.
	// Guessing put the save one directory too high. Empty means an archive
	// written before this was recorded; those still fall back to the guess.
	SaveKind string `json:"saveKind,omitempty"`
	// Locations names the game's extra save folders, if it has any. Only the
	// names travel: a folder called "config" means the same thing on the
	// machine this is restored onto, while the path it lives at does not.
	// Restoring names any location the target machine has no folder for
	// rather than putting its files somewhere arbitrary.
	Locations []string `json:"locations,omitempty"`
}

// skippedGame reports one game an export/import couldn't include and why.
type skippedGame struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Error string `json:"error"`
}

// handleBackupExport writes an .sscb at the requested path. With a games
// selection it exports those games' live saves (v2); without one it
// falls back to the legacy whole-snapshot-library export.
func (s *Server) handleBackupExport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TargetPath string `json:"targetPath"`
		Games      []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			AppID    string `json:"appId"`
			SavePath string `json:"savePath"`
		} `json:"games"`
	}
	if err := readJSON(r, &body); err != nil || body.TargetPath == "" {
		writeError(w, http.StatusBadRequest, "targetPath is required")
		return
	}

	outPath := body.TargetPath
	if !strings.HasSuffix(strings.ToLower(outPath), ".sscb") {
		outPath += ".sscb"
	}

	if len(body.Games) == 0 {
		var count int
		err := writeBackupFile(outPath, func(zw *zip.Writer) (err error) {
			count, err = s.exportAllSnapshots(zw)
			return err
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.Daemon.Log.Log("success", fmt.Sprintf("exported %d snapshot(s) to %s", count, outPath))
		writeJSON(w, http.StatusOK, map[string]any{"path": outPath, "snapshotCount": count})
		return
	}

	// Resolve the selection: tracked games come from the store (its data
	// is authoritative); untracked ones (auto-scan discoveries) use the
	// caller-provided name/path after validation.
	var games []backupManifestGame
	var skipped []skippedGame
	seenID := map[string]bool{}
	seenPath := map[string]bool{}
	for _, req := range body.Games {
		if req.ID == "" || seenID[req.ID] {
			continue
		}
		seenID[req.ID] = true

		entry := backupManifestGame{ID: req.ID, Name: req.Name, AppID: req.AppID}
		if g, err := s.Daemon.Store.GetGame(req.ID); err == nil {
			entry.Name, entry.AppID, entry.SavePath, entry.Tracked = g.Name, g.AppID, g.SavePath, true
		} else {
			abs, err := s.Daemon.CheckRestoreTarget(req.SavePath)
			if err != nil {
				skipped = append(skipped, skippedGame{req.ID, req.Name, err.Error()})
				continue
			}
			if _, err := os.Stat(abs); err != nil {
				skipped = append(skipped, skippedGame{req.ID, req.Name, "save path does not exist: " + abs})
				continue
			}
			if entry.Name == "" {
				entry.Name = req.ID
			}
			entry.SavePath = abs
		}
		norm := strings.ToLower(filepath.Clean(entry.SavePath))
		if seenPath[norm] {
			continue
		}
		seenPath[norm] = true
		entry.PortablePath = tokenizeSavePath(entry.SavePath)
		entry.SaveKind = "dir"
		if info, statErr := os.Stat(entry.SavePath); statErr == nil && !info.IsDir() {
			entry.SaveKind = "file"
		}
		// Name the extra locations so a restore can say which ones it could
		// not place, rather than silently dropping them. Names only — where
		// each one lives is this machine's business, not the archive's.
		if roots, rootsErr := s.Daemon.Store.ListGameRoots(entry.ID); rootsErr == nil {
			for _, root := range roots {
				entry.Locations = append(entry.Locations, root.Name)
			}
		}
		games = append(games, entry)
	}

	var exported []backupManifestGame
	var exportSkipped []skippedGame
	var fromSnapshot []fromSnapshotGame
	err := writeBackupFile(outPath, func(zw *zip.Writer) (err error) {
		exported, exportSkipped, fromSnapshot, err = s.exportSelectedSaves(zw, games)
		return err
	})
	skipped = append(skipped, exportSkipped...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Daemon.Log.Log("success", fmt.Sprintf("exported the saves of %d game(s) to %s (%d skipped)", len(exported), outPath, len(skipped)))
	if len(exported) > 0 {
		if err := s.Daemon.Store.NoteBackupFileMade(time.Now().UnixMilli(), len(exported)); err != nil {
			s.Daemon.Log.Log("warn", err.Error())
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path": outPath, "exported": len(exported), "skipped": skipped, "fromSnapshot": fromSnapshot,
	})
}

// handleLastBackupFile says when this device last made a backup file:
// {"madeMs": 0} when it never has.
func (s *Server) handleLastBackupFile(w http.ResponseWriter, r *http.Request) {
	b, _, err := s.Daemon.Store.LastBackupFile()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// writeBackupFile makes the .sscb at path of what add puts in it: a ZIP
// compressed with Brotli.
//
// It is written beside path and takes its place once all of it is there. On a
// disk that filled up, the backup was left cut short where the one before it
// had been, and mostly said to be made: nearly all of it is written as it is
// closed, and that error was dropped.
func writeBackupFile(path string, add func(zw *zip.Writer) error) error {
	part := path + ".part"
	out, err := os.Create(part)
	if err != nil {
		return fmt.Errorf("create export file: %w", err)
	}
	defer os.Remove(part) // no-op once renamed
	bw := brotli.NewWriterLevel(out, 9)
	zw := zip.NewWriter(bw)
	err = add(zw)
	for _, c := range []io.Closer{zw, bw, out} {
		if closeErr := c.Close(); err == nil {
			err = closeErr
		}
	}
	if err != nil {
		return err
	}
	return os.Rename(part, path)
}

// fromSnapshotGame is a game exported from its newest snapshot, because its
// save folder was empty or missing.
type fromSnapshotGame struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Snapshot string `json:"snapshot"` // its time
}

// copySnapshotArchive writes a snapshot's archive, whole, to dest.
func copySnapshotArchive(snap store.Snapshot, dest string) error {
	archive, done, err := snapshot.OpenArchive(snap.ZipPath)
	if err != nil {
		return err
	}
	defer done()
	return copyFile(archive, dest)
}

// exportSelectedSaves zips each game's live save into the v2 archive:
// saves/<gameID>.zip entries plus the manifest.
func (s *Server) exportSelectedSaves(zw *zip.Writer, games []backupManifestGame) (exported []backupManifestGame, skipped []skippedGame, fromSnapshot []fromSnapshotGame, err error) {
	for i, g := range games {
		s.Hub.Broadcast("backup-progress", map[string]any{
			"op": "export", "done": i, "total": len(games), "current": g.Name,
		})
		tmp, tmpErr := os.CreateTemp("", "opensave-export-*.zip")
		if tmpErr != nil {
			return exported, skipped, fromSnapshot, tmpErr
		}
		tmpPath := tmp.Name()
		tmp.Close()

		gameRoots, rootsErr := s.Daemon.Store.GameRootPaths(g.ID)
		if rootsErr != nil {
			gameRoots = nil
		}
		skippedFiles, zipErr := snapshot.ZipRoots(g.SavePath, gameRoots, tmpPath)
		// A tracked game whose folder is gone, or holds nothing, still has its
		// save in its snapshots: that goes in, rather than skipping the game or
		// writing an empty save — which "overwrite" would then restore over
		// another device's save.
		if n, _ := snapshot.ArchiveFileCount(tmpPath); g.Tracked && (zipErr != nil || n == 0) {
			if snap, ok := s.Daemon.NewestSnapshotWithFiles(g.ID); ok {
				if err := copySnapshotArchive(snap, tmpPath); err == nil {
					zipErr, skippedFiles = nil, nil
					fromSnapshot = append(fromSnapshot, fromSnapshotGame{g.ID, g.Name, snap.Timestamp})
					s.Daemon.Log.Log("info", fmt.Sprintf("the save folder of %q is empty or missing — exported its snapshot of %s instead", g.Name, snap.Timestamp))
				}
			}
		}
		if zipErr != nil {
			os.Remove(tmpPath)
			skipped = append(skipped, skippedGame{g.ID, g.Name, zipErr.Error()})
			continue
		}
		if len(skippedFiles) > 0 {
			s.Daemon.Log.Log("warn", fmt.Sprintf("export of %q skipped %d unreadable file(s)", g.Name, len(skippedFiles)))
		}

		entry, entryErr := zw.CreateHeader(&zip.FileHeader{Name: "saves/" + g.ID + ".zip", Method: zip.Store})
		if entryErr == nil {
			var src *os.File
			if src, entryErr = os.Open(tmpPath); entryErr == nil {
				_, entryErr = io.Copy(entry, src)
				src.Close()
			}
		}
		os.Remove(tmpPath)
		if entryErr != nil {
			return exported, skipped, fromSnapshot, entryErr
		}
		exported = append(exported, g)
	}

	defer s.Hub.Broadcast("backup-progress", map[string]any{"op": "export", "complete": true})

	manifest := backupManifest{
		Version:    2,
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
		OS:         runtime.GOOS,
		Games:      exported,
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return exported, skipped, fromSnapshot, err
	}
	mEntry, err := zw.CreateHeader(&zip.FileHeader{Name: backupManifestName, Method: zip.Deflate})
	if err != nil {
		return exported, skipped, fromSnapshot, err
	}
	if _, err := mEntry.Write(raw); err != nil {
		return exported, skipped, fromSnapshot, err
	}
	return exported, skipped, fromSnapshot, nil
}

// exportAllSnapshots writes one entry per snapshot zip, named
// gameId__branch__snapId.zip, mirroring the cloud naming scheme.
func (s *Server) exportAllSnapshots(zw *zip.Writer) (int, error) {
	games, err := s.Daemon.Store.ListGames()
	if err != nil {
		return 0, err
	}

	count := 0
	for _, game := range games {
		branches, err := s.Daemon.Store.ListBranches(game.ID)
		if err != nil {
			return count, err
		}
		for _, branch := range branches {
			snaps, err := s.Daemon.Store.ListSnapshots(game.ID, branch)
			if err != nil {
				return count, err
			}
			for _, snap := range snaps {
				archive, done, err := snapshot.OpenArchive(snap.ZipPath)
				if err != nil {
					s.Daemon.Log.Log("warn", fmt.Sprintf("skipping snapshot %s: %v", snap.ZipPath, err))
					continue
				}
				src, err := os.Open(archive)
				if err != nil {
					done()
					s.Daemon.Log.Log("warn", fmt.Sprintf("skipping missing snapshot zip %s", snap.ZipPath))
					continue
				}
				entryName := fmt.Sprintf("%s__%s__%s.zip", game.ID, branch, snap.ID)
				entry, err := zw.CreateHeader(&zip.FileHeader{Name: entryName, Method: zip.Store})
				if err == nil {
					_, err = io.Copy(entry, src)
				}
				src.Close()
				done()
				if err != nil {
					return count, err
				}
				count++
			}
		}
	}
	return count, nil
}

// handleBackupRestore imports an .sscb export. v2 archives (with a
// manifest) support two modes:
//
//   - "snapshots" (default): each game's exported save is added to its
//     snapshot history — live save files are never touched. Games not
//     tracked on this machine are reported and skipped.
//   - "overwrite": every game's exported save is restored onto disk.
//     Tracked games restore to their locally tracked path with a safety
//     snapshot first; untracked games restore to the manifest's path
//     (adapted to this machine) with any existing content zipped to a
//     safety backup first. Nothing is ever overwritten without a copy.
//
// Legacy v1 archives keep their original snapshot-library import.
func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SourcePath string `json:"sourcePath"`
		Mode       string `json:"mode"`
	}
	if err := readJSON(r, &body); err != nil || body.SourcePath == "" {
		writeError(w, http.StatusBadRequest, "sourcePath is required")
		return
	}
	mode := body.Mode
	if mode == "" {
		mode = "snapshots"
	}
	if mode != "snapshots" && mode != "overwrite" {
		writeError(w, http.StatusBadRequest, `mode must be "snapshots" or "overwrite"`)
		return
	}

	tmpZip, cleanup, err := decompressBackup(body.SourcePath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer cleanup()

	zr, err := zip.OpenReader(tmpZip)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("read backup archive (corrupt or not an .sscb file?): %v", err))
		return
	}
	defer zr.Close()

	manifest := readBackupManifest(&zr.Reader)
	if manifest == nil {
		// v1 archive: snapshot-library import, mode does not apply.
		imported, skipped, err := s.importLegacyBackup(&zr.Reader)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.BroadcastGamesUpdate()
		writeJSON(w, http.StatusOK, map[string]any{"imported": imported, "skipped": skipped, "legacy": true})
		return
	}

	results := s.importBackupV2(&zr.Reader, manifest, mode)
	restored, snapshotted, skipped := 0, 0, 0
	for _, res := range results {
		switch res.Action {
		case "restored":
			restored++
		case "snapshot":
			snapshotted++
		default:
			skipped++
		}
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]any{
		"mode": mode, "restored": restored, "snapshots": snapshotted,
		"skipped": skipped, "results": results,
	})
}

// decompressBackup expands the Brotli stream to a temp file (zip.Reader
// needs to seek). The returned cleanup removes the temp file.
func decompressBackup(sourcePath string) (string, func(), error) {
	src, err := os.Open(sourcePath)
	if err != nil {
		return "", nil, fmt.Errorf("open backup file: %w", err)
	}
	defer src.Close()

	tmp, err := os.CreateTemp("", "opensave-import-*.zip")
	if err != nil {
		return "", nil, err
	}
	tmpPath := tmp.Name()
	if _, err := io.Copy(tmp, brotli.NewReader(src)); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return "", nil, fmt.Errorf("decompress backup: %w", err)
	}
	tmp.Close()
	return tmpPath, func() { os.Remove(tmpPath) }, nil
}

// readBackupManifest returns the parsed v2 manifest, or nil for v1 files.
func readBackupManifest(zr *zip.Reader) *backupManifest {
	for _, f := range zr.File {
		if f.Name != backupManifestName {
			continue
		}
		src, err := f.Open()
		if err != nil {
			return nil
		}
		defer src.Close()
		var m backupManifest
		if err := json.NewDecoder(src).Decode(&m); err != nil || m.Version < 2 {
			return nil
		}
		return &m
	}
	return nil
}

// importResult is one game's outcome, mirrored into the activity log.
type importResult struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Tracked bool   `json:"tracked"`
	Action  string `json:"action"` // restored | snapshot | skipped
	Path    string `json:"path,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) importBackupV2(zr *zip.Reader, manifest *backupManifest, mode string) []importResult {
	saves := map[string]*zip.File{}
	for _, f := range zr.File {
		if id, ok := strings.CutPrefix(f.Name, "saves/"); ok && strings.HasSuffix(id, ".zip") {
			saves[strings.TrimSuffix(id, ".zip")] = f
		}
	}

	settings, err := s.Daemon.Store.GetSettings()
	if err != nil {
		return []importResult{{Action: "skipped", Error: err.Error()}}
	}

	defer s.Hub.Broadcast("backup-progress", map[string]any{"op": "import", "complete": true})

	var results []importResult
	baseMs := time.Now().UnixMilli()
	for i, g := range manifest.Games {
		s.Hub.Broadcast("backup-progress", map[string]any{
			"op": "import", "done": i, "total": len(manifest.Games), "current": g.Name,
		})
		res := importResult{ID: g.ID, Name: g.Name}
		// The game this device knows it as: itself, or the game it was linked
		// into since the backup was made (a link keeps the merged-away id as
		// an alias). Going by the id alone skipped it as untracked, or — with
		// "overwrite" — tracked it all over again beside the linked game.
		local, localErr := s.gameForImport(g.ID)
		res.Tracked = localErr == nil
		gameID := g.ID
		if res.Tracked {
			gameID = local.ID
		}
		entry, ok := saves[g.ID]
		if !ok {
			res.Action, res.Error = "skipped", "save data missing from backup file"
			results = append(results, s.logImportResult(res))
			continue
		}

		// Record the archive's extra save locations by name, before the
		// tracked/untracked paths diverge. A game already tracked here takes a
		// different branch entirely and returns from it, so doing this on one
		// side only means the locations are learned for games arriving fresh
		// and silently lost for games the user already has — the more common
		// case, and the one where the files matter most.
		//
		// Names only, with no path: the app can then ask where each one lives
		// here rather than the files quietly going nowhere.
		for _, name := range g.Locations {
			if err := s.Daemon.Store.NoteGameRoot(gameID, name); err != nil {
				s.Daemon.Log.Log("warn", fmt.Sprintf(
					"backup import: could not record the %q save location of %q: %v", name, g.Name, err))
			}
		}

		// Stage the inner save zip on disk.
		tmp, err := os.CreateTemp("", "opensave-import-save-*.zip")
		if err != nil {
			res.Action, res.Error = "skipped", err.Error()
			results = append(results, s.logImportResult(res))
			continue
		}
		tmpPath := tmp.Name()
		tmp.Close()
		if err := extractZipEntryToFile(entry, tmpPath); err != nil {
			os.Remove(tmpPath)
			res.Action, res.Error = "skipped", err.Error()
			results = append(results, s.logImportResult(res))
			continue
		}

		if res.Tracked {
			// The imported state always lands in snapshot history first;
			// overwrite mode then restores that snapshot through the
			// standard path (which takes its own pre-restore safety
			// snapshot of the current save).
			branch := local.ActiveBranch
			if branch == "" {
				branch = "main"
			}
			//
			// Under an id the snapshot manager picks, never one computed
			// here: snap_<now> could already belong to a snapshot taken moments
			// before, and the import then recorded nothing while its archive
			// replaced that snapshot's own (GitHub #89).
			destDir := filepath.Join(settings.BackupsDir, gameID, branch)
			var snap store.Snapshot
			err := os.MkdirAll(destDir, 0o777)
			if err == nil {
				staging := filepath.Join(destDir, fmt.Sprintf(".import-%d-%d.tmp", baseMs, i))
				if err = copyFile(tmpPath, staging); err == nil {
					snap, err = s.Daemon.ImportArchive(gameID, branch, destDir, staging)
				}
				os.Remove(staging) // a no-op once it has been moved into place
			}
			if err == nil && mode == "overwrite" {
				// A backup file may come from another device: this one's
				// excluded files stay its own, as in every restore
				// (snapshot.Keep).
				if _, err = s.Daemon.Snapshots.Restore(gameID, snap.ID); err == nil {
					s.Daemon.SyncSoon(gameID)
				}
				res.Path = local.SavePath
				res.Action = "restored"
			} else if err == nil {
				res.Path = local.SavePath
				res.Action = "snapshot"
			}
			if err != nil {
				res.Action, res.Error = "skipped", err.Error()
			}
			os.Remove(tmpPath)
			results = append(results, s.logImportResult(res))
			continue
		}

		// Not tracked here.
		if mode == "snapshots" {
			os.Remove(tmpPath)
			res.Action = "skipped"
			res.Error = "not tracked on this machine — track it and re-import, or use overwrite mode"
			results = append(results, s.logImportResult(res))
			continue
		}
		if manifest.OS != runtime.GOOS {
			os.Remove(tmpPath)
			res.Action = "skipped"
			res.Error = fmt.Sprintf("backup was exported on %s — its save paths don't apply on %s", manifest.OS, runtime.GOOS)
			results = append(results, s.logImportResult(res))
			continue
		}

		target := resolvePortablePath(g.PortablePath)
		if target == "" {
			target = g.SavePath
		}
		target, err = s.Daemon.CheckRestoreTarget(target)
		if err != nil {
			os.Remove(tmpPath)
			res.Action, res.Error = "skipped", err.Error()
			results = append(results, s.logImportResult(res))
			continue
		}
		res.Path = target

		// Admission lasts from native ownership inspection through extraction
		// and game registration. A preflight-only check would race AddRoot.
		admission, admissionErr := s.Daemon.Store.BeginImportPath(target, g.ID)
		if admissionErr != nil {
			os.Remove(tmpPath)
			res.Action, res.Error = "skipped", "save location is owned or busy: "+admissionErr.Error()
			results = append(results, s.logImportResult(res))
			continue
		}

		// Never overwrite untracked content without a copy: zip whatever
		// is there now into the safety folder first, and skip the restore
		// entirely if that safety copy cannot be written.
		content, contentErr := pathHasContent(target)
		if contentErr != nil {
			admission.Release()
			os.Remove(tmpPath)
			res.Action, res.Error = "skipped", "cannot safely inspect restore destination: "+contentErr.Error()
			results = append(results, s.logImportResult(res))
			continue
		}
		// An empty destination has no safety archive; remember whether the
		// empty directory existed so failed imports can undo their own files.
		emptyTargetExisted := false
		if !content {
			info, statErr := os.Stat(target)
			if statErr == nil {
				emptyTargetExisted = info.IsDir()
			} else if !errors.Is(statErr, os.ErrNotExist) {
				admission.Release()
				os.Remove(tmpPath)
				res.Action, res.Error = "skipped", "cannot inspect empty import target: "+statErr.Error()
				results = append(results, s.logImportResult(res))
				continue
			}
		}
		var safetyPath string
		var safetyRoots map[string]string
		if content {
			safetyDir := filepath.Join(settings.BackupsDir, "_import-safety")
			safetyPath = filepath.Join(safetyDir, fmt.Sprintf("%s-%d.zip", sanitizeFilename(g.ID), baseMs))
			safetyErr := os.MkdirAll(safetyDir, 0o777)
			if safetyErr == nil {
				var rootsErr error
				safetyRoots, rootsErr = s.Daemon.Store.GameRootPaths(g.ID)
				if rootsErr != nil {
					safetyErr = fmt.Errorf("inspect mapped roots before import: %w", rootsErr)
				} else {
					var skipped []string
					skipped, safetyErr = snapshot.ZipRoots(target, safetyRoots, safetyPath)
					if safetyErr == nil && len(skipped) > 0 {
						safetyErr = fmt.Errorf("safety copy omitted %d unreadable entries", len(skipped))
					}
					if safetyErr == nil {
						safetyErr = snapshot.CheckExtractable(safetyPath)
					}
				}
			}
			if safetyErr != nil {
				admission.Release()
				os.Remove(tmpPath)
				os.Remove(safetyPath)
				res.Action = "skipped"
				res.Error = "couldn't take a safety copy of the existing files, refusing to overwrite: " + safetyErr.Error()
				results = append(results, s.logImportResult(res))
				continue
			}
			s.Daemon.Log.Log("info", fmt.Sprintf("existing files at %s backed up to %s", target, safetyPath))
		}

		importRoots, importErr := s.Daemon.Store.GameRootPaths(g.ID)
		if importErr != nil {
			admission.Release()
			os.Remove(tmpPath)
			res.Action, res.Error = "skipped", "cannot inspect mapped roots before import: "+importErr.Error()
			results = append(results, s.logImportResult(res))
			continue
		}

		// When the manifest says this save is a folder, create it before
		// extracting. UnzipTo decides between "a folder of saves" and "one
		// save file" by looking at the target, and on a machine that has
		// never held this game there is nothing there to look at — so it
		// falls back to the shape of the archive, and a folder containing a
		// single save looks exactly like a save that is one file. It then
		// wrote that file into the PARENT directory: the save came back, one
		// level above where the game looks for it, reported as restored.
		// Creating the folder first removes the guess entirely.
		if g.SaveKind == "dir" {
			if mkErr := os.MkdirAll(target, 0o777); mkErr != nil {
				admission.Release()
				os.Remove(tmpPath)
				res.Action, res.Error = "skipped", mkErr.Error()
				results = append(results, s.logImportResult(res))
				continue
			}
		}

		// Written into a game's save folder, so held as any other write to one
		// is: nothing syncing the game reads it half-restored
		// (syncengine/settle.go).
		importDone := s.Daemon.P2P.Sync.Writing(g.ID)
		// A game not tracked here has no rules on this device, so nothing is
		// left alone.
		unplaced, unzipErr := snapshot.UnzipRoots(tmpPath, target, importRoots, snapshot.KeepNothing)
		for _, name := range unplaced {
			s.Daemon.Log.Log("warn", fmt.Sprintf("%q in this backup includes a %q save location, which this device has no folder for — those files were not restored", g.Name, name))
		}
		err = unzipErr
		os.Remove(tmpPath)
		if err != nil {
			var recoveryErr error
			if content {
				recoveryErr = restoreImportSafety(safetyPath, target, safetyRoots)
			} else {
				recoveryErr = restoreEmptyImportTarget(target, emptyTargetExisted)
			}
			if recoveryErr != nil {
				s.Daemon.Log.Log("warn", fmt.Sprintf(
					"backup import: safety recovery failed for %s: %v", target, recoveryErr))
			}
			// The native write gate and ownership claim cover every recovery write.
			importDone()
			admission.Release()
			res.Action = "skipped"
			if recoveryErr != nil {
				res.Error = fmt.Sprintf("import failed: %v; recovery failed: %v; recovery archive (if created): %s",
					err, recoveryErr, safetyPath)
			} else {
				res.Error = err.Error()
			}
			results = append(results, s.logImportResult(res))
			continue
		}
		importDone()

		// Track it. Restoring a backup onto a machine that has never seen
		// these games is the whole point of the format, and putting the files
		// back without the games left the app empty and every one of them
		// waiting to be re-added by hand.
		//
		// The manifest's id is reused rather than derived afresh, so the game
		// keeps the identity its peers and its snapshot history already use.
		// If the destination already had files, a failed registration puts
		// that safety copy back. An empty destination is returned to its
		// original empty or absent state.
		tracked, trackErr := s.Daemon.TrackImportedGame(store.Game{
			ID: g.ID, Name: g.Name, SavePath: target, AppID: g.AppID,
		}, admission)
		if trackErr != nil {
			// Tracking can fail AFTER CreateGame committed (for example while
			// clearing the tombstone or retrieving the newly created game).
			// Never roll a live, registered game's save back to an old archive.
			registered, lookupErr := s.Daemon.Store.GetGame(g.ID)
			switch {
			case lookupErr == nil && registered.SavePath == target:
				res.Action, res.Tracked, res.Path = "restored", true, registered.SavePath
				s.Daemon.Log.Log("warn", fmt.Sprintf(
					"backup import: %q was registered but post-registration setup failed: %v", g.Name, trackErr))
			case lookupErr != nil && !errors.Is(lookupErr, store.ErrNotFound):
				res.Action = "skipped"
				res.Error = fmt.Sprintf("cannot verify game registration (%v); import may have committed: %v; safety archive: %s",
					lookupErr, trackErr, safetyPath)
			case lookupErr == nil:
				res.Action = "skipped"
				res.Error = fmt.Sprintf("import target cannot be verified: game is tracked at %q, not %q; %v",
					registered.SavePath, target, trackErr)
			case content:
				restoreDone := s.Daemon.P2P.Sync.Writing(g.ID)
				recoveryErr := restoreImportSafety(safetyPath, target, safetyRoots)
				restoreDone()
				res.Action = "skipped"
				if recoveryErr != nil {
					s.Daemon.Log.Log("warn", fmt.Sprintf(
						"backup import: safety recovery failed for %s: %v", target, recoveryErr))
					res.Error = fmt.Sprintf("registration failed: %v; recovery failed: %v; manual recovery archive: %s",
						trackErr, recoveryErr, safetyPath)
				} else {
					res.Error = "restored files could not be tracked; previous files recovered: " + trackErr.Error()
				}
			default:
				restoreDone := s.Daemon.P2P.Sync.Writing(g.ID)
				recoveryErr := restoreEmptyImportTarget(target, emptyTargetExisted)
				restoreDone()
				res.Action = "skipped"
				if recoveryErr != nil {
					res.Error = fmt.Sprintf("registration failed: %v; empty target cleanup failed: %v",
						trackErr, recoveryErr)
				} else {
					res.Error = "newly imported files discarded after registration failure: " + trackErr.Error()
				}
			}
		} else {
			res.Action = "restored"
			res.Tracked = true
			res.Path = tracked.SavePath
		}
		// Keep the ownership claim through all recovery mutations.
		admission.Release()
		results = append(results, s.logImportResult(res))
	}
	return results
}

// logImportResult mirrors one import outcome into the activity feed —
// which game, where its files went (full path), and its tracked status.
func (s *Server) logImportResult(res importResult) importResult {
	tracked := "not tracked"
	if res.Tracked {
		tracked = "tracked"
	}
	switch res.Action {
	case "restored":
		s.Daemon.Log.Log("success", fmt.Sprintf("backup import: restored %q → %s (%s)", res.Name, res.Path, tracked))
	case "snapshot":
		s.Daemon.Log.Log("success", fmt.Sprintf("backup import: added %q to snapshots (%s)", res.Name, tracked))
	default:
		s.Daemon.Log.Log("warn", fmt.Sprintf("backup import: skipped %q (%s) — %s", res.Name, tracked, res.Error))
	}
	return res
}

// restoreImportSafety puts a verified pre-import archive back after a
// failed extract or registration. The live tree must not stay half-written.
// The game is one not tracked here, so it has no rules on this device and
// nothing is left alone.
func restoreImportSafety(safetyPath, target string, roots map[string]string) error {
	if err := snapshot.CheckExtractable(safetyPath); err != nil {
		return err
	}
	if len(roots) == 0 {
		return snapshot.UnzipTo(safetyPath, target, snapshot.KeepNothing)
	}
	unplaced, err := snapshot.UnzipRoots(safetyPath, target, roots, snapshot.KeepNothing)
	if err != nil {
		return err
	}
	if len(unplaced) > 0 {
		return fmt.Errorf("safety recovery could not restore %d mapped roots: %v", len(unplaced), unplaced)
	}
	return nil
}

// restoreEmptyImportTarget removes only files introduced into a destination
// that was empty at admission. Preserve its original empty directory if one
// existed. This is not used when the destination had existing user data:
// those bytes must be restored from the verified safety archive instead.
func restoreEmptyImportTarget(target string, existed bool) error {
	if !existed {
		return os.RemoveAll(target)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(target, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// pathHasContent reports whether target holds anything worth a safety
// copy: an existing file, or a directory with at least one entry.
func pathHasContent(target string) (bool, error) {
	info, err := os.Stat(target)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return true, nil
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return false, err
	}
	return len(entries) > 0, nil
}

// copyFile copies src to dst (creating/truncating dst).
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o666)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

// sanitizeFilename strips path separators and oddities from an ID used
// in a filename.
func sanitizeFilename(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		default:
			return '_'
		}
	}, name)
}

// importLegacyBackup handles v1 archives: each entry is a snapshot zip
// named gameId__branch__snapId.zip, re-registered into the local library
// (games must already be tracked; unknown games are skipped).
func (s *Server) importLegacyBackup(zr *zip.Reader) (imported, skipped int, err error) {
	settings, err := s.Daemon.Store.GetSettings()
	if err != nil {
		return 0, 0, err
	}

	for _, f := range zr.File {
		gameID, branch, snapID, ok := snapshot.ParseExportEntryName(f.Name)
		if !ok {
			skipped++
			continue
		}
		local, err := s.gameForImport(gameID)
		if err != nil {
			s.Daemon.Log.Log("warn", fmt.Sprintf("backup entry %s: game not tracked, skipping", f.Name))
			skipped++
			continue
		}
		gameID = local.ID

		destDir := filepath.Join(settings.BackupsDir, gameID, branch)
		if err := os.MkdirAll(destDir, 0o777); err != nil {
			return imported, skipped, err
		}
		destPath := filepath.Join(destDir, snapID+".zip")

		if err := extractZipEntryToFile(f, destPath); err != nil {
			return imported, skipped, err
		}
		info, err := os.Stat(destPath)
		if err != nil {
			return imported, skipped, err
		}

		if err := s.Daemon.EnsureImportedSnapshot(gameID, branch, snapID, destPath, info.Size()); err != nil {
			s.Daemon.Log.Log("warn", fmt.Sprintf("backup entry %s: %v", f.Name, err))
			skipped++
			continue
		}
		imported++
	}
	return imported, skipped, nil
}

// gameForImport is the game a backup's game id means here: that game, or the
// one it was linked into (Store.ResolveGameAlias) — so a backup made before
// two copies were linked imports into the game they became.
func (s *Server) gameForImport(id string) (store.Game, error) {
	g, err := s.Daemon.Store.GetGame(id)
	if err == nil {
		return g, nil
	}
	if canonical, ok := s.Daemon.Store.ResolveGameAlias(id); ok {
		if linked, lErr := s.Daemon.Store.GetGame(canonical); lErr == nil {
			return linked, nil
		}
	}
	return store.Game{}, err
}

func extractZipEntryToFile(f *zip.File, destPath string) error {
	src, err := f.Open()
	if err != nil {
		return err
	}
	defer src.Close()

	dst, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o666)
	if err != nil {
		return err
	}
	defer dst.Close()

	_, err = io.Copy(dst, src)
	return err
}
