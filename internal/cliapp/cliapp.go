// Package cliapp implements the opensave command-line interface: direct
// offline operations against the local database, plus daemon start for
// headless operation — porting bin/opensave.js.
package cliapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/opensave/opensave/internal/api"
	"github.com/opensave/opensave/internal/daemon"
	"github.com/opensave/opensave/internal/presets"
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
	"github.com/opensave/opensave/internal/syncpause"
	"github.com/opensave/opensave/internal/sysintegration/upnp"
)

// Run dispatches CLI arguments; returns a process exit code.
func Run(args []string) int {
	// Bare `opensave` shows what the system is doing right now. Someone
	// typing the command with no arguments wants to know whether it's
	// working, not to read the manual — that's what --help is for.
	if len(args) == 0 {
		return cmdOverview(nil)
	}

	// `opensave --json` on its own means "the overview, machine-readable" —
	// the flag is documented as working on every command, so it has to work
	// on the default one too.
	if len(args) == 1 && args[0] == "--json" {
		return cmdOverview(args)
	}

	cmd, rest := args[0], args[1:]

	// Asked how a command works, before any command is run: one that does not
	// know --help ignores it and goes ahead. `opensave prune --help` deleted
	// snapshots, and `opensave daemon --help` started a daemon.
	if asksForHelp(rest) {
		return printCommandHelp(cmd)
	}

	// These talk to the running daemon (or manage it) rather than opening the
	// database, so they must not construct a second daemon — doing so would
	// contend for the same SQLite file and the same port.
	switch cmd {
	case "daemon":
		return cmdDaemon(rest)
	case "upnp":
		return cmdUpnp(rest)
	case "sync":
		return cmdSync(rest)
	case "peers":
		return cmdPeers(rest)
	case "pair":
		return cmdPair(rest)
	case "unpair":
		return cmdUnpair(rest)
	case "relay":
		return cmdRelay(rest)
	case "conflicts":
		return cmdConflicts(rest)
	case "resolve":
		return cmdResolve(rest)
	case "relocate":
		return cmdRelocate(rest)
	case "offers":
		return cmdOffers(rest)
	case "backup":
		return cmdBackup(rest)
	case "prune":
		return cmdPrune(rest)
	case "snapshot-delete":
		return cmdSnapshotDelete(rest)
	case "snapshot-pin":
		return cmdSnapshotPin(rest, true)
	case "snapshot-unpin":
		return cmdSnapshotPin(rest, false)
	case "snapshot-note":
		return cmdSnapshotNote(rest)
	case "pause":
		return cmdPause(rest)
	case "resume":
		return cmdResume(rest)
	case "transfers":
		return cmdTransfers(rest)
	case "wrap":
		return cmdWrap(rest)
	case "collection", "collections":
		return cmdCollection(rest)
	case "branch-delete":
		return cmdBranchDelete(rest)
	case "launch":
		return cmdLaunch(rest)
	case "cloud":
		return cmdCloud(rest)
	case "files":
		return cmdFiles(rest)
	case "probe":
		return cmdProbe(rest)
	case "forget":
		return cmdForget(rest)
	case "service":
		return cmdService(rest)
	case "install":
		return cmdInstall(rest)
	case "completion":
		return cmdCompletion(rest)
	case "update":
		return cmdUpdate(rest)
	case "version", "--version", "-v":
		return cmdVersion(rest)
	case "help", "--help", "-h":
		if len(rest) > 0 {
			return printCommandHelp(rest[0])
		}
		printUsage()
		return 0
	}

	d, err := daemon.New(daemon.Options{})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	defer d.Stop()

	// withWatchReload tells an already-running daemon on this machine to
	// re-read the games table, so a change made here takes effect there
	// without waiting for a restart. Best-effort by design: when no daemon is
	// running there is nothing to tell and nothing to report, and failing to
	// reach one must not turn a change that did succeed into an error.
	withWatchReload := func(code int) int {
		if code == 0 {
			_, _ = daemonRequest("POST", "/api/watch/reload", map[string]any{})
		}
		return code
	}

	// Commands below run against a short-lived daemon of our own and write
	// the database directly, so a daemon already running on this machine —
	// the desktop app, or `opensave daemon start` — never hears about the
	// change. Its watch list is built at startup, so a game added here is
	// tracked but watched by nobody: no auto-snapshots, no auto-sync, and no
	// sign of it until the app is restarted. Anything that alters which games
	// exist, where they live, or whether they auto-sync tells it to catch up.
	switch cmd {
	case "scan":
		return cmdScan(d, rest)
	case "add":
		return withWatchReload(cmdAdd(d, rest))
	case "status":
		return cmdStatus(d, rest)
	case "snapshot":
		return cmdSnapshot(d, rest)
	case "rollback":
		return cmdRollback(d, rest)
	case "branch":
		return cmdBranch(d, rest)
	case "checkout":
		return cmdCheckout(d, rest)
	case "remove":
		return withWatchReload(cmdRemove(d, rest))
	case "snapshots":
		return cmdSnapshots(d, rest)
	case "storage":
		return cmdStorage(d, rest)
	case "sessions":
		return cmdSessions(d, rest)
	case "activity":
		return cmdActivity(d, rest)
	case "verify":
		return cmdVerify(d, rest)
	case "emptied":
		return cmdEmptied(d, rest)
	case "snapshot-diff":
		return cmdSnapshotDiff(d, rest)
	case "export":
		return cmdExport(d, rest)
	case "exclude":
		return cmdExclude(d, rest)
	case "link":
		return cmdLink(d, rest)
	case "unlink":
		return cmdUnlinkGame(d, rest)
	case "ignore":
		return cmdIgnore(d, rest)
	case "locations":
		return withWatchReload(cmdLocations(d, rest))
	case "links":
		return cmdLinks(d, rest)
	case "config":
		return cmdConfig(d, rest)
	case "game":
		return withWatchReload(cmdGame(d, rest))
	case "rename":
		return withWatchReload(cmdRename(d, rest))
	case "scanpath":
		return cmdScanPath(d, rest)
	case "untrack-all":
		return withWatchReload(cmdUntrackAll(d, rest))
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", cmd)
		printUsage()
		return 1
	}
}

