package daemon

import (
	"context"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/watcher"
)

// ChangeSaveFolder saves a game whose save folder is now another one, was
// being the game as it stands. What it agreed with its peers goes with the old
// folder (internal/store/new_folder.go), unless the new one holds the same
// save: a game moved to another drive has nothing to settle, and playing on
// from there is an ordinary change.
func (d *Daemon) ChangeSaveFolder(ctx context.Context, was, now store.Game) error {
	if d.sameSaveAt(was, now.SavePath) {
		return d.Store.UpdateGameMoved(ctx, now)
	}
	if err := d.Store.UpdateGameContext(ctx, now); err != nil {
		return err
	}
	d.P2P.Sync.SaveFolderChanged(now.ID)
	return nil
}

// sameSaveAt reports whether a folder holds the save a game has: exactly what
// is in the folder it is in now, or, with that one gone, exactly what was last
// kept of it.
//
// Anything less certain is another save. That costs little: the next sync
// finds out for itself what the folder is. Taking an old copy for the save it
// was made from costs a save: it would be the newer version of it, made here.
func (d *Daemon) sameSaveAt(game store.Game, folder string) bool {
	extra, err := d.Store.GameRootPaths(game.ID)
	if err != nil {
		return false
	}
	ignored := d.IgnoreText(game)
	// As the folders are now, not as a cache last saw them.
	read := func(path string) (m delta.Manifest, hash string, ok bool) {
		delta.InvalidateRoot(path)
		m, failures, err := delta.BuildMultiManifest(path, extra)
		if err != nil || len(failures) > 0 || len(m.Files) == 0 {
			return m, "", false
		}
		return m, watcher.ContentHash(m, ignored), true
	}
	there, hash, ok := read(folder)
	if !ok {
		return false
	}
	if _, here, ok := read(game.SavePath); ok {
		return here == hash
	}
	snaps, err := d.Store.ListSnapshots(game.ID, game.ActiveBranch)
	return err == nil && len(snaps) > 0 && hash == game.LastManifestHash && d.P2P.Sync.SaveIs(game.ID, snaps[0].ID, there)
}
