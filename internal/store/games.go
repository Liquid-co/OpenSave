package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	gameIDInvalidRe  = regexp.MustCompile(`[^a-z0-9]`)
	gameIDCollapseRe = regexp.MustCompile(`-+`)
)

// SlugifyGameID derives a clean game id from a display name, matching the
// JS app's rule: lowercase, non-alphanumerics to hyphens, collapsed and
// trimmed.
func SlugifyGameID(name string) string {
	id := gameIDInvalidRe.ReplaceAllString(strings.ToLower(name), "-")
	id = gameIDCollapseRe.ReplaceAllString(id, "-")
	return strings.Trim(id, "-")
}

// ErrNotFound is returned by single-row lookups when no matching row exists.
var ErrNotFound = errors.New("not found")

// Game is a tracked title/save-folder record.
type Game struct {
	ID           string `db:"id" json:"id"`
	Name         string `db:"name" json:"name"`
	SavePath     string `db:"save_path" json:"savePath"`
	ActiveBranch string `db:"active_branch" json:"activeBranch"`
	AutoSync     bool   `db:"auto_sync" json:"autoSync"`
	// AutoSyncAt is when AutoSync was last chosen, on whichever device that
	// was, in Unix milliseconds; 0 if it never was. The two change through
	// SetAutoSync and TakeAutoSync only: UpdateGame writes neither
	// (autosync.go).
	AutoSyncAt int64 `db:"auto_sync_at" json:"-"`
	// MaxSnapshots caps AUTOMATIC snapshots — the ones the watcher takes as
	// the game saves. 0 or below keeps them all.
	MaxSnapshots int `db:"max_snapshots" json:"maxSnapshots"`
	// MaxManualSnapshots caps snapshots the user took deliberately. It is a
	// separate budget so a frequently auto-saving game cannot evict them;
	// 0 or below (the default) keeps them forever.
	MaxManualSnapshots int    `db:"max_manual_snapshots" json:"maxManualSnapshots"`
	AppID              string `db:"app_id" json:"appId"`
	ExePath            string `db:"exe_path" json:"exePath"`
	CoverURL           string `db:"cover_url" json:"coverUrl"`
	// LastManifestHash is the manifest hash at the moment of the last
	// auto-snapshot; the watcher compares against it before snapshotting
	// again, preventing feedback loops (snapshot -> event -> snapshot).
	//
	// It is written by the watcher after an automatic snapshot, and by
	// conflict resolution. Deliberately NOT by a snapshot taken any other way,
	// and NOT after a sync applies files — which looks like an oversight and
	// is not. Both were tried, measured, and reverted:
	//
	//   - Recording it on every snapshot fixed one failing test and broke
	//     another outright (6 runs, 6 failures). Nothing records after a pull,
	//     so the value goes stale the moment synced files land, and every
	//     later pull reads that staleness as uncaptured local work.
	//   - Recording it after a pull as well is worse than leaving it alone. A
	//     pull takes no safety snapshot of its own, so a file the user edited
	//     that was not part of that pull would be marked captured when it is
	//     not — and the next pull would overwrite it without asking. That
	//     trades a spurious conflict prompt for silent data loss.
	//
	// The sync engine no longer depends on it being fresh: it snapshots before
	// overwriting anything and reads this only as a fallback for when that
	// snapshot could not be taken (see filesAtRisk in the sync engine). Widen
	// who writes it and that fallback is what starts misfiring.
	LastManifestHash string `db:"last_manifest_hash" json:"-"`
	// SyncIgnore is the game's exclusion list, written like a .gitignore: one
	// pattern per line, "#" for comments. It decides what syncs, and so what a
	// restore leaves alone (with RestoreIgnore). Snapshots keep capturing
	// every file, so a rule can never be the thing that loses one. The same on
	// every device that syncs the game (sync_list.go).
	SyncIgnore string `db:"sync_ignore" json:"syncIgnore"`
	// SyncDeviceSettings syncs the files the game database names as the
	// game's settings, which are otherwise left out of syncing
	// (presets/devicesettings.go). Off unless the user turns it on.
	SyncDeviceSettings bool `db:"sync_device_settings" json:"syncDeviceSettings"`
	// RestoreIgnore adjusts, for restores on this device only, which files a
	// restore leaves alone. It is read after the sync rules, so a line adds a
	// file and a "!" line takes one away (daemon.RestoreIgnoreText). Empty:
	// restores leave alone exactly what does not sync.
	RestoreIgnore string `db:"restore_ignore" json:"restoreIgnore"`
	CreatedAt     string `db:"created_at" json:"createdAt"`
}

// CreateGame inserts a new game and its default "main" branch in one
// transaction.
func (s *Store) CreateGame(g Game) error {
	return s.CreateGameContext(context.Background(), g)
}