func runDaemon(args []string) int {
	// -1, not 0, means "not given". 0 is a real request: bind whatever the OS
	// has free. They were the same value before, so `--port 0` — the obvious
	// way to ask for any free port — silently started on the configured one
	// instead.
	port := -1
	for i := 0; i < len(args); i++ {
		if args[i] == "--port" && i+1 < len(args) {
			if args[i+1] == "auto" {
				port = 0
			} else if _, err := fmt.Sscanf(args[i+1], "%d", &port); err != nil || port < 0 || port > 65535 {
				fmt.Fprintf(os.Stderr, "error: --port needs a number from 0 to 65535, or \"auto\"\n")
				return 1
			}
			i++
		}
	}

	d, err := daemon.New(daemon.Options{})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	defer d.Stop()

	if port < 0 {
		settings, err := d.Store.GetSettings()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		port = settings.Port
	}

	if err := d.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	server := api.New(d)
	addr, err := server.Start(port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		// A port clash here is nearly always a second OpenSave, and the raw
		// bind error says nothing about that or about the ways out of it.
		// Or another program answering on 127.0.0.1 at the port, which the
		// listen itself does not notice on Windows (api.ErrLoopbackTaken).
		if isAddrInUse(err) || errors.Is(err, api.ErrLoopbackTaken) {
			fmt.Fprintf(os.Stderr, `
Port %d is already taken — usually the desktop app or another `+"`opensave daemon start`"+`,
sometimes another program.

  opensave daemon status          is one already running?
  opensave daemon start --port auto   use any free port, just this once
  opensave config set port <n>    change it for good (takes effect next start)
`, port)
		}
		return 1
	}
	defer server.Stop()
	// The bound port is persisted by api.Server.Start, so `--port` and the
	// ephemeral fallback both advertise something peers can actually reach.

	// Record the PID so `opensave daemon stop` can find *this* daemon. Only
	// the CLI writes it: the desktop app serves the same API, and stopping it
	// out from under its window would look like a crash.
	pidPath := daemonPIDPath(d.Paths.HomeDir)
	_ = os.WriteFile(pidPath, []byte(fmt.Sprintf("%d", os.Getpid())), 0o666)
	defer os.Remove(pidPath)

	fmt.Printf("OpenSave daemon listening on http://%s\n", addr)
	fmt.Println("Press Ctrl+C to stop.")

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	fmt.Println("\nshutting down...")
	return 0
}

// daemonPIDPath is where a CLI-started daemon records its process id.
func daemonPIDPath(homeDir string) string {
	return filepath.Join(homeDir, "daemon.pid")
}

func cmdUpnp(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: opensave upnp <port> [--delete]")
		return 1
	}
	port := 0
	fmt.Sscanf(args[0], "%d", &port)
	if port <= 0 || port > 65535 {
		fmt.Fprintf(os.Stderr, "invalid port %q\n", args[0])
		return 1
	}
	remove := len(args) > 1 && args[1] == "--delete"

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if remove {
		if err := upnp.Remove(ctx, port); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		fmt.Printf("Removed UPnP mapping for port %d\n", port)
		return 0
	}

	externalIP, err := upnp.Forward(ctx, port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	fmt.Printf("Port %d forwarded via UPnP", port)
	if externalIP != "" {
		fmt.Printf(" — external address %s:%d", externalIP, port)
	}
	fmt.Println()
	return 0
}

