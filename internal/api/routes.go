package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/opensave/opensave/internal/cloud"
	"github.com/opensave/opensave/internal/daemon"
	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/sysintegration"
)

// routes registers the Phase 1 endpoint surface. Peer/cloud/p2p routes
// attach in Phases 2-3; window-control and dialog routes attach with the
// Wails app in Phase 4.
func (s *Server) routes(r chi.Router) {
	r.Get("/api/status", s.handleStatus)
	r.Get("/api/settings", s.handleGetSettings)
	r.Post("/api/settings", s.handleUpdateSettings)

	r.Post("/api/watch/reload", s.handleReloadWatchers)

	r.Get("/api/games", s.handleListGames)
	r.Post("/api/games", s.handleTrackGame)
	// The game database, for tracking a game by hand (daemon/gamedb.go).
	r.Get("/api/gamedb/search", s.handleGameDBSearch)
	r.Get("/api/gamedb/identify", s.handleGameDBIdentify)
	r.Get("/api/gamedb/running", s.handleGameDBRunning)
	r.Get("/api/suggest-name", s.handleSuggestName)
	r.Get("/api/folders", s.handleListFolders)
	r.Post("/api/folders", s.handleMakeFolder)
	r.Post("/api/games/untrack-bulk", s.handleBulkUntrack)

	// Games a peer syncs that this device has no folder for. Only ever
	// populated when the "ask before tracking" setting is on.
	r.Get("/api/offered-games", s.handleListOfferedGames)
	r.Post("/api/offered-games/{gameId}/place", s.handlePlaceOfferedGame)
	r.Post("/api/offered-games/{gameId}/decline", s.handleDeclineOfferedGame)
	r.Patch("/api/games/{gameId}", s.handleUpdateGame)
	r.Delete("/api/games/{gameId}", s.handleUntrackGame)

	r.Get("/api/games/{gameId}/aliases", s.handleListAliases)
	r.Post("/api/games/{gameId}/link", s.handleLinkGame)
	r.Get("/api/games/{gameId}/roots", s.handleListGameRoots)
	r.Post("/api/games/{gameId}/roots", s.handleAddGameRoot)
	r.Delete("/api/games/{gameId}/roots/{root}", s.handleRemoveGameRoot)
	r.Delete("/api/games/{gameId}/alias/{aliasId}", s.handleUnlinkGame)

	r.Post("/api/games/{gameId}/snapshot", s.handleCreateSnapshot)
	r.Post("/api/games/{gameId}/rollback", s.handleRollback)
	r.Get("/api/games/{gameId}/save-files", s.handleGameSaveFiles)
	r.Get("/api/games/{gameId}/snapshot/{snapshotId}/files", s.handleSnapshotFiles)
	r.Post("/api/games/{gameId}/snapshot/{snapshotId}/restore-file", s.handleRestoreFile)
	r.Delete("/api/games/{gameId}/snapshot/{snapshotId}", s.handleDeleteSnapshot)
	r.Patch("/api/games/{gameId}/snapshot/{snapshotId}", s.handleEditSnapshot)
	r.Get("/api/games/{gameId}/sessions", s.handleGameSessions)
	r.Get("/api/games/{gameId}/conflict-facts", s.handleConflictFacts)
	r.Get("/api/look", s.handleGetLook)
	r.Post("/api/look", s.handlePutLook)
	r.Get("/api/snapshots/check", s.handleSnapshotChecks)
	r.Get("/api/games/{gameId}/snapshot/{snapshotId}/compare/{otherId}", s.handleCompareSnapshots)
	r.Post("/api/snapshots/check", s.handleVerifySnapshots)
	r.Post("/api/games/{gameId}/session", s.handleMarkSession)
	r.Get("/api/games/{gameId}/snapshot/{snapshotId}/preview", s.handlePreviewRestore)

	r.Post("/api/games/{gameId}/branch", s.handleCreateBranch)
	r.Post("/api/games/{gameId}/branch/switch", s.handleSwitchBranch)
	r.Delete("/api/games/{gameId}/branch/{branch}", s.handleDeleteBranch)
	r.Post("/api/games/{gameId}/launch", s.handleLaunchGame)
	r.Get("/api/games/{gameId}/install-folder", s.handleInstallFolder)
	r.Post("/api/games/{gameId}/relocate", s.handleAcceptRelocation)
	r.Post("/api/games/{gameId}/relocate/dismiss", s.handleDismissRelocation)

	r.Post("/api/backup/export", s.handleBackupExport)
	r.Get("/api/backup/last-file", s.handleLastBackupFile)
	r.Post("/api/backup/restore", s.handleBackupRestore)

	r.Post("/api/snapshots/prune", s.handlePruneSnapshots)
	r.Post("/api/snapshots/all", s.handleSnapshotAll)
	r.Get("/api/storage", s.handleStorage)
	r.Post("/api/storage/compact", s.handleCompact)
	r.Get("/api/activity", s.handleActivity)
	r.Post("/api/snapshots/repair", s.handleRepairSnapshots)
	r.Post("/api/snapshots/forget-damaged", s.handleForgetDamaged)
	r.Get("/api/emptied", s.handleEmptiedList)
	r.Post("/api/games/{gameId}/emptied", s.handleEmptiedAnswer)

	r.Get("/api/collections", s.handleListCollections)
	r.Post("/api/collections", s.handleCreateCollection)
	r.Patch("/api/collections/{id}", s.handleRenameCollection)
	r.Delete("/api/collections/{id}", s.handleDeleteCollection)
	r.Post("/api/collections/{id}/games", s.handleSetInCollection)

	r.Get("/api/transfers", s.handleTransfers)
	r.Get("/api/sync/pause", s.handleSyncPauseStatus)
	r.Post("/api/sync/pause", s.handleSyncPause)
	r.Post("/api/sync/resume", s.handleSyncResume)

	r.Get("/api/presets/scan", s.handlePresetScan)
	r.Post("/api/presets/new/dismiss", s.handleNewGamesDismiss)
	r.Get("/api/cover", s.handleCover)
	r.Get("/api/steam/app", s.handleSteamApp)

	s.peerRoutes(r)
	s.cloudRoutes(r)

	r.Get("/ws", s.Hub.ServeHTTP)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	settings, err := s.Daemon.Store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	games, _ := s.Daemon.Store.ListGames()
	peers, _ := s.Daemon.Store.ListPeers()
	// Conflicts are otherwise only announced over the dashboard WebSocket,
	// which leaves plain-HTTP clients — the Steam Deck's Game Mode panel —
	// unable to see, let alone resolve, a conflict. Include them here so any
	// client polling status can surface one.
	conflicts := s.Daemon.P2P.Sync.ActiveConflicts()
	if conflicts == nil {
		conflicts = map[string]syncengine.Conflict{}
	}
	// The rest of what waits on someone, for the same clients: a divergence
	// in one of a game's extra save folders, and a save emptied here.
	emptied, _ := s.Daemon.EmptiedSaves()
	if emptied == nil {
		emptied = []daemon.EmptiedSave{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":          settings,
		"gameCount":         len(games),
		"peerCount":         len(peers),
		"peersOnline":       len(s.Daemon.P2P.OnlinePeers()),
		"conflicts":         conflicts,
		"conflictCount":     len(conflicts),
		"locationConflicts": s.Daemon.P2P.Sync.ActiveRootConflicts(),
		"waitingThere":      s.Daemon.P2P.Sync.WaitingThere(),
		"emptied":           emptied,
		"syncPause":         s.Daemon.SyncPauseStatus(),
	})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.settingsWire())
}