// CreateGameContext stops waiting for ownership admission when the caller cancels.
func (s *Store) CreateGameContext(ctx context.Context, g Game) error {
	done, err := s.claimLockContext(ctx)
	if err != nil {
		return err
	}
	defer done()
	return s.createGameWithoutClaimLock(g)
}

// WithNewGameLimits gives a game that does not say how many snapshots it keeps
// the numbers the settings have for new games, where 0 is all of them.
func (s *Store) WithNewGameLimits(g Game) Game {
	auto, manual := 20, 0
	if settings, err := s.GetSettings(); err == nil {
		auto, manual = settings.DefaultMaxSnapshots, settings.DefaultMaxManualSnapshots
	}
	if g.MaxSnapshots == 0 {
		g.MaxSnapshots = auto
	}
	if g.MaxManualSnapshots == 0 {
		g.MaxManualSnapshots = manual
	}
	return g
}

func (s *Store) createGameWithoutClaimLock(g Game) error {
	if g.ActiveBranch == "" {
		g.ActiveBranch = "main"
	}
	g = s.WithNewGameLimits(g)

	prepared, err := s.prepareNativePaths(g.SavePath)
	if err != nil {
		return err
	}
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Run the ownership decision on the SAME transaction as the insert.
	// Preflight validation in the daemon is useful for messaging but cannot
	// authorize a write once another native writer changes the database.
	if err := checkGamePathOwnershipTx(tx, prepared, g.ID); err != nil {
		return err
	}

	_, err = tx.NamedExec(`
		INSERT INTO games (id, name, save_path, active_branch, auto_sync, max_snapshots, max_manual_snapshots, app_id, exe_path, cover_url)
		VALUES (:id, :name, :save_path, :active_branch, :auto_sync, :max_snapshots, :max_manual_snapshots, :app_id, :exe_path, :cover_url)`,
		g)
	if err != nil {
		return fmt.Errorf("insert game: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO branches (game_id, name) VALUES (?, ?)`, g.ID, g.ActiveBranch); err != nil {
		return fmt.Errorf("insert default branch: %w", err)
	}
	if err := trackedAgainTx(tx, g.ID, g.SavePath); err != nil {
		return err
	}
	return tx.Commit()
}

// GetGame returns a single game by ID.
func (s *Store) GetGame(id string) (Game, error) {
	var g Game
	err := s.db.Get(&g, `SELECT * FROM games WHERE id = ?`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Game{}, ErrNotFound
	}
	if err != nil {
		return Game{}, fmt.Errorf("get game %s: %w", id, err)
	}
	return g, nil
}

// FindGameBySavePath returns a tracked game whose save path matches (case-
// insensitively, matching the app's path handling elsewhere). Used to reject
// tracking the exact same folder twice.
func (s *Store) FindGameBySavePath(path string) (Game, error) {
	games, err := s.ListGames()
	if err != nil {
		return Game{}, err
	}
	target := strings.ToLower(strings.TrimRight(path, `\/`))
	for _, g := range games {
		if strings.ToLower(strings.TrimRight(g.SavePath, `\/`)) == target {
			return g, nil
		}
	}
	return Game{}, ErrNotFound
}

// ListGames returns every tracked game, ordered by name.
func (s *Store) ListGames() ([]Game, error) {
	var games []Game
	if err := s.db.Select(&games, `SELECT * FROM games ORDER BY name`); err != nil {
		return nil, fmt.Errorf("list games: %w", err)
	}
	return games, nil
}

// UpdateGame overwrites the mutable fields of a game (settings/patch-style
// update — id, save_path are updatable too since the UI allows relocating
// a tracked save folder). All but AutoSync and SyncIgnore, which other devices
// change too (autosync.go, sync_list.go).
func (s *Store) UpdateGame(g Game) error {
	return s.UpdateGameContext(context.Background(), g)
}

// UpdateGameContext stops waiting for ownership admission when the caller cancels.
//
// Given another save folder, the game starts over with its peers on what that
// folder holds (new_folder.go).
func (s *Store) UpdateGameContext(ctx context.Context, g Game) error {
	return s.updateGame(ctx, g, false)
}

// UpdateGameMoved is UpdateGameContext for a game whose new save folder holds
// the save the old one held: moved to another drive, its saves with it. What
// it agreed with its peers is still true of it, and is kept.
func (s *Store) UpdateGameMoved(ctx context.Context, g Game) error {
	return s.updateGame(ctx, g, true)
}

func (s *Store) updateGame(ctx context.Context, g Game, moved bool) error {
	// Avoid filesystem work for ordinary metadata-only updates. A concurrent
	// relocation detected inside the transaction must fail closed instead.
	var observedPath string
	if err := s.db.Get(&observedPath, "SELECT save_path FROM games WHERE id = ?", g.ID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("inspect game path before update %s: %w", g.ID, err)
	}
	var prepared *preparedNativePaths
	if observedPath != g.SavePath {
		done, err := s.claimLockContext(ctx)
		if err != nil {
			return err
		}
		defer done()
		prepared, err = s.prepareNativePaths(g.SavePath)
		if err != nil {
			return err
		}
	}
	tx, err := s.db.Beginx()
	if err != nil {
		return fmt.Errorf("begin update game %s: %w", g.ID, err)
	}
	defer tx.Rollback()

	var oldPath string
	if err := tx.Get(&oldPath, `SELECT save_path FROM games WHERE id = ?`, g.ID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("read existing game path %s: %w", g.ID, err)
	}
	if oldPath != g.SavePath {
		if prepared == nil {
			return ErrOwnershipClaimsChanged
		}
		if err := checkGamePathOwnershipTx(tx, prepared, g.ID); err != nil {
			return err
		}
		if err := checkGameLocalRootsTx(tx, prepared, g.ID, ""); err != nil {
			return err
		}
	}
	res, err := tx.NamedExec(`
		UPDATE games SET
			name = :name,
			save_path = :save_path,
			active_branch = :active_branch,
			max_snapshots = :max_snapshots,
			max_manual_snapshots = :max_manual_snapshots,
			app_id = :app_id,
			exe_path = :exe_path,
			cover_url = :cover_url,
			last_manifest_hash = :last_manifest_hash,
			sync_device_settings = :sync_device_settings,
			restore_ignore = :restore_ignore
		WHERE id = :id`, g)
	if err != nil {
		return fmt.Errorf("update game %s: %w", g.ID, err)
	}
	if err := checkRowAffected(res); err != nil {
		return err
	}
	if oldPath != g.SavePath && !moved {
		if err := newFolderTx(tx, g.ID, ""); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetLastManifestHash records the manifest hash captured at auto-snapshot
// time (see Game.LastManifestHash).
func (s *Store) SetLastManifestHash(gameID, hash string) error {
	res, err := s.db.Exec(`UPDATE games SET last_manifest_hash = ? WHERE id = ?`, hash, gameID)
	if err != nil {
		return fmt.Errorf("set last manifest hash %s: %w", gameID, err)
	}
	return checkRowAffected(res)
}

// SetLastManifestHashIf records hash only while the recorded value is still
// was: a hash taken before a snapshot must not replace one a later snapshot
// recorded in the meantime. Reports whether it was recorded.
func (s *Store) SetLastManifestHashIf(gameID, was, hash string) (bool, error) {
	res, err := s.db.Exec(`UPDATE games SET last_manifest_hash = ? WHERE id = ? AND COALESCE(last_manifest_hash, '') = ?`,
		hash, gameID, was)
	if err != nil {
		return false, fmt.Errorf("set last manifest hash %s: %w", gameID, err)
	}
	n, err := res.RowsAffected()
	return err == nil && n > 0, err
}

// RenameGameIf renames a game only while it still has the name from: a name
// given automatically must never replace one the person typed in between.
// Reports whether it was renamed.
func (s *Store) RenameGameIf(gameID, from, to string) (bool, error) {
	res, err := s.db.Exec(`UPDATE games SET name = ? WHERE id = ? AND name = ?`, to, gameID, from)
	if err != nil {
		return false, fmt.Errorf("rename game %s: %w", gameID, err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// DeleteGame removes a game and (via ON DELETE CASCADE) its branches,
// snapshots metadata, and sync-state rows. It does NOT delete the
// underlying snapshot ZIP files on disk — callers must do that themselves
// before/after calling DeleteGame using the zip_path values from
// ListSnapshots, matching the JS app's behavior of the caller owning
// filesystem cleanup.
func (s *Store) DeleteGame(id string) error {
	res, err := s.db.Exec(`DELETE FROM games WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete game %s: %w", id, err)
	}
	return checkRowAffected(res)
}

// AddUntrackedTombstone records that a game was deliberately untracked, so
// a peer that still tracks it can't silently auto-re-create it here.
//
// It also remembers where the game's saves were and what it was called, so
// that when the game is tracked again it can be restored to that folder
// rather than re-invented at a path guessed from a peer's. See
// RememberedGame. Either may be empty when nothing is known.
func (s *Store) AddUntrackedTombstone(gameID, name, savePath string) error {
	_, err := s.db.Exec(
		`INSERT INTO untracked_games (game_id, untracked_at_ms, name, save_path) VALUES (?, ?, ?, ?)
		 ON CONFLICT(game_id) DO UPDATE SET
		   untracked_at_ms = excluded.untracked_at_ms,
		   name = CASE WHEN excluded.name = '' THEN untracked_games.name ELSE excluded.name END,
		   save_path = CASE WHEN excluded.save_path = '' THEN untracked_games.save_path ELSE excluded.save_path END`,
		gameID, time.Now().UnixMilli(), name, savePath)
	if err != nil {
		return fmt.Errorf("add untracked tombstone %s: %w", gameID, err)
	}
	return nil
}

// RememberedGame returns the name and save path a tombstone kept for a game,
// or empty strings when it kept none.
func (s *Store) RememberedGame(gameID string) (name, savePath string) {
	var row struct {
		Name     string `db:"name"`
		SavePath string `db:"save_path"`
	}
	if err := s.db.Get(&row, `SELECT name, save_path FROM untracked_games WHERE game_id = ?`, gameID); err != nil {
		return "", ""
	}
	return row.Name, row.SavePath
}

// ForgetGameSyncState drops every record of what this game shared with any
// peer: the lineage, the merge bases and the push records, for the main
// folder and every extra location.
//
// Called when a game is untracked. Game IDs are slugs of the name, so a game
// tracked again later has the same ID — and these rows, left behind, would
// come back live with it. The lineage would say "both sides held b.sav"; if
// the folder lost b.sav while untracked, the first sync reads that as "this
// side deleted it" and removes the peer's copy. The deletion records were
// already cleared on untrack for exactly that reason; this is the rest of it.
func (s *Store) ForgetGameSyncState(gameID string) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// All but when they last synced, which a game tracked again goes by
	// (noteSyncedUntil).
	until, err := syncedUntilTx(tx, gameID)
	if err != nil {
		return fmt.Errorf("when %s last synced: %w", gameID, err)
	}
	if _, err := tx.Exec(`DELETE FROM game_peer_sync_state WHERE game_id = ?`, gameID); err != nil {
		return fmt.Errorf("forget sync state for %s: %w", gameID, err)
	}
	if _, err := tx.Exec(`DELETE FROM game_root_sync_state WHERE game_id = ?`, gameID); err != nil {
		return fmt.Errorf("forget root sync state for %s: %w", gameID, err)
	}
	// And any choice the peers had not acted on yet (peer_notes.go): it was
	// about a save this device no longer tracks.
	if _, err := tx.Exec(`DELETE FROM peer_notes WHERE game_id = ?`, gameID); err != nil {
		return fmt.Errorf("forget peer notes for %s: %w", gameID, err)
	}
	if _, err := tx.Exec(`DELETE FROM branch_since WHERE game_id = ?`, gameID); err != nil {
		return fmt.Errorf("forget when %s came to its branch: %w", gameID, err)
	}
	if _, err := tx.Exec(`DELETE FROM former_rules WHERE game_id = ?`, gameID); err != nil {
		return fmt.Errorf("forget the former exclusions of %s: %w", gameID, err)
	}
	if err := forgetHeldTx(tx, gameID, "*"); err != nil {
		return err
	}
	for peerID, value := range until {
		if _, err := tx.Exec(`INSERT INTO peer_notes (game_id, peer_id, kind, value) VALUES (?, ?, ?, ?)`,
			gameID, peerID, noteSyncedUntil, value); err != nil {
			return fmt.Errorf("keep when %s last synced: %w", gameID, err)
		}
	}
	// And when, so that the game's snapshots from before now — kept, for
	// restoring — no longer prove to a peer that this device held its save
	// (SyncForgottenAt).
	if _, err := tx.Exec(`INSERT INTO game_sync_forgotten (game_id, forgotten_ms) VALUES (?, ?)
		ON CONFLICT(game_id) DO UPDATE SET forgotten_ms = excluded.forgotten_ms`, gameID, time.Now().UnixMilli()); err != nil {
		return fmt.Errorf("record forgetting %s: %w", gameID, err)
	}
	return tx.Commit()
}

// SyncForgottenAt is when a game last forgot what it agreed with its peers
// (ForgetGameSyncState), or the zero time if it never has.
func (s *Store) SyncForgottenAt(gameID string) time.Time {
	var ms int64
	if err := s.db.Get(&ms, `SELECT forgotten_ms FROM game_sync_forgotten WHERE game_id = ?`, gameID); err != nil {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

// IsUntracked reports whether a game id carries an untrack tombstone.
func (s *Store) IsUntracked(gameID string) bool {
	var one int
	err := s.db.Get(&one, `SELECT 1 FROM untracked_games WHERE game_id = ?`, gameID)
	return err == nil
}

// ClearUntrackedTombstone removes the tombstone (called when the user
// explicitly re-tracks the game).
func (s *Store) ClearUntrackedTombstone(gameID string) error {
	_, err := s.db.Exec(`DELETE FROM untracked_games WHERE game_id = ?`, gameID)
	return err
}

func checkRowAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