func cmdScan(d *daemon.Daemon, args []string) int {
	// Folders holding nothing are hidden by default. They are a fifth of a
	// real machine's results — Steam makes a userdata folder for every game
	// you own whether or not saves go there, and a crack makes one per title
	// it has ever seen — and a listing where most rows are places nothing has
	// ever been written is a listing nobody reads.
	//
	// Every empty folder, without exception. Keeping a title whose folders are
	// all empty was tried, to stop it disappearing from the listing — and it
	// made the filter unpredictable, because some empty rows were hidden and
	// others were not, with nothing on screen to say why. The count below and
	// --all are what make them reachable; a filter that behaves is worth more
	// than one that second-guesses.
	asJSON, args := jsonFlag(args)
	showEmpty := false
	for _, a := range args {
		if a == "--all" {
			showEmpty = true
		}
	}

	settings, err := d.Store.GetSettings()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	found := d.Scanner.Scan(settings.CustomScanPaths)
	found = presets.FilterExcluded(found, settings.ExcludePaths)
	presets.Measure(found)

	total, emptyCount := len(found), presets.CountEmpty(found)
	if !showEmpty {
		found = presets.WithoutEmpty(found)
	}
	// One entry per game, its other folders underneath. A scan finds the same
	// game several times over — different detection passes, so its rows are
	// scattered rather than adjacent — and a flat list leaves working out
	// which of 250 lines are the same title to the reader.
	presets.Group(found)
	groups := presets.Groups(found)

	byType := map[string][][]presets.DiscoveredSave{}
	for _, g := range groups {
		byType[g[0].Type] = append(byType[g[0].Type], g)
	}
	labels := []struct{ kind, title string }{
		{"game", "Games"}, {"emulator", "Emulators"}, {"repack", "Repacks"},
	}

	// The display order, settled once and used by both outputs. `add <n>`
	// resolves against whichever ran last, so JSON and the printed listing
	// have to agree about which result is number n — a script that reads the
	// JSON and then calls `add` would otherwise track a different folder from
	// the one it chose.
	var ordered [][]presets.DiscoveredSave
	var numbered []presets.DiscoveredSave
	for _, l := range labels {
		for _, g := range byType[l.kind] {
			ordered = append(ordered, g)
			numbered = append(numbered, g...)
		}
	}

	// Persist what was shown so `opensave add <n>` means the entry the user is
	// looking at. Re-scanning to resolve the number would be simpler and
	// wrong: the numbering has to survive a save appearing or disappearing
	// between the two commands, and a path retyped by hand from a screen is
	// the papercut this exists to remove.
	saveScanResults(d.Paths.HomeDir, numbered)

	if asJSON {
		if numbered == nil {
			numbered = []presets.DiscoveredSave{} // an empty scan is [], never null
		}
		return emitJSON(numbered)
	}

	if len(numbered) == 0 {
		section("Auto-scan")
		if emptyCount > 0 {
			note(fmt.Sprintf("No saved games found. %s detected hold no files yet.", plural(emptyCount, "folder", "folders")))
			hint("opensave scan --all            show them anyway")
		} else {
			note("No game saves detected.")
		}
		hint("opensave add <name> <path>     track a folder yourself")
		fmt.Println()
		return 0
	}

	header := fmt.Sprintf("Auto-scan %s %s in %s", symDot(), plural(len(found), "save location", "save locations"), plural(len(groups), "game", "games"))
	if hidden := total - len(found); hidden > 0 {
		header += fmt.Sprintf(" %s %d empty hidden", symDot(), hidden)
	}
	section(header)
	n := 0
	for _, l := range labels {
		list := byType[l.kind]
		if len(list) == 0 {
			continue
		}
		fmt.Printf("\n  %s %s\n", faint(strings.ToUpper(l.title)), faint(fmt.Sprintf("(%d)", len(list))))
		for _, g := range list {
			n++
			fmt.Printf("    %s %s\n", accent(fmt.Sprintf("[%d]", n)), bold(g[0].Name))
			fmt.Printf("        %s\n", faint(g[0].SavePath))
			fmt.Printf("        %s\n", faint(scanContents(g[0])))
			for _, m := range g[1:] {
				n++
				fmt.Printf("      %s %s %s\n",
					accent(fmt.Sprintf("[%d]", n)), faint(roleNote(m.Role)), faint(m.SavePath))
				fmt.Printf("           %s\n", faint(scanContents(m)))
			}
		}
	}

	hints := []string{
		"opensave add <number>          track one of these",
		"opensave add <name> <path>     track something else",
	}
	// Only worth saying when the listing actually shows a split save. `add`
	// stays one folder per call — the number you type is the folder you are
	// looking at — so joining them up is a second, explicit step.
	if countRole(found, presets.RoleLocation) > 0 {
		hints = append(hints, "opensave locations add <id> <name> <path>",
			"                               join a game's other folders to it")
	}
	if !showEmpty && emptyCount > 0 {
		hints = append(hints, fmt.Sprintf("opensave scan --all            also show %s", plural(emptyCount, "empty folder", "empty folders")))
	}
	hint(hints...)
	fmt.Println()
	return 0
}