// cloudSyncPatch mirrors the JS settings.cloudSync sub-object on writes.
// Pointer fields distinguish "omitted" from zero values.
type cloudSyncPatch struct {
	Enabled             *bool             `json:"enabled"`
	Provider            *string           `json:"provider"`
	URL                 *string           `json:"url"`
	Username            *string           `json:"username"`
	Password            *string           `json:"password"`
	Headers             *string           `json:"headers"`
	FolderID            *string           `json:"folderId"`
	CustomClientIDs     map[string]string `json:"customClientIds"`
	CustomClientSecrets map[string]string `json:"customClientSecrets"`
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	current, err := s.Daemon.Store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Read the raw body once: settings fields decode over the current
	// values (the JS {...current, ...new} merge semantics); cloudSync is
	// peeled off and applied to the cloud config separately.
	var raw json.RawMessage
	if err := readJSON(r, &raw); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := json.Unmarshal(raw, &current); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if current.CloudKeep < store.CloudKeepAll {
		writeError(w, http.StatusBadRequest, "cloudKeep is a number of snapshots, 0 for as many as this device keeps, or -1 for all of them")
		return
	}
	// A device needs a name: it is how every other device lists this one, and
	// a blank one was stored as it was and left this device unnamed on every
	// screen. Only when the name is being changed, so a request about other
	// settings is never refused over it.
	var named struct {
		DeviceName *string `json:"deviceName"`
	}
	if json.Unmarshal(raw, &named) == nil && named.DeviceName != nil {
		current.DeviceName = strings.TrimSpace(*named.DeviceName)
		if current.DeviceName == "" {
			writeError(w, http.StatusBadRequest, "a device needs a name: it is how your other devices see this one")
			return
		}
	}

	var withCloud struct {
		CloudSync *cloudSyncPatch `json:"cloudSync"`
	}
	_ = json.Unmarshal(raw, &withCloud)
	if patch := withCloud.CloudSync; patch != nil {
		if err := s.applyCloudPatch(patch); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	// The two folders snapshots are kept in, when they change. One that cannot
	// hold them is said now, and not found out when a snapshot is needed.
	if before, err := s.Daemon.Store.GetSettings(); err == nil {
		if current.BackupsDir != before.BackupsDir {
			if strings.TrimSpace(current.BackupsDir) == "" {
				current.BackupsDir = s.Daemon.Paths.BackupsDir // emptied: the usual one
			} else if current.BackupsDir, err = s.Daemon.CheckSnapshotsFolder(current.BackupsDir); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if current.SyncBackupsDir != before.SyncBackupsDir {
			if strings.TrimSpace(current.SyncBackupsDir) == "" {
				current.SyncBackupsDir = "" // emptied: with the others
			} else if current.SyncBackupsDir, err = s.Daemon.CheckSnapshotsFolder(current.SyncBackupsDir); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
	}
	prevSyncCode := ""
	prevRelayURL := ""
	prevStartOnBoot := false
	prevHostRelay := false
	prevRelayPort := 0
	prevAutoDelete, prevAutoDeleteDays := false, 0
	prevCloudKeep := current.CloudKeep
	if prev, err := s.Daemon.Store.GetSettings(); err == nil {
		prevCloudKeep = prev.CloudKeep
		prevSyncCode, prevRelayURL, prevStartOnBoot = prev.SyncCode, prev.RelayURL, prev.StartOnBoot
		prevHostRelay, prevRelayPort = prev.HostRelay, prev.RelayPort
		prevAutoDelete, prevAutoDeleteDays = prev.AutoDeleteBackups, prev.AutoDeleteDays
	}

	// Refuse a cleartext relay before it is stored, not at the dial: only
	// saves between two 2.4 devices are sealed, so ws:// to somewhere public
	// puts older pairings' files, room codes and pairing requests on the wire
	// in the clear.
	//
	// Only when the address actually changes. This screen saves every field at
	// once, so validating unconditionally would mean somebody who already has
	// a ws:// relay stored — from a build that let them — could no longer edit
	// their device name, or anything else, until they noticed the relay was
	// the real complaint. Grandfathering the stored value keeps the rule on
	// new input, which is where it belongs.
	if current.RelayURL != prevRelayURL {
		if err := store.ValidateRelayURL(current.RelayURL); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	if err := s.Daemon.Store.UpdateSettings(current); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, _ := s.Daemon.Store.GetSettings()

	// Relay/room changes take effect immediately.
	if updated.SyncCode != prevSyncCode || updated.RelayURL != prevRelayURL {
		s.Daemon.P2P.Wan.Connect()
	}
	// Start-on-boot toggling registers/unregisters with the OS.
	if updated.StartOnBoot != prevStartOnBoot {
		if err := sysintegration.SetAutostart(updated.StartOnBoot); err != nil {
			s.Daemon.Log.Log("warn", "start-on-boot change failed: "+err.Error())
		}
	}
	// Host-relay toggle / port change starts or stops the in-process relay.
	if updated.HostRelay != prevHostRelay || updated.RelayPort != prevRelayPort {
		s.Daemon.P2P.ApplyRelayHosting(updated.HostRelay, updated.RelayPort)
	}
	// Switching age-based retention on, or shortening it, sweeps now rather
	// than at the next scheduled pass, so the person who just chose it sees
	// the history change while they are looking at it.
	if updated.AutoDeleteBackups && (!prevAutoDelete || updated.AutoDeleteDays != prevAutoDeleteDays) {
		go s.Daemon.PruneOldSnapshots()
	}
	// The same for how many copies the cloud keeps.
	if updated.CloudKeep != prevCloudKeep {
		s.Daemon.TidyCloudSoon(func(deleted int, all bool) {
			s.Hub.Broadcast("cloud-tidied", map[string]any{"deleted": deleted, "all": all})
		})
	}

	writeJSON(w, http.StatusOK, s.settingsWire())
}

// applyCloudPatch merges a cloudSync write into the cloud config row,
// preserving stored OAuth tokens (the UI never sends them back).
func (s *Server) applyCloudPatch(patch *cloudSyncPatch) error {
	cfg, err := s.Daemon.Store.GetCloudConfig()
	if err != nil {
		return err
	}
	if patch.Enabled != nil {
		cfg.Enabled = *patch.Enabled
	}
	if patch.Provider != nil {
		cfg.Provider = *patch.Provider
	}
	if patch.URL != nil {
		cfg.URL = *patch.URL
	}
	if patch.Username != nil {
		cfg.Username = *patch.Username
	}
	if patch.Password != nil {
		cfg.Password = *patch.Password
	}
	if patch.Headers != nil {
		cfg.HeadersJSON = *patch.Headers
	}
	if patch.FolderID != nil {
		cfg.FolderID = *patch.FolderID
	}
	if patch.CustomClientIDs != nil {
		if cfg.CustomClientIDs == nil {
			cfg.CustomClientIDs = map[string]string{}
		}
		for k, v := range patch.CustomClientIDs {
			cfg.CustomClientIDs[k] = v
		}
	}
	if patch.CustomClientSecrets != nil {
		if cfg.CustomClientSecrets == nil {
			cfg.CustomClientSecrets = map[string]string{}
		}
		for k, v := range patch.CustomClientSecrets {
			cfg.CustomClientSecrets[k] = v
		}
	}
	// A local folder chosen now is the one meant: marked as the backup folder,
	// so that later, a share that is not connected is told apart from it
	// (cloud.MarkLocalFolder).
	if cfg.Provider == "local" && (patch.URL != nil || patch.Provider != nil) {
		if err := cloud.MarkLocalFolder(cfg.URL); err != nil {
			return err
		}
	}
	return s.Daemon.Store.UpdateCloudConfig(cfg)
}

func (s *Server) handleListGames(w http.ResponseWriter, r *http.Request) {
	games, err := s.Daemon.Store.ListGames()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "native game inventory unavailable")
		return
	}
	writeJSON(w, http.StatusOK, s.gamesPayloadFrom(games))
}

// handlePruneSnapshots cleans up old snapshots across all games and every
// branch. With applyDefaultToAll, it first sets every game's retention
// limit to the global default (so the cleanup uses the new limit). Returns
// how many snapshots were removed and the disk space freed.
func (s *Server) handlePruneSnapshots(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ApplyDefaultToAll bool `json:"applyDefaultToAll"`
	}
	_ = readJSON(r, &body)

	if body.ApplyDefaultToAll {
		settings, err := s.Daemon.Store.GetSettings()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		limit := settings.DefaultMaxSnapshots
		manualLimit := settings.DefaultMaxManualSnapshots
		games, err := s.Daemon.Store.ListGames()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, g := range games {
			if g.MaxSnapshots != limit || g.MaxManualSnapshots != manualLimit {
				g.MaxSnapshots = limit
				g.MaxManualSnapshots = manualLimit
				_ = s.Daemon.Store.UpdateGame(g)
			}
		}
	}

	removed, freed, err := s.Daemon.Snapshots.PruneAllGames()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Daemon.Log.Log("success", fmt.Sprintf("snapshot cleanup: removed %d snapshot(s), freed %.1f MB", removed, float64(freed)/(1<<20)))
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed, "freedBytes": freed})
}

