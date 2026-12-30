package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	opensave "github.com/opensave/opensave"
	"github.com/opensave/opensave/internal/api"
	"github.com/opensave/opensave/internal/changelog"
	"github.com/opensave/opensave/internal/daemon"
	"github.com/opensave/opensave/internal/sysintegration"
	"github.com/opensave/opensave/internal/version"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// AppVersion mirrors internal/version.Version — the single source of
// truth for the app version. Keep wails.json's info.productVersion (which
// drives the Windows executable/installer metadata) in sync with it.
var AppVersion = version.Version

// App is the Wails-bound bridge between the webview frontend and the
// embedded daemon. Methods on it are callable from JS.
type App struct {
	ctx         context.Context
	daemon      *daemon.Daemon
	server      *api.Server
	addr        string
	bootErr     string
	reallyQuit  bool
	updatedFrom string // previous version when this run is the first on a new build
	notifyErr   error  // why desktop notifications cannot be shown, where known (notify_other.go)
	// ready is closed when startup has finished, however it finished. The
	// window loads while startup is still running, and what startup sets —
	// the address, the boot error, the version updated from — is read only
	// after this, never while it is being written (see started).
	ready chan struct{}

	// ui is the classic interface or the new one (interface.go).
	ui *interfaces

	// window remembers the window's size and place (window.go).
	window *windowMemory
	// hidden is whether the window is in the tray.
	hidden atomic.Bool

	// pads reads controllers for the page where the browser engine should not
	// (pads.go).
	pads *padWatcher

	// trayText is the tray's current message catalog entry, picked from the
	// OS language until the window calls SetLocale (tray_i18n.go).
	trayText atomic.Pointer[trayStrings]
	// trayRefresh prompts the tray's own goroutine to relabel its menu.
	trayRefresh chan struct{}
}

// NewApp creates the App shell (daemon boots in startup).
func NewApp() *App {
	a := &App{ready: make(chan struct{}), window: newWindowMemory(""), trayRefresh: make(chan struct{}, 1)}
	a.pads = newPadWatcher(a.tellController)
	s := trayCatalog[resolveTrayLocale("", systemLocaleTag())]
	a.trayText.Store(&s)
	return a
}

// startupWait is how long the window waits for startup before saying it is
// taking too long. Generous: a large library on a cold disk takes a while to
// watch, and every second of it is better spent waiting than showing an error
// that Retry would clear.
var startupWait = 3 * time.Minute

// started waits for startup to finish, and says whether it did in time.
func (a *App) started() bool {
	select {
	case <-a.ready:
		return true
	case <-time.After(startupWait):
		return false
	}
}