// roleNote labels a folder listed under the game it belongs to. Written for
// someone who did not ask why the same game appears twice, so each says what
// to do about it rather than naming the category.
func roleNote(role string) string {
	switch role {
	case presets.RoleLocation:
		return "part of the same save:"
	case presets.RoleInside:
		return "inside the folder above:"
	case presets.RoleAlternative:
		return "another copy, probably an old install:"
	default:
		return "also:"
	}
}

func countRole(saves []presets.DiscoveredSave, role string) int {
	n := 0
	for _, s := range saves {
		if s.Role == role {
			n++
		}
	}
	return n
}

// scanContents renders one location's size and age: what is in the folder,
// and when the game last wrote to it. Together they are what separates a save
// still in use from one left behind by an install that has moved on.
func scanContents(f presets.DiscoveredSave) string {
	if !f.Measured {
		return "size unknown"
	}
	if f.FileCount == 0 {
		return "empty"
	}
	// The "+" belongs on the number, not after the noun: counting stopped at a
	// cap, so 20000+ files is a floor, not twenty thousand files and a bit.
	plus := ""
	if f.Truncated {
		plus = "+"
	}
	count := fmt.Sprintf("%d%s files", f.FileCount, plus)
	if f.FileCount == 1 && !f.Truncated {
		count = "1 file"
	}
	return fmt.Sprintf("%s %s %s %s last written %s",
		count, symDot(), humanBytes(f.TotalBytes), symDot(), humanAge(f.LatestMtime))
}

// humanAge renders a unix timestamp as a rough age. Rough on purpose: the
// question it answers is "is this folder still in use", and to that a date is
// something you have to do arithmetic on.
func humanAge(unix int64) string {
	if unix <= 0 {
		return "never"
	}
	d := time.Since(time.Unix(unix, 0))
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
	years := d.Hours() / 24 / 365
	if years < 2 {
		return "over a year ago"
	}
	return fmt.Sprintf("%.0f years ago", years)
}

// scanResultsPath is where the last listing is remembered for `add <n>`.
func scanResultsPath(homeDir string) string {
	return filepath.Join(homeDir, "last-scan.json")
}

type scanChoice struct {
	Name     string `json:"name"`
	SavePath string `json:"savePath"`
	AppID    string `json:"appId,omitempty"`
}

func saveScanResults(homeDir string, found []presets.DiscoveredSave) {
	out := make([]scanChoice, 0, len(found))
	for _, f := range found {
		out = append(out, scanChoice{Name: f.Name, SavePath: f.SavePath, AppID: f.AppID})
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return // best effort: the two-argument form still works
	}
	_ = os.WriteFile(scanResultsPath(homeDir), raw, 0o666)
}

func loadScanResults(homeDir string) []scanChoice {
	raw, err := os.ReadFile(scanResultsPath(homeDir))
	if err != nil {
		return nil
	}
	var out []scanChoice
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

func cmdAdd(d *daemon.Daemon, args []string) int {
	// A single numeric argument means "the nth thing the last scan showed".
	// Unambiguous against the two-argument form, so a game genuinely called
	// "3" is still trackable by naming its path.
	if len(args) == 1 {
		n, err := strconv.Atoi(strings.TrimSpace(args[0]))
		if err != nil {
			// A path on its own: named from the path, as the app does when a
			// folder is picked.
			name := ""
			if d.Scanner != nil {
				name = d.Scanner.SuggestName(args[0])
			}
			if name == "" {
				fmt.Fprintln(os.Stderr, "error: nothing in that path says which game it is — give a name: opensave add <name> <path>")
				return 1
			}
			return trackGame(d, name, args[0])
		}
		choices := loadScanResults(d.Paths.HomeDir)
		if len(choices) == 0 {
			fmt.Fprintln(os.Stderr, "error: no scan results to pick from — run `opensave scan` first")
			return 1
		}
		if n < 1 || n > len(choices) {
			fmt.Fprintf(os.Stderr, "error: %d is out of range — the last scan found %s\n", n, plural(len(choices), "location", "locations"))
			return 1
		}
		pick := choices[n-1]
		return trackGame(d, pick.Name, pick.SavePath)
	}

	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: opensave add <name> <path>\n       opensave add <path>     (named from the path)\n       opensave add <number>   (from the last `opensave scan`)")
		return 1
	}
	return trackGame(d, args[0], args[1])
}