func (s *Server) handleTrackGame(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string `json:"name"`
		SavePath string `json:"savePath"`
		AppID    string `json:"appId"`
		// ExePath: the game's program, when it was picked by it.
		ExePath string `json:"exePath"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Name == "" || body.SavePath == "" {
		writeError(w, http.StatusBadRequest, "name and savePath are required")
		return
	}

	game, err := s.Daemon.TrackGameContext(r.Context(), store.Game{Name: body.Name, SavePath: body.SavePath, AppID: body.AppID, ExePath: body.ExePath})
	if err != nil {
		// Duplicates (id or path) are conflicts; anything else the daemon
		// rejects is bad input.
		status := http.StatusBadRequest
		if errors.Is(err, store.ErrGamePathOwned) || errors.Is(err, store.ErrPathClaimBusy) || errors.Is(err, store.ErrOwnershipClaimsChanged) ||
			strings.Contains(err.Error(), "already track") ||
			strings.Contains(err.Error(), "already exists") {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, s.gamePayload(game))
}

func (s *Server) handleUpdateGame(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	game, err := s.Daemon.Store.GetGame(gameID)
	if err != nil {
		writeError(w, notFoundToStatus(err), err.Error())
		return
	}

	oldSavePath := game.SavePath
	oldAutoSync := game.AutoSync
	oldIgnore := s.Daemon.IgnoreText(game)
	oldAppID := game.AppID
	oldName := game.Name
	if err := readJSON(r, &game); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	game.ID = gameID // id is not client-mutable

	// A rename is checked as the app checks it: an empty name, or one with a
	// line break pasted into it, was stored as sent. The ID above stays, so
	// sync, snapshots and cloud copies carry on under it; the name is only
	// what this device calls the game.
	if game.Name != oldName {
		name, err := store.CleanGameName(game.Name)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		game.Name = name
	}

	// A changed save path is validated exactly as a fresh track is. This
	// decoded straight into the stored game and wrote it back, so a path that
	// tracking would refuse — a profile root, a drive root, one that does not
	// exist — could be set here instead, and every guard downstream assumes
	// the paths it is handed came past that check. It is how a game comes to
	// be tracked at a whole home folder despite the track-time refusal.
	//
	// Only when it actually changes: re-validating an unchanged path would
	// reject the game against itself as a duplicate, and would start failing
	// edits to a game whose folder went missing.
	if game.SavePath != oldSavePath {
		abs, err := s.Daemon.ValidateSavePath(game.SavePath)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		game.SavePath = abs
	}
	// A combined path+exclusion change would rebase agreement from a new
	// path before admission. Refuse rather than claim old lineage for new
	// save bytes; a safe combined transition needs a separate explicit design.
	if game.SavePath != oldSavePath && s.Daemon.IgnoreText(game) != oldIgnore {
		writeError(w, http.StatusConflict, "Change save location and sync exclusions separately.")
		return
	}
	// Cover art: a user-set custom URL is always kept. An empty cover, or
	// a previously auto-generated Steam cover, is (re)derived from the
	// AppID — so changing the AppID refreshes the art.
	if game.CoverURL == "" || isSteamCover(game.CoverURL) {
		game.CoverURL = daemon.SteamCoverURL(game.AppID)
	}
	// A changed App ID is a request to look the art up again, and the miss
	// cache must not veto it. A cover that failed to load once — a blip, a
	// number typed wrong and corrected a minute later — was remembered as
	// "no art" for six hours, and nothing the person did with the field could
	// shorten that. Typing a new ID now means the next request actually asks.
	if game.AppID != oldAppID && game.AppID != "" {
		forgetCoverMiss(game.AppID)
	}

	if s.Daemon.IgnoreText(game) != oldIgnore {
		// The merge bases were computed over a save that included files the
		// new rules exclude, so neither device could ever match them again —
		// which reads as permanent divergence and prompts a conflict on every
		// sync, over files nobody is syncing. The next sync re-establishes
		// agreement over the new view.
		// Rebased, not cleared. The stored base was a hash of a save that
		// included files the new rules exclude, so neither device can match it
		// again — but the two DID agree a moment ago, and taking files out of
		// consideration leaves them still agreeing on what remains. Writing
		// today's filtered hash says exactly that.
		//
		// Clearing it instead would drop conflict detection onto its
		// mtime-based fallback, where a device that merely RECEIVED files in
		// the last sync looks freshly modified — and the first sync after
		// adding an exclusion would prompt about a divergence that does not
		// exist.
		if err := s.Daemon.Store.RebaseAgreedHashesForGame(gameID,
			s.Daemon.P2P.Sync.FilteredContentHash(gameID, game)); err != nil {
			s.Daemon.Log.Log("warn", fmt.Sprintf(
				"could not reset sync agreement for %q after its exclusions changed: %v", game.Name, err))
		}
		// The last-snapshot hash too, for exactly the same reason: it was
		// recorded over the old view, and the sync engine compares against it
		// to decide whether the save holds changes a pull would overwrite. A
		// value that can never match again makes that check fire on every
		// pull. Restated in the new view when the save provably has not
		// changed since that snapshot, and cleared otherwise, which disables
		// the check until the next snapshot re-records it — the safe
		// direction (daemon.LastSnapshotHashUnder).
		game.LastManifestHash = s.Daemon.LastSnapshotHashUnder(game, oldIgnore)
	}

	if game.SavePath != oldSavePath {
		done, ok := s.acquireRootTopology(w, r, gameID)
		if !ok {
			return
		}
		defer done()
	}
	save := s.Daemon.Store.UpdateGameContext
	if game.SavePath != oldSavePath {
		was := game
		was.SavePath = oldSavePath
		save = func(ctx context.Context, g store.Game) error { return s.Daemon.ChangeSaveFolder(ctx, was, g) }
	}
	if err := save(r.Context(), game); err != nil {
		status := notFoundToStatus(err)
		if errors.Is(err, store.ErrPathClaimBusy) || errors.Is(err, store.ErrOwnershipClaimsChanged) || errors.Is(err, store.ErrGamePathOwned) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	if game.AutoSync != oldAutoSync {
		if err := s.Daemon.SetAutoSync(gameID, game.AutoSync); err != nil {
			writeError(w, notFoundToStatus(err), err.Error())
			return
		}
	}
	if game.Name != oldName {
		s.Daemon.Log.Log("info", fmt.Sprintf("renamed %q to %q on this device", oldName, game.Name))
	}

	// Re-watch if the save location or autoSync flag changed.
	if game.SavePath != oldSavePath || game.AutoSync != oldAutoSync {
		s.Daemon.Watcher.Unwatch(gameID)
		if game.AutoSync {
			s.Daemon.RewatchGame(gameID)
		}
	}

	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, s.gamePayload(game))
}

// isSteamCover reports whether a cover URL is an auto-generated Steam CDN
// header image (as opposed to a user's custom cover).
func isSteamCover(url string) bool {
	return strings.Contains(url, "steamstatic.com/steam/apps/")
}

// handleReloadWatchers makes this daemon re-read the games table and bring
// its watch list back in line with it.
//
// The CLI writes the database directly rather than talking to a running
// daemon, so `opensave add` on a machine where the app is already running
// leaves the new game tracked but unwatched — no auto-snapshots and no
// auto-sync until a restart, with nothing to indicate it. The CLI posts here
// after any change so the running process notices straight away.
func (s *Server) handleReloadWatchers(w http.ResponseWriter, r *http.Request) {
	started, stopped := s.Daemon.ResyncWatchers()
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]any{
		"started": started, "stopped": stopped,
	})
}

func (s *Server) handleUntrackGame(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	if err := s.Daemon.UntrackGame(gameID); err != nil {
		writeError(w, notFoundToStatus(err), err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// handleBulkUntrack untracks several games in one request: the selection a
// user makes to clear wrongly-tracked entries, or — with {"all": true} — a
// full reset before re-adding from the correct locations. Like single
// untrack, this is non-destructive to save data: it removes games from the
// tracked list (and tombstones them so peers don't bounce them back) while
// leaving every snapshot backup on disk. Missing/already-gone ids are
// skipped, so the count reflects what was actually untracked.
func (s *Server) handleBulkUntrack(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
		All bool     `json:"all"`
	}
	_ = readJSON(r, &body) // empty body untracks nothing

	ids := body.IDs
	if body.All {
		games, err := s.Daemon.Store.ListGames()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		ids = make([]string, 0, len(games))
		for _, g := range games {
			ids = append(ids, g.ID)
		}
	}

	untracked := 0
	for _, id := range ids {
		if err := s.Daemon.UntrackGame(id); err != nil {
			s.Daemon.Log.Log("warn", fmt.Sprintf("bulk untrack %q failed: %v", id, err))
			continue
		}
		untracked++
	}
	if untracked > 0 {
		s.BroadcastGamesUpdate()
	}
	writeJSON(w, http.StatusOK, map[string]int{"untracked": untracked})
}

// handleLinkGame merges another tracked game into {gameId}: it records the
// other game's id as an alias of this one and removes the other entry, so
// peer syncs addressed to either id land on this game. The manual
// counterpart to App ID matching, for the same title tracked under different
// names on two PCs. Save data on disk is untouched.
func (s *Server) handleLinkGame(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	var body struct {
		Alias string `json:"alias"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Alias == "" {
		writeError(w, http.StatusBadRequest, "alias is required")
		return
	}
	if err := s.Daemon.LinkGames(gameID, body.Alias); err != nil {
		writeError(w, notFoundToStatus(err), err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]string{"canonical": gameID, "alias": body.Alias})
}