// startup boots the daemon + local API server once the webview exists.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	defer close(a.ready)

	// Asked to stop a running OpenSave, and we ARE the only one: there is
	// nothing to stop. Exit without booting a daemon, claiming a port or
	// opening the database — this process was never meant to be the app.
	if quitRequested() {
		a.quitFromTray()
		return
	}
	// Before anything that takes time: the window is shown once its page is in.
	a.hidden.Store(launchedHidden())
	a.window.putBack()
	go a.window.watch(a.lookAtWindow)

	d, err := daemon.New(daemon.Options{})
	if err != nil {
		a.bootErr = err.Error()
		return
	}
	a.daemon = d

	if err := d.Start(); err != nil {
		a.bootErr = err.Error()
		d.Stop()
		return
	}

	// Detect "first run after an update" so the UI can greet with the
	// changelog — this is how users see what's new after a peer-to-peer
	// update, which carries no release notes of its own. A rebuild of the
	// same version (build timestamp changed, version didn't) is not an
	// update worth announcing.
	a.updatedFrom = stampVersionFile(d.Paths.HomeDir)
	if a.updatedFrom == AppVersion {
		a.updatedFrom = ""
	}
	if a.updatedFrom != "" {
		d.Log.Log("success", "OpenSave updated: "+a.updatedFrom+" → "+AppVersion)
	}

	settings, err := d.Store.GetSettings()
	if err != nil {
		a.bootErr = err.Error()
		d.Stop()
		return
	}

	a.server = api.New(d)
	addr, err := a.server.Start(settings.Port)
	if err != nil {
		// Configured port taken (another instance?) — fall back to an
		// ephemeral port; the frontend asks us for the real address.
		addr, err = a.server.Start(0)
		if err != nil {
			a.bootErr = err.Error()
			d.Stop()
			return
		}
	}
	// The listener binds 0.0.0.0 (P2P routes are LAN-reachable), but the
	// webview must dial loopback — "0.0.0.0" is not a connectable host in
	// browsers.
	if _, port, splitErr := net.SplitHostPort(addr); splitErr == nil {
		addr = "127.0.0.1:" + port
	}

	// Self-check: confirm the API is actually connectable on loopback
	// before handing the address to the webview. If something on this
	// machine blocks it (firewall/security software), fail loudly with the
	// reason instead of letting the UI render broken with "Failed to
	// fetch" on every call.
	if conn, dialErr := net.DialTimeout("tcp", addr, 3*time.Second); dialErr != nil {
		a.bootErr = fmt.Sprintf(
			"the app's local service started on %s but this machine blocks connections to it (%v) — check firewall/security software",
			addr, dialErr)
		d.Log.Log("error", a.bootErr)
		return
	} else {
		conn.Close()
	}

	a.addr = addr
	d.Log.Log("info", "desktop app connected to daemon at "+addr)

	a.initNotifications()
	a.startTray()

	// Repair the autostart entry every launch. The entry written by earlier
	// versions launched the bare executable, so every boot brought the
	// window up; and after an update or a move the path it holds can be
	// stale. SetAutostart writes only when the value differs, so on a
	// healthy install this reads one registry value and stops.
	if settings.StartOnBoot {
		if err := sysintegration.SetAutostart(true); err != nil {
			d.Log.Log("warn", "could not refresh the start-with-system entry: "+err.Error())
		}
	} else if sysintegration.AutostartEnabled() {
		// The other direction: something outside the app turned it on. The
		// installer's "start OpenSave when Windows starts" checkbox does
		// exactly this — it writes the entry, being unable to open the
		// database the setting lives in. Adopt it, or Settings would show
		// the switch off while Windows starts the app every morning, and
		// turning it "on" and off again would be the only way to fix it.
		settings.StartOnBoot = true
		if err := d.Store.UpdateSettings(settings); err != nil {
			d.Log.Log("warn", "could not record that start-with-system is on: "+err.Error())
		} else {
			d.Log.Log("info", "start-with-system was switched on outside the app; Settings now agrees")
		}
	}

	// Started hidden, but with nowhere to come back from? Show the window.
	// Not every Linux desktop has a StatusNotifier host, and a hidden window
	// with no tray icon is an app the person cannot reach — the same reason
	// closing the window quits outright when the tray never appeared.
	if launchedHidden() {
		go a.showIfTrayNeverAppears()
	}
}

// onSecondInstanceLaunch fires when OpenSave is launched again while it is
// already running — commonly because closing the window only hides it to the
// tray, so the user thinks it's closed. Rather than spawn a second (blank)
// window, surface the existing one.
func (a *App) onSecondInstanceLaunch(data options.SecondInstanceData) {
	if a.ctx == nil {
		return
	}
	// Unless it was the installer asking us to get out of the way, in which
	// case shut down the way the tray's Quit does rather than being killed
	// with a snapshot half written. See sysintegration.QuitFlag.
	for _, arg := range data.Args {
		if arg == sysintegration.QuitFlag {
			a.quitFromTray()
			return
		}
	}
	a.raise()
}

// raise brings the window up and to the front, from the tray or from being
// minimised. It must not change its size on the way: Wails' un-minimise on
// Windows is "restore", which takes a window filling the screen back to a
// small one, and showing a minimised window restores it there already.
func (a *App) raise() {
	a.hidden.Store(false)
	runtime.WindowShow(a.ctx)
	if goruntime.GOOS != "windows" {
		runtime.WindowUnminimise(a.ctx)
	}
}

// closing is asked before the window closes; true keeps OpenSave running.
func (a *App) closing(ctx context.Context) bool {
	a.lookBeforeItGoes()
	if a.beforeClose(ctx) {
		return true
	}
	a.window.done()
	return false
}

func (a *App) shutdown(ctx context.Context) {
	a.pads.watch(false)
	a.stopTray()
	if a.server != nil {
		a.server.Stop()
	}
	if a.daemon != nil {
		a.daemon.Stop()
	}
}

// AppInfo returns static app metadata for the About dialog / status bar.
func (a *App) AppInfo() map[string]string {
	return map[string]string{
		"name":      "OpenSave",
		"version":   AppVersion,
		"buildTime": strconv.FormatInt(version.BuildTimeMs(), 10),
		"tagline":   "Peer-to-peer game save sync",
		"license":   "MIT",
		"copyright": "© 2026 Siva Prakash, Omar VF & OpenSave contributors",
		"tech":      "Go + Wails",
	}
}