// trackGame is the shared tail of both `add` forms, so picking a scan result
// and typing a path by hand cannot drift apart in what they report.
func trackGame(d *daemon.Daemon, name, savePath string) int {
	abs, err := filepath.Abs(savePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	game, err := d.TrackGame(store.Game{Name: name, SavePath: abs})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	success("Now tracking %s", bold(game.Name))
	note("id:   " + game.ID)
	note("path: " + game.SavePath)
	return 0
}

// statusReport is the machine-readable form of the status panel. Named
// fields rather than the raw store rows, so the shape stays a deliberate
// contract instead of whatever the database happens to hold.
type statusReport struct {
	Device string             `json:"device"`
	Games  []statusReportGame `json:"games"`
	Peers  []statusReportPeer `json:"peers"`
	// SyncPause is the running daemon's pause, when there is a daemon.
	SyncPause syncpause.Status `json:"syncPause"`
}

type statusReportGame struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	SavePath     string         `json:"savePath"`
	AppID        string         `json:"appId,omitempty"`
	ActiveBranch string         `json:"activeBranch"`
	AutoSync     bool           `json:"autoSync"`
	Branches     map[string]int `json:"branches"` // branch -> snapshot count
	// Retention budgets. Automatic and manual snapshots are counted
	// separately so a game that auto-saves constantly cannot evict the
	// snapshots the user took on purpose; 0 means unlimited for automatic
	// ones and "keep forever" for manual ones. Reported here because a
	// headless install has no other way to confirm what it just set.
	MaxSnapshots       int `json:"maxSnapshots"`
	MaxManualSnapshots int `json:"maxManualSnapshots"`
	// When this game was last confirmed the same as each paired device's
	// copy: peer id to ISO 8601. A device missing here has never finished a
	// sync of this game.
	LastSyncedWith map[string]string `json:"lastSyncedWith"`
	// The save folder is not there: nothing is watched or synced for the
	// game until it is back, and it is not created again (see
	// daemon.SaveFolderMissing).
	SavePathMissing bool `json:"savePathMissing"`
	// Every save file was deleted here and the game is held back until
	// someone says whether that was meant (daemon.EmptiedSave).
	Emptied *daemon.EmptiedSave `json:"emptied,omitempty"`
	// Play on this device: total time, and when it was last played (ISO
	// 8601, empty when never). See `opensave sessions`.
	PlaytimeMs   int64  `json:"playtimeMs"`
	LastPlayedAt string `json:"lastPlayedAt"`
	// Whether the game is installed on this device: "found", "not-found",
	// or empty when there is no telling (daemon.InstallState).
	Installed string `json:"installed"`
}

