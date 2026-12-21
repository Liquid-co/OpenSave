package cliapp

import (
	"fmt"
	"os"
	"strings"

	"github.com/opensave/opensave/internal/daemon"
	"github.com/opensave/opensave/internal/ignore"
	"github.com/opensave/opensave/internal/store"
)

// Per-game sync exclusions: files inside a tracked folder that should not
// travel between devices, written the way a .gitignore is.

func cmdIgnore(d *daemon.Daemon, args []string) int {
	asJSON, args := jsonFlag(args)
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, ignoreUsage)
		return 1
	}

	gameID := args[0]
	game, err := d.Store.GetGame(gameID)
	if err != nil {
		return fail(asJSON, unknownGameError(d, gameID, err))
	}
	lines := splitPatterns(game.SyncIgnore)

	if len(args) >= 2 {
		switch args[1] {
		case "add":
			if len(args) < 3 {
				fmt.Fprintln(os.Stderr, ignoreUsage)
				return 1
			}
			for _, p := range args[2:] {
				if !containsPattern(lines, p) {
					lines = append(lines, p)
				}
			}
			return saveIgnore(d, asJSON, game.ID, game.Name, lines)

		case "remove":
			if len(args) < 3 {
				fmt.Fprintln(os.Stderr, ignoreUsage)
				return 1
			}
			var kept []string
			for _, existing := range lines {
				drop := false
				for _, p := range args[2:] {
					if strings.EqualFold(strings.TrimSpace(existing), strings.TrimSpace(p)) {
						drop = true
					}
				}
				if !drop {
					kept = append(kept, existing)
				}
			}
			return saveIgnore(d, asJSON, game.ID, game.Name, kept)

		case "clear":
			return saveIgnore(d, asJSON, game.ID, game.Name, nil)

		case "test":
			// Answering "would this file sync?" without waiting to find out on
			// the other device is the difference between a rule someone trusts
			// and one they guess at. Judged by the rules the sync applies —
			// with the settings files the game database names — not the
			// written list alone.
			if len(args) < 3 {
				fmt.Fprintln(os.Stderr, ignoreUsage)
				return 1
			}
			rules := ignore.Parse(d.IgnoreText(game))
			results := map[string]bool{}
			for _, p := range args[2:] {
				results[p] = rules.Match(p)
			}
			if asJSON {
				return emitJSON(results)
			}
			left := leftAloneByRestores(d, game, args[2:])
			section("Would these sync? — " + game.Name)
			for _, p := range args[2:] {
				verdict := "syncs"
				if results[p] {
					verdict = warnText("excluded — will not sync")
				}
				if left[p] {
					verdict += "; a restore leaves it alone"
				} else {
					verdict += "; a restore writes it back"
				}
				field(p, verdict)
			}
			fmt.Println()
			return 0

		case "restore":
			return cmdIgnoreRestore(d, asJSON, game, args[2:])
		}
	}

	// Bare game id: list.
	if asJSON {
		if lines == nil {
			lines = []string{}
		}
		return emitJSON(lines)
	}
	section("Files excluded from syncing — " + game.Name)
	if len(lines) == 0 {
		fmt.Println()
		note("Nothing is excluded; every file in the save folder syncs.")
		fmt.Println()
		return 0
	}
	for _, p := range lines {
		fmt.Println("  " + p)
	}
	fmt.Println()
	note("These files stay on the device that has them. They are still captured in snapshots, and restores leave them as they are.")
	fmt.Println()
	return 0
}

func saveIgnore(d *daemon.Daemon, asJSON bool, gameID, gameName string, lines []string) int {
	game, err := d.Store.GetGame(gameID)
	if err != nil {
		return fail(asJSON, err)
	}
	// The rules the last-snapshot hash was recorded under, as the watcher
	// applies them: with the game database's settings files.
	oldIgnore := d.IgnoreText(game)
	game.SyncIgnore = strings.Join(lines, "\n")

	// Same reset the API performs: the recorded agreement was measured over a
	// save that included files the new rules exclude, and the last-snapshot
	// hash likewise. Leaving them makes the next sync read a divergence that
	// is not there.
	if err := d.Store.RebaseAgreedHashesForGame(gameID,
		d.P2P.Sync.FilteredContentHash(gameID, game)); err != nil {
		d.Log.Log("warn", "could not reset sync agreement after an exclusion change: "+err.Error())
	}
	game.LastManifestHash = d.LastSnapshotHashUnder(game, oldIgnore)

	if err := d.Store.UpdateGame(game); err != nil {
		return fail(asJSON, err)
	}
	if asJSON {
		if lines == nil {
			lines = []string{}
		}
		return emitJSON(lines)
	}
	success("exclusions updated for %q (%s)", gameName, plural(len(lines), "pattern", "patterns"))
	note("Set the same patterns on your other devices — each one applies its own.")
	return 0
}

// leftAloneByRestores says, for each path, whether a restore of the game
// leaves it alone (daemon.RestoreIgnoreText). A save that is one file is the
// save, and is always written back.
func leftAloneByRestores(d *daemon.Daemon, game store.Game, paths []string) map[string]bool {
	out := map[string]bool{}
	if info, err := os.Stat(game.SavePath); err == nil && !info.IsDir() {
		return out
	}
	rules := ignore.Parse(d.RestoreIgnoreText(game))
	for _, p := range paths {
		out[p] = rules.Match(p)
	}
	return out
}

