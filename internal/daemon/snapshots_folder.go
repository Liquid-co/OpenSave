package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/opensave/opensave/internal/config"
	"github.com/opensave/opensave/internal/logging"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/winreg"
)

// CheckSnapshotsFolder validates a folder snapshots are to be kept in from now
// on. One that cannot be written to, or that is only part of a path and so a
// different folder wherever OpenSave is started from, ends the history without
// a word. And it may not hold a game's save, or be inside one: snapshots kept
// there become part of the save (see snapshot.checkOutside).
func (d *Daemon) CheckSnapshotsFolder(rawPath string) (string, error) {
	path := strings.TrimSpace(rawPath)
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("enter the folder's whole path, such as %s", logging.Quote(d.Paths.BackupsDir))
	}
	path = filepath.Clean(path)

	games, err := d.Store.ListGames()
	if err != nil {
		return "", fmt.Errorf("look up the save folders in use: %w", err)
	}
	for _, g := range games {
		folders, err := d.Store.GameRootPaths(g.ID)
		if err != nil {
			return "", fmt.Errorf("look up the save folders in use: %w", err)
		}
		delete(folders, winreg.LocationName) // OpenSave's own, kept among the snapshots
		folders[""] = g.SavePath
		for _, folder := range folders {
			if store.PathsOverlap(path, folder) {
				return "", fmt.Errorf("%s has its save in %s: choose a folder of its own for the snapshots", g.Name, logging.Quote(folder))
			}
		}
	}

	if err := os.MkdirAll(path, 0o700); err != nil {
		return "", fmt.Errorf("snapshots cannot be kept there: %w", err)
	}
	probe, err := os.CreateTemp(path, ".opensave-*.tmp")
	if err != nil {
		return "", fmt.Errorf("snapshots cannot be kept there: %w", err)
	}
	probe.Close()
	os.Remove(probe.Name())
	return path, nil
}

// checkHoldsNoSnapshots refuses a save folder that snapshots would be written
// into. id is the game's, once it has one: its snapshots are kept in a folder
// of that name, which can be the save folder itself.
func (d *Daemon) checkHoldsNoSnapshots(folder, id string) error {
	settings, err := d.Store.GetSettings()
	if err != nil {
		return err
	}
	for _, dir := range []string{settings.BackupsDir, settings.SyncBackupsDir} {
		if dir != "" && store.PathHolds(folder, filepath.Join(dir, id)) {
			return fmt.Errorf("OpenSave keeps snapshots in %s, which is inside %s: pick the game's own folder, or choose another folder for snapshots in Settings",
				logging.Quote(filepath.Join(dir, id)), logging.Quote(folder))
		}
	}
	return nil
}

// repairSnapshotsFolder puts back the usual folder for snapshots where the one
// kept is empty or only part of a path, as Settings let it be before
// CheckSnapshotsFolder. Snapshots went below whatever folder OpenSave was
// started from, on Windows mostly one it may not write in.
func repairSnapshotsFolder(s *store.Store, paths config.Paths, log *logging.Logger) {
	settings, err := s.GetSettings()
	if err != nil {
		return
	}
	first, second := filepath.IsAbs(settings.BackupsDir), settings.SyncBackupsDir == "" || filepath.IsAbs(settings.SyncBackupsDir)
	if first && second {
		return
	}
	if !first {
		settings.BackupsDir = paths.BackupsDir
	}
	if !second {
		settings.SyncBackupsDir = ""
	}
	if err := s.UpdateSettings(settings); err != nil {
		log.Log("warn", "could not put back the usual folder for snapshots: "+err.Error())
		return
	}
	log.Log("warn", "the folder set for snapshots was not a whole path — they are kept in "+logging.Quote(settings.BackupsDir)+" now")
}