type statusReportPeer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"deviceType"`
	Address string `json:"address"`
	Port    int    `json:"port"`
	Status  string `json:"status"`
}

// cmdStatus is the bare-command overview. It took no arguments at all, which
// meant `--json` was accepted and silently ignored — the flag is advertised on
// every command, and a script asking for JSON got a drawn table with box
// characters in it and no error to notice.
func cmdStatus(d *daemon.Daemon, args []string) int {
	asJSON, _ := jsonFlag(args)

	games, err := d.Store.ListGames()
	if err != nil {
		if asJSON {
			return fail(asJSON, err)
		}
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	if asJSON {
		report := statusReport{Games: []statusReportGame{}, Peers: []statusReportPeer{}, SyncPause: runningDaemonPause()}
		if settings, err := d.Store.GetSettings(); err == nil {
			report.Device = settings.DeviceName
		}
		for _, g := range games {
			entry := statusReportGame{
				ID: g.ID, Name: g.Name, SavePath: g.SavePath, AppID: g.AppID,
				ActiveBranch: g.ActiveBranch, AutoSync: g.AutoSync,
				Branches:           map[string]int{},
				MaxSnapshots:       g.MaxSnapshots,
				MaxManualSnapshots: g.MaxManualSnapshots,
				SavePathMissing:    daemon.SaveFolderMissing(g.SavePath),
				Emptied:            emptiedOrNil(d, g.ID),
				Installed:          d.InstallState(g),
			}
			if st, err := d.Store.PlayStatsFor(g.ID); err == nil && st.Sessions > 0 {
				entry.PlaytimeMs = st.PlaytimeMs
				entry.LastPlayedAt = time.UnixMilli(st.LastPlayedMs).UTC().Format(time.RFC3339)
			}
			branches, _ := d.Store.ListBranches(g.ID)
			for _, b := range branches {
				snaps, _ := d.Store.ListSnapshots(g.ID, b)
				entry.Branches[b] = len(snaps)
			}
			entry.LastSyncedWith, _ = d.Store.GameLastSynced(g.ID)
			if entry.LastSyncedWith == nil {
				entry.LastSyncedWith = map[string]string{}
			}
			report.Games = append(report.Games, entry)
		}
		if peers, err := d.Store.ListPeers(); err == nil {
			for _, p := range peers {
				report.Peers = append(report.Peers, statusReportPeer{
					ID: p.ID, Name: p.Name, Type: p.DeviceType,
					Address: p.Address, Port: p.Port, Status: p.Status,
				})
			}
		}
		return emitJSON(report)
	}

	if st := runningDaemonPause(); st.Paused {
		fmt.Printf("%s syncing is paused %s — %s\n\n", accent("Paused:"), describePause(st), faint("opensave resume"))
	}

	if len(games) == 0 {
		section("Tracked games")
		note("Nothing tracked yet.")
		hint("opensave scan", "opensave add <name> <path>")
		fmt.Println()
		return 0
	}

	peers, err := d.Store.ListPeers()
	if err != nil {
		peers = nil
	}

	playing := runningDaemonPlaying()
	relocations := runningDaemonRelocations()
	section(fmt.Sprintf("Tracked games %s %d", symDot(), len(games)))
	for _, g := range games {
		fmt.Printf("  %s %s  %s\n", symBullet(), bold(g.Name), faint(g.ID))
		fmt.Printf("      %s\n", faint(g.SavePath))
		if daemon.SaveFolderMissing(g.SavePath) {
			fmt.Printf("      %s\n", warnText("save folder missing — nothing is watched or synced for it until it is back"))
			if found := relocations[g.ID]; found != "" {
				fmt.Printf("      %s\n", warnText(fmt.Sprintf("the same folder is at %s — use it? (opensave relocate %s use|dismiss)", found, g.ID)))
			}
		}
		if e, held := d.EmptiedSaveOf(g.ID); held && e.State == "held" {
			fmt.Printf("      %s\n", warnText(fmt.Sprintf("every save file in %s was deleted here — not synced until you answer (opensave emptied %s delete|restore)", describeEmptied(e.Locations), g.ID)))
		}
		if d.InstallState(g) == daemon.InstallNotFound {
			fmt.Printf("      %s\n", faint("not found on this device — Steam does not have it, and it is in no folder games are kept in"))
		}
		if since, ok := playing[g.ID]; ok {
			fmt.Printf("      %s\n", accent("playing now")+faint(", since "+since.Local().Format("15:04")))
		} else if st, err := d.Store.PlayStatsFor(g.ID); err == nil && st.Sessions > 0 {
			last := timeAgo(time.UnixMilli(st.LastPlayedMs).UTC().Format("2006-01-02T15:04:05.000Z"), time.Now())
			fmt.Printf("      %s\n", faint(fmt.Sprintf("played %s here, last %s", playLength(st.PlaytimeMs), last)))
		}

		branches, _ := d.Store.ListBranches(g.ID)
		for _, b := range branches {
			snaps, _ := d.Store.ListSnapshots(g.ID, b)
			label := faint(b)
			if b == g.ActiveBranch {
				label = accent(b) + faint(" (active)")
			}
			fmt.Printf("      %s %s\n", padRight(label, 28),
				faint(plural(len(snaps), "snapshot", "snapshots")))
		}
		// One line per paired device: is that device up to date with THIS
		// save? "never" is an answer too — it is the one that explains why
		// a save is not on the other machine.
		if len(peers) > 0 {
			stamps, _ := d.Store.GameLastSynced(g.ID)
			for _, p := range peers {
				when := faint("never synced")
				if ts := stamps[p.ID]; ts != "" {
					when = "synced " + timeAgo(ts, time.Now())
				}
				fmt.Printf("      %s %s\n", padRight(faint(p.Name), 28), when)
			}
		}
		fmt.Println()
	}

	if len(peers) > 0 {
		section("Paired devices")
		t := newTable("device", "type", "address", "status")
		for _, p := range peers {
			status := faint(p.Status)
			if p.Status == "online" {
				status = okText(p.Status)
			}
			t.add(bold(p.Name), faint(p.DeviceType),
				faint(fmt.Sprintf("%s:%d", p.Address, p.Port)), status)
		}
		t.render()
		fmt.Println()
	}
	return 0
}

func cmdSnapshot(d *daemon.Daemon, args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: opensave snapshot <gameId> [comment]\n       opensave snapshot --all [comment]")
		return 1
	}
	if args[0] == "--all" {
		return cmdSnapshotAll(d, args[1:])
	}
	// The comment is every word after the game, so it needs no quotes. A
	// leading -m or --message is taken the way git takes it rather than kept
	// as part of the comment, which is what `snapshot hades -m "before the
	// boss"` produced before: a snapshot titled "-m before the boss".
	words := args[1:]
	if len(words) > 0 && (words[0] == "-m" || words[0] == "--message") {
		words = words[1:]
	}
	comment := strings.Join(words, " ")

	snap, err := d.SnapshotWithBaseline(args[0], comment, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	success("Snapshot %s on branch %s", accent(snap.ID), bold(snap.BranchName))
	note(humanBytes(snap.SizeBytes))
	return 0
}