// Changelog returns the embedded CHANGELOG.md for the in-app "What's new"
// view.
func (a *App) Changelog() string {
	return opensave.Changelog
}

// ChangelogReleases returns the changelog parsed into versions and sections,
// so the UI can lay it out instead of showing raw markdown.
func (a *App) ChangelogReleases() []changelog.Release {
	return changelog.Parse(opensave.Changelog)
}

// WhatsNew returns only the releases newer than the version this install was
// updated from — what the first launch after an update should greet with.
// Empty when this isn't the first run on a new build, so the UI has a single
// condition to check rather than reimplementing the comparison.
func (a *App) WhatsNew() []changelog.Release {
	if !a.started() || a.updatedFrom == "" {
		return nil
	}
	return changelog.Since(changelog.Parse(opensave.Changelog), a.updatedFrom)
}

// UpdateGreeting reports the version this install was just updated FROM
// ("" normally) so the UI can announce the update and offer the changelog.
func (a *App) UpdateGreeting() map[string]string {
	if !a.started() {
		return map[string]string{"updatedFrom": ""}
	}
	return map[string]string{"updatedFrom": a.updatedFrom}
}

// DaemonAddr returns the local API address (host:port) or an error string
// if the daemon failed to boot.
//
// It waits for startup to finish. The window asks as soon as it loads, and
// with many games to watch startup is still running then; answering at once
// gave it an empty address, and the first launch after boot failed with
// "can't reach OpenSave's background service at http://" while Retry worked
// (GitHub #17). Bound methods are called asynchronously, so the wait only
// holds the window's first request back until there is an answer to give.
func (a *App) DaemonAddr() map[string]string {
	if !a.started() {
		return map[string]string{"error": "OpenSave's background service is still starting after " +
			startupWait.String() + " — its log (opensave.log in the .opensave folder) says what it is doing"}
	}
	if a.bootErr != "" {
		return map[string]string{"error": a.bootErr}
	}
	return map[string]string{"addr": a.addr}
}

// SelectDirectory opens the native folder picker.
func (a *App) SelectDirectory(title string) string {
	if title == "" {
		title = "Select folder"
	}
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: title})
	if err != nil {
		return ""
	}
	return dir
}

// SelectFile opens the native file picker (executables for game launch).
func (a *App) SelectFile(title string) string {
	if title == "" {
		title = "Select file"
	}
	file, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: title,
		Filters: []runtime.FileFilter{
			{DisplayName: "Programs (*.exe;*.bat)", Pattern: "*.exe;*.bat"},
			{DisplayName: "All files", Pattern: "*.*"},
		},
	})
	if err != nil {
		return ""
	}
	return file
}

// SelectExecutable opens the native file picker for a game's program, in
// dir when that is a folder here.
func (a *App) SelectExecutable(title, dir string) string {
	if title == "" {
		title = "Select program"
	}
	if info, err := os.Stat(dir); dir == "" || err != nil || !info.IsDir() {
		dir = ""
	}
	file, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:            title,
		DefaultDirectory: dir,
		Filters:          programFilters(goruntime.GOOS),
	})
	if err != nil {
		return ""
	}
	return file
}

// programFilters is what the program picker offers, by system. Windows knows
// programs by extension, and launching opens a shortcut or batch file the way
// a double click would. macOS lets an app bundle be chosen as it is, and
// Linux programs have no extension to filter on: there every file is shown,
// since a filter would hide the very file wanted.
func programFilters(goos string) []runtime.FileFilter {
	if goos != "windows" {
		return nil
	}
	return []runtime.FileFilter{
		{DisplayName: "Programs (*.exe;*.bat;*.cmd;*.lnk;*.url)", Pattern: "*.exe;*.bat;*.cmd;*.lnk;*.url"},
		{DisplayName: "All files", Pattern: "*.*"},
	}
}