// handleListAliases returns the games linked into {gameId}, carrying the
// merged game's name and save path so the UI can show something meaningful
// instead of a bare id.
func (s *Server) handleListAliases(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	rows, err := s.Daemon.Store.ListGameAliasDetails(gameID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]string, 0, len(rows))
	for _, a := range rows {
		out = append(out, map[string]string{
			"id":       a.AliasID,
			"name":     a.Name,
			"savePath": a.SavePath,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleUnlinkGame removes a single alias link from {gameId}.
func (s *Server) handleUnlinkGame(w http.ResponseWriter, r *http.Request) {
	aliasID := chi.URLParam(r, "aliasId")
	if err := s.Daemon.UnlinkGame(aliasID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *Server) handleCreateSnapshot(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	var body struct {
		Comment string `json:"comment"`
	}
	_ = readJSON(r, &body) // empty body is fine

	snap, err := s.Daemon.SnapshotWithBaseline(gameID, body.Comment, false)
	if err != nil {
		writeError(w, notFoundToStatus(err), err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	var body struct {
		SnapshotID string `json:"snapshotId"`
	}
	if err := readJSON(r, &body); err != nil || body.SnapshotID == "" {
		writeError(w, http.StatusBadRequest, "snapshotId is required")
		return
	}

	snap, err := s.Daemon.Snapshots.Restore(gameID, body.SnapshotID)
	if err != nil {
		writeError(w, notFoundToStatus(err), err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	s.Daemon.P2P.Sync.RecordActivity(store.ActivityEvent{GameID: gameID, Kind: store.ActivityRestored,
		Detail: fmt.Sprintf("%s|%s", snap.ID, snap.Timestamp)})
	s.Daemon.SyncSoon(gameID)
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleCreateBranch(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	// copyCurrentSave defaults to true when the field is absent: a caller that
	// does not express a preference gets the branch that keeps their save,
	// never the one that empties the folder on first switch.
	body := struct {
		Name            string `json:"name"`
		CopyCurrentSave *bool  `json:"copyCurrentSave"`
	}{}
	if err := readJSON(r, &body); err != nil || body.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	copyCurrentSave := body.CopyCurrentSave == nil || *body.CopyCurrentSave

	clean, err := s.Daemon.Snapshots.CreateBranch(gameID, body.Name, copyCurrentSave)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]string{"name": clean})
}

func (s *Server) handleSwitchBranch(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &body); err != nil || body.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	if err := s.Daemon.SwitchBranch(gameID, body.Name); err != nil {
		writeError(w, notFoundToStatus(err), err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// handleDeleteSnapshot removes a single snapshot (metadata + zip).
func (s *Server) handleDeleteSnapshot(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	snapshotID := chi.URLParam(r, "snapshotId")
	freed, err := s.Daemon.Snapshots.DeleteSnapshot(gameID, snapshotID)
	if err != nil {
		writeError(w, notFoundToStatus(err), err.Error())
		return
	}
	s.Daemon.Log.Log("info", fmt.Sprintf("deleted snapshot %s (%.1f MB)", snapshotID, float64(freed)/(1<<20)))
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]any{"freedBytes": freed})
}

// handleEditSnapshot pins, unpins or re-notes a snapshot. Fields left out of
// the body are left as they are: {"pinned": true} does not clear the note.
func (s *Server) handleEditSnapshot(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	snapshotID := chi.URLParam(r, "snapshotId")
	var body struct {
		Pinned *bool   `json:"pinned"`
		Note   *string `json:"note"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Pinned == nil && body.Note == nil {
		writeError(w, http.StatusBadRequest, `nothing to change: send "pinned", "note" or both`)
		return
	}
	snap, err := s.Daemon.Snapshots.EditSnapshot(gameID, snapshotID, snapshot.SnapshotEdit{Pinned: body.Pinned, Note: body.Note})
	if err != nil {
		status := notFoundToStatus(err)
		if errors.Is(err, snapshot.ErrInvalidEdit) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}
	if body.Pinned != nil {
		verb := "unpinned"
		if *body.Pinned {
			verb = "pinned"
		}
		s.Daemon.Log.Log("info", fmt.Sprintf("%s snapshot %s", verb, snapshotID))
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, snap)
}

// maxPause bounds a timed pause. Longer than this is "until I resume", which
// has its own option; a pause of days set by a typo is saves not syncing for
// days without anyone meaning it.
const maxPause = 24 * time.Hour

// collectionStatus maps a collection error to its HTTP status.
func collectionStatus(err error) int {
	if errors.Is(err, store.ErrInvalidCollection) {
		return http.StatusBadRequest
	}
	return notFoundToStatus(err)
}

// broadcastCollections sends every collection to the dashboards after a change.
func (s *Server) broadcastCollections() {
	if all, err := s.Daemon.Store.ListCollections(); err == nil {
		s.Hub.Broadcast("collections-update", all)
	}
}

func (s *Server) handleListCollections(w http.ResponseWriter, r *http.Request) {
	all, err := s.Daemon.Store.ListCollections()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, all)
}

func (s *Server) handleCreateCollection(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c, err := s.Daemon.Store.CreateCollection(body.Name)
	if err != nil {
		writeError(w, collectionStatus(err), err.Error())
		return
	}
	s.broadcastCollections()
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleRenameCollection(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Daemon.Store.RenameCollection(chi.URLParam(r, "id"), body.Name); err != nil {
		writeError(w, collectionStatus(err), err.Error())
		return
	}
	s.broadcastCollections()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *Server) handleDeleteCollection(w http.ResponseWriter, r *http.Request) {
	if err := s.Daemon.Store.DeleteCollection(chi.URLParam(r, "id")); err != nil {
		writeError(w, collectionStatus(err), err.Error())
		return
	}
	s.broadcastCollections()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// handleSetInCollection puts a game in a collection, or takes it out with
// {"in": false}.
func (s *Server) handleSetInCollection(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GameID string `json:"gameId"`
		In     *bool  `json:"in"`
	}
	if err := readJSON(r, &body); err != nil || body.GameID == "" {
		writeError(w, http.StatusBadRequest, `say which game: {"gameId": "…", "in": true|false}`)
		return
	}
	in := body.In == nil || *body.In
	if err := s.Daemon.Store.SetInCollection(chi.URLParam(r, "id"), body.GameID, in); err != nil {
		writeError(w, collectionStatus(err), err.Error())
		return
	}
	s.broadcastCollections()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// handleStorage reports where snapshot space goes and what clean-up would free.
func (s *Server) handleStorage(w http.ResponseWriter, r *http.Request) {
	report, err := s.Daemon.Storage()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// handleRepairSnapshots puts back, from the cloud, the damaged snapshots
// that have a whole copy there.
func (s *Server) handleRepairSnapshots(w http.ResponseWriter, r *http.Request) {
	report, err := s.Daemon.RepairSnapshots(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, report)
}

// handleForgetDamaged removes from the history the snapshots that cannot be
// restored.
func (s *Server) handleForgetDamaged(w http.ResponseWriter, r *http.Request) {
	removed, err := s.Daemon.ForgetDamagedSnapshots()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed})
}

// handleActivity is the activity page's timeline and each game's standing:
// ?before=<ms> for older items, ?game=<id> for one game's, ?limit=<n>.
func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	report, err := s.Daemon.Activity(before, q.Get("game"), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// handleEmptiedList lists the games held back because their save was emptied
// here.
func (s *Server) handleEmptiedList(w http.ResponseWriter, r *http.Request) {
	list, err := s.Daemon.EmptiedSaves()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// handleEmptiedAnswer answers for one: {"answer": "delete"} sends the deletion
// on to the other devices, {"answer": "restore"} puts the files back.
func (s *Server) handleEmptiedAnswer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Answer string `json:"answer"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.Daemon.AnswerEmptied(chi.URLParam(r, "gameId"), body.Answer)
	switch {
	case errors.Is(err, daemon.ErrNotEmptied):
		writeError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		writeError(w, notFoundToStatus(err), err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, res)
}

// handleCompact has older snapshots share the files they have in common now,
// rather than at the next pass in the background.
func (s *Server) handleCompact(w http.ResponseWriter, r *http.Request) {
	res, err := s.Daemon.CompactSnapshots(r.Context(), 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleSnapshotAll takes a snapshot of every tracked game.
func (s *Server) handleSnapshotAll(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Comment string `json:"comment"`
	}
	_ = readJSON(r, &body) // an empty body is fine: the default comment
	if strings.TrimSpace(body.Comment) == "" {
		body.Comment = "Snapshot of every game"
	}
	writeJSON(w, http.StatusOK, s.Daemon.SnapshotAll(body.Comment))
}

// handleTransfers lists what is moving between this device and others now,
// and what moved recently.
func (s *Server) handleTransfers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.transfers.Now())
}

func (s *Server) handleSyncPauseStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Daemon.SyncPauseStatus())
}

// handleSyncPause pauses syncing: {"minutes": n} for a while, or
// {"untilRestart": true} until resumed or the app restarts.
func (s *Server) handleSyncPause(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Minutes      int  `json:"minutes"`
		UntilRestart bool `json:"untilRestart"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	dur := time.Duration(body.Minutes) * time.Minute
	switch {
	case body.UntilRestart && body.Minutes != 0:
		writeError(w, http.StatusBadRequest, `give "minutes" or "untilRestart", not both`)
		return
	case body.UntilRestart:
		dur = 0
	case body.Minutes <= 0:
		writeError(w, http.StatusBadRequest, `say how long: "minutes" (1 to 1440) or "untilRestart": true`)
		return
	case dur > maxPause:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("a pause can last at most %d minutes; to pause with no end, use untilRestart", int(maxPause.Minutes())))
		return
	}
	writeJSON(w, http.StatusOK, s.Daemon.PauseSync(dur))
}

func (s *Server) handleSyncResume(w http.ResponseWriter, r *http.Request) {
	resumed := s.Daemon.ResumeSync()
	st := s.Daemon.SyncPauseStatus()
	writeJSON(w, http.StatusOK, map[string]any{"resumed": resumed, "paused": st.Paused})
}

// handlePreviewRestore says what restoring a snapshot would change, file by
// file, without changing anything.
func (s *Server) handlePreviewRestore(w http.ResponseWriter, r *http.Request) {
	preview, err := s.Daemon.Snapshots.PreviewRestore(chi.URLParam(r, "gameId"), chi.URLParam(r, "snapshotId"))
	if err != nil {
		writeError(w, notFoundToStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

// handleDeleteBranch removes a branch and all its snapshots. The active
// branch and "main" can't be deleted.
func (s *Server) handleDeleteBranch(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	branch := chi.URLParam(r, "branch")
	if branch == "main" {
		writeError(w, http.StatusBadRequest, "the main branch can't be deleted")
		return
	}
	game, err := s.Daemon.Store.GetGame(gameID)
	if err != nil {
		writeError(w, notFoundToStatus(err), err.Error())
		return
	}
	if branch == game.ActiveBranch {
		writeError(w, http.StatusBadRequest, "switch to another branch before deleting this one")
		return
	}
	removed, freed := s.Daemon.Snapshots.DeleteBranch(gameID, branch)
	s.Daemon.Log.Log("info", fmt.Sprintf("deleted branch %q of %q (%d snapshot(s), %.1f MB)", branch, game.Name, removed, float64(freed)/(1<<20)))
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed, "freedBytes": freed})
}

func (s *Server) handlePresetScan(w http.ResponseWriter, r *http.Request) {
	// Through the daemon, which runs one scan at a time: the background scan
	// for newly installed games uses the same scanner, and two at once would
	// both be rewriting its name cache.
	found, err := s.Daemon.ScanForSaves()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, found)
}

// handleNewGamesDismiss clears the newly installed games waiting to be
// looked at. They stay remembered, so they are not announced again.
func (s *Server) handleNewGamesDismiss(w http.ResponseWriter, r *http.Request) {
	s.Daemon.DismissNewGames()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// handleSuggestName is a name for a folder or file picked to track, for the
// person to confirm (presets.Scanner.SuggestName). Never an error: an empty
// name just leaves the box for them to fill.
//
// GET /api/suggest-name?path=<folder or file>
func (s *Server) handleSuggestName(w http.ResponseWriter, r *http.Request) {
	name := ""
	if s.Daemon.Scanner != nil {
		name = s.Daemon.Scanner.SuggestName(r.URL.Query().Get("path"))
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": name})
}

// handleAcceptRelocation switches a game whose save folder is missing to the
// same folder on another drive, offered to the user (relocateSuggestion).
// body.path must be the folder offered, so an answer to an older question
// cannot switch to a folder nobody was shown.
func (s *Server) handleAcceptRelocation(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	var body struct {
		Path string `json:"path"`
	}
	if err := readJSON(r, &body); err != nil || body.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	// Not in the middle of a sync, as a folder set by hand is not either.
	done, ok := s.acquireRootTopology(w, r, gameID)
	if !ok {
		return
	}
	defer done()
	if err := s.Daemon.AcceptRelocation(gameID, body.Path); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// handleDismissRelocation answers the offer with "not this one".
func (s *Server) handleDismissRelocation(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "gameId")
	if err := s.Daemon.DismissRelocation(gameID); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.BroadcastGamesUpdate()
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}