func cmdRollback(d *daemon.Daemon, args []string) int {
	asJSON, args := jsonFlag(args)
	dryRun := false
	rest := args[:0:0]
	for _, a := range args {
		if a == "--dry-run" || a == "--preview" {
			dryRun = true
			continue
		}
		rest = append(rest, a)
	}
	args = rest
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: opensave rollback <gameId> <snapshotId> [--dry-run] [--json]\n\n"+
			"  --dry-run lists what restoring would change, file by file, and changes nothing.")
		return 1
	}
	if dryRun {
		return printRestorePreview(d, args[0], args[1], asJSON)
	}
	// What the restore leaves alone, counted before: afterwards the files kept
	// are as they were, and the missing ones still missing.
	report, reportErr := d.Snapshots.KeptByRestore(args[0], args[1])
	snap, err := d.Snapshots.Restore(args[0], args[1])
	if err != nil {
		if asJSON {
			return fail(asJSON, err)
		}
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	if asJSON {
		return emitJSON(map[string]any{"restored": snap.ID, "timestamp": snap.Timestamp,
			"kept": report.Kept, "notWritten": report.NotWritten})
	}
	success("Restored %s", accent(snap.ID))
	note("taken " + snap.Timestamp)
	if reportErr == nil {
		if report.Kept > 0 {
			note(fmt.Sprintf("%s that restores leave alone stayed as they were", plural(report.Kept, "file", "files")))
		}
		printLeftOut(args[0], snap.ID, report.NotWritten, false)
	}
	return 0
}

// cmdSnapshotAll snapshots every tracked game — the tray's "Snapshot every
// game now". Exits non-zero when any game could not be snapshotted, so a
// script taken before something risky knows not to go on.
func cmdSnapshotAll(d *daemon.Daemon, args []string) int {
	asJSON, args := jsonFlag(args)
	words := args
	if len(words) > 0 && (words[0] == "-m" || words[0] == "--message") {
		words = words[1:]
	}
	comment := strings.Join(words, " ")
	if comment == "" {
		comment = "Snapshot of every game"
	}
	res := d.SnapshotAll(comment)
	if asJSON {
		emitJSON(res)
	} else {
		success("Took a snapshot of %s", plural(res.Taken, "game", "games"))
		for _, f := range res.Failed {
			fmt.Fprintf(os.Stderr, "  could not snapshot %s: %s\n", f.Name, f.Error)
		}
	}
	if len(res.Failed) > 0 {
		return 1
	}
	return 0
}

// printRestorePreview shows what `rollback` would do without doing it.
func printRestorePreview(d *daemon.Daemon, gameID, snapshotID string, asJSON bool) int {
	preview, err := d.Snapshots.PreviewRestore(gameID, snapshotID)
	if err != nil {
		return fail(asJSON, err)
	}
	if asJSON {
		return emitJSON(preview)
	}
	if preview.Identical() {
		success("Your save already matches %s", accent(snapshotID))
		note("restoring it would change nothing")
	} else if len(preview.Changes) == 0 {
		success("Your save already matches %s, apart from the files a restore leaves alone", accent(snapshotID))
	} else {
		fmt.Printf("Restoring %s would:\n\n", accent(snapshotID))
		verbs := map[string]string{
			snapshot.ChangeModified: "change ",
			snapshot.ChangeRestored: "restore",
			snapshot.ChangeRemoved:  "remove ",
		}
		for _, c := range preview.Changes {
			path := c.Path
			if c.Location != "" {
				path = c.Location + ": " + c.Path
			}
			var sizes string
			switch c.Change {
			case snapshot.ChangeModified:
				sizes = humanBytes(c.CurrentSize) + " -> " + humanBytes(c.SnapshotSize)
			case snapshot.ChangeRestored:
				sizes = humanBytes(c.SnapshotSize)
			default:
				sizes = humanBytes(c.CurrentSize)
			}
			fmt.Printf("  %s  %-40s %s\n", verbs[c.Change], path, faint(sizes))
		}
		fmt.Println()
		note(fmt.Sprintf("%s unchanged. Your current save is snapshotted first, so a restore can be undone.", plural(preview.Unchanged, "file", "files")))
	}
	for _, name := range preview.Unplaced {
		note(fmt.Sprintf("the %q location has no folder on this device; a restore leaves its files out", name))
	}
	if preview.Kept > 0 {
		note(fmt.Sprintf("%s that restores leave alone would stay as they are", plural(preview.Kept, "file", "files")))
	}
	printLeftOut(gameID, snapshotID, preview.NotWrittenFiles, true)
	return 0
}

// leftOutShown is how many files printLeftOut names before it counts the rest.
const leftOutShown = 10