// SaveThemeFile asks where to keep a theme (lib/customthemes.js
// exportTheme) and writes it there. Returns the path written, or "" when
// the dialog was closed.
func (a *App) SaveThemeFile(name, content string) (string, error) {
	if len(content) > 64*1024 {
		return "", fmt.Errorf("a theme is never that large")
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Export theme",
		DefaultFilename: name,
		Filters:         []runtime.FileFilter{{DisplayName: "OpenSave theme (*.opensave-theme)", Pattern: "*.opensave-theme"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if filepath.Ext(path) == "" {
		path += ".opensave-theme"
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// SelectBackupFile opens the native file picker filtered to .sscb
// backup files (import source).
func (a *App) SelectBackupFile(title string) string {
	if title == "" {
		title = "Select backup file"
	}
	file, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: title,
		Filters: []runtime.FileFilter{
			{DisplayName: "OpenSave backup (*.sscb)", Pattern: "*.sscb"},
			{DisplayName: "All files", Pattern: "*.*"},
		},
	})
	if err != nil {
		return ""
	}
	return file
}

// SelectSaveFile opens the native save dialog (backup export target).
func (a *App) SelectSaveFile(title, defaultName string) string {
	file, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           title,
		DefaultFilename: defaultName,
		Filters: []runtime.FileFilter{
			{DisplayName: "OpenSave backup (*.sscb)", Pattern: "*.sscb"},
		},
	})
	if err != nil {
		return ""
	}
	return file
}

// OpenExternal opens a URL in the system browser (Steam pages, OAuth).
func (a *App) OpenExternal(url string) {
	runtime.BrowserOpenURL(a.ctx, url)
}

// OpenFolder reveals a save location in the system file manager (Explorer,
// Finder, or whatever handles directories on Linux — Dolphin on a Steam Deck).
// Returns an empty string on success, or a message to show the user.
//
// If the path is a file, its containing folder is opened instead, so callers
// can pass a game's save path without caring which it is.
func (a *App) OpenFolder(path string) string {
	dir, problem := revealTargetDir(path)
	if problem != "" {
		return problem
	}

	// Arguments are passed as a slice (never through a shell), so paths
	// containing spaces or shell metacharacters are safe.
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", dir)
	case "darwin":
		cmd = exec.Command("open", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	if err := cmd.Start(); err != nil {
		return "Could not open the file manager: " + err.Error()
	}
	// Explorer exits non-zero even when it succeeded, so the result is
	// deliberately not waited on or inspected.
	go func() { _ = cmd.Wait() }()
	return ""
}

// revealTargetDir works out which directory to show for a tracked save
// location, or returns a message explaining why it can't. Split out from
// OpenFolder so the decision is testable without launching a file manager.
// A save tracked as a single file resolves to its containing folder.
func revealTargetDir(path string) (dir, problem string) {
	if strings.TrimSpace(path) == "" {
		return "", "No save location set for this game."
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", "That folder no longer exists on this device."
		}
		return "", "Could not open the folder: " + err.Error()
	}
	if info.IsDir() {
		return filepath.Clean(path), ""
	}
	return filepath.Dir(filepath.Clean(path)), ""
}

// ShowWindow surfaces the window (un-hides from tray, un-minimises, and
// brings it to the front). Called from the UI when an event needs the
// user's attention, e.g. an incoming pairing request.
func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	a.raise()
}

// Window controls for the custom title bar.
// UserBusy reports whether a full-screen game or presentation has the screen,
// for the frontend to hold back a chime and a window raise. See quiet_*.go.
func (a *App) UserBusy() bool { return userIsBusy() }

// SystemAccent is the accent colour chosen in the operating system, as
// "#rrggbb", or "" where there is none to read (Appearance offers it only
// when there is one).
func (a *App) SystemAccent() string { return systemAccent() }

// Interface says which interface the window shows, "classic" or "new", and
// which this build has: Settings offers the other only when there is one.
func (a *App) Interface() map[string]any {
	return map[string]any{"current": a.ui.Current(), "available": a.ui.Available()}
}

// UseInterface switches the window to the classic or the new interface and
// keeps the choice for the next launch. The window reloads into it; games,
// saves and settings are the same in both (interface.go).
func (a *App) UseInterface(name string) error {
	if err := a.ui.Use(name); err != nil {
		return err
	}
	runtime.WindowReloadApp(a.ctx)
	return nil
}

func (a *App) WindowMinimise() { runtime.WindowMinimise(a.ctx) }
func (a *App) WindowToggleMaximise() {
	runtime.WindowToggleMaximise(a.ctx)
}
func (a *App) WindowClose() { runtime.Quit(a.ctx) }

// quitFromTray quits for good rather than hiding to the tray: the tray's
// Quit, and the installer asking a running copy to get out of the way. Here
// rather than beside the tray because the second happens on every platform —
// defined only where there is a tray, it stopped the Mac app compiling.
func (a *App) quitFromTray() {
	a.reallyQuit = true
	runtime.Quit(a.ctx)
}

var _ = fmt.Sprintf // reserved