// cmdIgnoreRestore is `opensave ignore <gameId> restore ...`: the restore
// list, which adjusts what a restore on this device leaves alone.
func cmdIgnoreRestore(d *daemon.Daemon, asJSON bool, game store.Game, args []string) int {
	lines := splitPatterns(game.RestoreIgnore)
	if len(args) == 0 {
		if asJSON {
			if lines == nil {
				lines = []string{}
			}
			return emitJSON(lines)
		}
		section("What restores leave alone — " + game.Name)
		fmt.Println()
		if len(lines) == 0 {
			note("No restore list: a restore leaves alone exactly the files that do not sync.")
		} else {
			for _, p := range lines {
				fmt.Println("  " + p)
			}
			fmt.Println()
			note("Read after the files that do not sync: a pattern adds files a restore leaves alone, and a line starting with ! makes restores write that file back.")
		}
		fmt.Println()
		return 0
	}
	switch args[0] {
	case "add":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, ignoreUsage)
			return 1
		}
		for _, p := range args[1:] {
			if !containsPattern(lines, p) {
				lines = append(lines, p)
			}
		}
		return saveRestoreIgnore(d, asJSON, game.ID, game.Name, lines)
	case "remove":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, ignoreUsage)
			return 1
		}
		var kept []string
		for _, existing := range lines {
			drop := false
			for _, p := range args[1:] {
				if strings.EqualFold(strings.TrimSpace(existing), strings.TrimSpace(p)) {
					drop = true
				}
			}
			if !drop {
				kept = append(kept, existing)
			}
		}
		return saveRestoreIgnore(d, asJSON, game.ID, game.Name, kept)
	case "clear":
		return saveRestoreIgnore(d, asJSON, game.ID, game.Name, nil)
	case "test":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, ignoreUsage)
			return 1
		}
		left := leftAloneByRestores(d, game, args[1:])
		if asJSON {
			return emitJSON(left)
		}
		section("Would a restore leave these alone? — " + game.Name)
		for _, p := range args[1:] {
			if left[p] {
				field(p, "left alone")
			} else {
				field(p, "written back")
			}
		}
		fmt.Println()
		return 0
	}
	fmt.Fprintln(os.Stderr, ignoreUsage)
	return 1
}

// saveRestoreIgnore stores a game's restore list. Nothing else is touched:
// what restores leave alone takes no part in syncing or in the last-snapshot
// hash, so unlike saveIgnore there is no agreement to rebase.
func saveRestoreIgnore(d *daemon.Daemon, asJSON bool, gameID, gameName string, lines []string) int {
	game, err := d.Store.GetGame(gameID)
	if err != nil {
		return fail(asJSON, err)
	}
	game.RestoreIgnore = strings.Join(lines, "\n")
	if err := d.Store.UpdateGame(game); err != nil {
		return fail(asJSON, err)
	}
	if asJSON {
		if lines == nil {
			lines = []string{}
		}
		return emitJSON(lines)
	}
	success("restore list updated for %q (%s)", gameName, plural(len(lines), "pattern", "patterns"))
	return 0
}

func splitPatterns(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, strings.TrimSpace(line))
	}
	return out
}

func containsPattern(lines []string, p string) bool {
	for _, existing := range lines {
		if strings.EqualFold(strings.TrimSpace(existing), strings.TrimSpace(p)) {
			return true
		}
	}
	return false
}

const ignoreUsage = `usage:
  opensave ignore <gameId>                     List a game's excluded files
  opensave ignore <gameId> add <pattern>...    Stop syncing files matching a pattern
  opensave ignore <gameId> remove <pattern>... Sync them again
  opensave ignore <gameId> clear               Remove every pattern
  opensave ignore <gameId> test <path>...      Check whether a path would sync
  opensave ignore <gameId> restore             List what restores also leave alone
  opensave ignore <gameId> restore add|remove <pattern>...
                                               Change it: a pattern is left alone
                                               by restores, a !pattern written back
  opensave ignore <gameId> restore clear       Leave alone just what does not sync
  opensave ignore <gameId> restore test <path>...
                                               Check whether a restore leaves a path alone

Some games keep their save and their device-specific settings in the same
folder, where syncing the settings can break the game on the other machine.
Patterns are written like a .gitignore:

  Config.gs        a file of that name, at any depth
  /Config.gs       only at the top of the save folder
  *.log            by extension
  logs/            a folder and everything in it
  !keep.log        an exception to an earlier pattern

Matching ignores case. Set the same patterns on your other devices — each
applies its own, and a device without them is unaffected.

Excluded files are still captured in snapshots, and restores leave them as
they are: a rollback never deletes or overwrites one. Restore one on its own
with "opensave files <gameId> <snapId> <path>".

The restore list changes that for restores on this device only. A pattern
there is left alone by restores even if it syncs; a line starting with !
makes restores write that file back, including a save taken from the cloud,
which writes the other device's copy.`