// printLeftOut names the files a restore of snapshotID leaves out — held by
// the snapshot, missing here, and left alone by this device's restore rules —
// and says how to get one back: on its own from the snapshot, or for every
// restore with a ! line in the restore list. would is for a preview.
func printLeftOut(gameID, snapshotID string, files []snapshot.LeftOut, would bool) {
	if len(files) == 0 {
		return
	}
	verb := "were missing, so were not restored"
	if len(files) == 1 {
		verb = "was missing, so was not restored"
	}
	if would {
		verb = "are missing, so would not be restored"
		if len(files) == 1 {
			verb = "is missing, so would not be restored"
		}
	}
	fmt.Println()
	warning("%s that restores leave alone %s:", plural(len(files), "file", "files"), verb)
	for i, f := range files {
		if i == leftOutShown {
			fmt.Printf("    %s\n", faint(fmt.Sprintf("and %d more", len(files)-leftOutShown)))
			break
		}
		name := f.Path
		if f.Location != "" {
			name = f.Location + ": " + f.Path
		}
		fmt.Printf("    %s %s\n", symBullet(), name)
	}
	first := files[0]
	hint(fmt.Sprintf("opensave files %s %s %s   (restore one on its own)", gameID, snapshotID, shellArg(first.ArchivePath())),
		fmt.Sprintf("opensave ignore %s restore add %s   (have every restore write it back)", gameID, shellArg("!"+first.Path)))
}

// shellArg quotes s for a command line when it needs it, in single quotes:
// literal in PowerShell and in sh, where a ! inside double quotes is not.
func shellArg(s string) string {
	plain := s != "" && !strings.HasPrefix(s, "!")
	for _, r := range s {
		if !(r == '.' || r == '_' || r == '-' || r == '/' || r == ':' || r == '+' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			plain = false
			break
		}
	}
	if plain {
		return s
	}
	if strings.Contains(s, "'") {
		return `"` + s + `"`
	}
	return "'" + s + "'"
}

func cmdBranch(d *daemon.Daemon, args []string) int {
	// --empty starts the branch with no save at all, for a fresh run. The
	// default copies the current save, so switching to the new branch never
	// leaves the folder empty by surprise.
	copyCurrentSave := true
	rest := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--empty" {
			copyCurrentSave = false
			continue
		}
		rest = append(rest, a)
	}
	if len(rest) < 2 {
		fmt.Fprintln(os.Stderr, "usage: opensave branch <gameId> <name> [--empty]\n\n"+
			"  Starts from your current save. --empty starts the branch with no\n"+
			"  save, for a fresh run — switching to it clears the save folder\n"+
			"  (your current save is snapshotted first).")
		return 1
	}
	clean, err := d.Snapshots.CreateBranch(rest[0], rest[1], copyCurrentSave)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	if copyCurrentSave {
		success("Created branch %s from your current save.", bold(clean))
	} else {
		success("Created empty branch %s.", bold(clean))
		note("Switching to it clears the save folder; your current save is snapshotted first.")
	}
	return 0
}

func cmdCheckout(d *daemon.Daemon, args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: opensave checkout <gameId> <name>")
		return 1
	}
	if err := d.SwitchBranch(args[0], args[1]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	fmt.Printf("Switched to branch %q\n", args[1])
	return 0
}

func cmdRemove(d *daemon.Daemon, args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: opensave remove <gameId>")
		return 1
	}
	if err := d.UntrackGame(args[0]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	fmt.Printf("No longer tracking %q (snapshot files kept on disk)\n", args[0])
	return 0
}

// isAddrInUse reports whether a listen failure was a port clash. Matched on
// the message rather than syscall.EADDRINUSE so it reads the same on Windows,
// where the equivalent errno has a different name and a different value.
func isAddrInUse(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "address already in use") ||
		strings.Contains(msg, "only one usage of each socket address")
}

// runningDaemonPlaying asks the running daemon which games are being played
// now, and since when; none when there is no daemon to ask.
func runningDaemonPlaying() map[string]time.Time {
	out := map[string]time.Time{}
	raw, err := daemonRequest("GET", "/api/games", nil)
	if err != nil {
		return out
	}
	var games map[string]struct {
		PlayingSince string `json:"playingSince"`
	}
	if json.Unmarshal(raw, &games) != nil {
		return out
	}
	for id, g := range games {
		if at, err := time.Parse(time.RFC3339, g.PlayingSince); err == nil {
			out[id] = at
		}
	}
	return out
}

func emptiedOrNil(d *daemon.Daemon, gameID string) *daemon.EmptiedSave {
	if e, held := d.EmptiedSaveOf(gameID); held {
		return &e
	}
	return nil
}

// runningDaemonRelocations is, per game, the folder the running daemon offers
// for a save folder that is missing (the same path on another drive). Empty
// when no daemon is running: the offer lives there.
func runningDaemonRelocations() map[string]string {
	out := map[string]string{}
	raw, err := daemonRequest("GET", "/api/games", nil)
	if err != nil {
		return out
	}
	var games map[string]struct {
		RelocateSuggestion string `json:"relocateSuggestion"`
	}
	if json.Unmarshal(raw, &games) != nil {
		return out
	}
	for id, g := range games {
		if g.RelocateSuggestion != "" {
			out[id] = g.RelocateSuggestion
		}
	}
	return out
}
