//go:build windows || linux

package main

import (
	"context"
	_ "embed"
	"runtime"
	"sync/atomic"
	"time"

	"fyne.io/systray"
	"github.com/opensave/opensave/internal/syncpause"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// System tray for Windows and Linux.
//
// fyne.io/systray (the maintained getlantern fork) owns a private message
// loop on Windows and speaks pure-Go D-Bus StatusNotifierItem on Linux —
// neither conflicts with the GTK/Win32 main loop Wails owns, so it can run
// in its own goroutine on both platforms.
//
// Not every Linux desktop has a StatusNotifier host (stock GNOME needs an
// extension). trayReady tracks whether the tray actually appeared: closing
// the window only hides to tray when there IS a tray to reopen from —
// otherwise it quits normally, so the app can never become unreachable.

//go:embed build/windows/icon.ico
var trayIconICO []byte

//go:embed build/appicon.png
var trayIconPNG []byte

// trayReady is true once the tray icon is actually up.
var trayReady atomic.Bool

func trayIconBytes() []byte {
	if runtime.GOOS == "windows" {
		return trayIconICO // Windows wants ICO
	}
	return trayIconPNG // Linux StatusNotifier wants PNG
}

// trayRecentLines is how many recent activity lines the tray shows.
const trayRecentLines = 3

// trayRefreshEvery is how often the tray's status and recent activity are
// brought up to date while nothing prompts it sooner.
const trayRefreshEvery = 3 * time.Second

// trayPauseDurations are the pause lengths offered, as the app offers them;
// zero is until resumed. Their labels come from the active trayStrings.
var trayPauseDurations = []time.Duration{15 * time.Minute, time.Hour, 3 * time.Hour, 0}

func pauseLabels(s trayStrings) []string {
	return []string{s.pause15, s.pause1h, s.pause3h, s.pauseUntilResume}
}

// trayMenu holds the items so a language change can relabel them without
// rebuilding the menu (which would drop the click channels).
type trayMenu struct {
	status      *systray.MenuItem
	recent      *systray.MenuItem
	recentItems []*systray.MenuItem
	activity    *systray.MenuItem
	open        *systray.MenuItem
	sync        *systray.MenuItem
	snapshot    *systray.MenuItem
	pause       *systray.MenuItem
	pauseItems  []*systray.MenuItem
	resume      *systray.MenuItem
	quit        *systray.MenuItem
}

func (m *trayMenu) apply(s trayStrings) {
	systray.SetTooltip(s.tooltip)
	m.status.SetTitle(s.statusStarting)
	m.status.SetTooltip(s.statusStartingTip)
	m.recent.SetTitle(s.recentActivity)
	m.recent.SetTooltip(s.recentActivityTip)
	m.activity.SetTitle(s.openActivity)
	m.activity.SetTooltip(s.openActivityTip)
	m.open.SetTitle(s.openApp)
	m.open.SetTooltip(s.openAppTip)
	m.sync.SetTitle(s.syncAll)
	m.sync.SetTooltip(s.syncAllTip)
	m.snapshot.SetTitle(s.snapshotAll)
	m.snapshot.SetTooltip(s.snapshotAllTip)
	m.pause.SetTitle(s.pause)
	m.pause.SetTooltip(s.pauseTip)
	for i, label := range pauseLabels(s) {
		m.pauseItems[i].SetTitle(label)
	}
	m.resume.SetTitle(s.resume)
	m.resume.SetTooltip(s.resumeTip)
	m.quit.SetTitle(s.quit)
	m.quit.SetTooltip(s.quitTip)
}

// startTray runs the system tray in its own goroutine.
//
// The menu answers the questions someone opens it to ask without opening the
// window — is it working, did the last sync go through — and does the things
// wanted in passing: sync now, snapshot everything before something risky,
// pause for a while.
func (a *App) startTray() {
	go systray.Run(func() {
		s := a.trayTexts()
		systray.SetIcon(trayIconBytes())
		systray.SetTitle("OpenSave")
		systray.SetTooltip(s.tooltip)

		statusItem := systray.AddMenuItem(s.statusStarting, s.statusStartingTip)
		statusItem.Disable()
		recentMenu := systray.AddMenuItem(s.recentActivity, s.recentActivityTip)
		recentItems := make([]*systray.MenuItem, trayRecentLines)
		for i := range recentItems {
			recentItems[i] = recentMenu.AddSubMenuItem("", "")
			recentItems[i].Disable()
			recentItems[i].Hide()
		}
		activityItem := recentMenu.AddSubMenuItem(s.openActivity, s.openActivityTip)
		systray.AddSeparator()

		openItem := systray.AddMenuItem(s.openApp, s.openAppTip)
		syncItem := systray.AddMenuItem(s.syncAll, s.syncAllTip)
		snapshotItem := systray.AddMenuItem(s.snapshotAll, s.snapshotAllTip)
		pauseMenu := systray.AddMenuItem(s.pause, s.pauseTip)
		pauseItems := make([]*systray.MenuItem, len(trayPauseDurations))
		for i, label := range pauseLabels(s) {
			pauseItems[i] = pauseMenu.AddSubMenuItem(label, "")
		}
		resumeItem := systray.AddMenuItem(s.resume, s.resumeTip)
		resumeItem.Hide()
		systray.AddSeparator()
		quitItem := systray.AddMenuItem(s.quit, s.quitTip)

		menu := &trayMenu{
			status: statusItem, recent: recentMenu, recentItems: recentItems,
			activity: activityItem, open: openItem, sync: syncItem, snapshot: snapshotItem,
			pause: pauseMenu, pauseItems: pauseItems, resume: resumeItem, quit: quitItem,
		}
		applied := trayStrings{}

		trayReady.Store(true)

		refresh := func() {
			cur := a.trayTexts()
			if cur != applied {
				menu.apply(cur)
				applied = cur
			}
			if a.daemon == nil {
				return
			}
			facts := a.trayFacts()
			status := trayStatusIn(cur, facts)
			statusItem.SetTitle(status)
			systray.SetTooltip("OpenSave — " + status)
			lines := trayRecent(a.daemon.Log.History(), trayRecentLines)
			for i, item := range recentItems {
				if i < len(lines) {
					item.SetTitle(lines[i])
					item.Show()
				} else {
					item.Hide()
				}
			}
			if facts.Pause.Paused {
				pauseMenu.Hide()
				resumeItem.Show()
			} else {
				resumeItem.Hide()
				pauseMenu.Show()
			}
		}

		// Changes to the pause come from anywhere — the window, the CLI, the
		// timer running out — and the menu should not lag behind them.
		prompt := make(chan struct{}, 1)
		if a.daemon != nil {
			a.daemon.P2P.Pause.OnChange(func(syncpause.Status) {
				select {
				case prompt <- struct{}{}:
				default:
				}
			})
		}

		// One goroutine per pause choice, since each item has its own channel.
		for i, item := range pauseItems {
			d := trayPauseDurations[i]
			go func(item *systray.MenuItem) {
				for range item.ClickedCh {
					if a.daemon != nil {
						a.daemon.PauseSync(d)
					}
				}
			}(item)
		}

		go func() {
			ticker := time.NewTicker(trayRefreshEvery)
			defer ticker.Stop()
			refresh()
			for {
				select {
				case <-ticker.C:
					refresh()
				case <-a.trayRefresh:
					refresh()
				case <-prompt:
					refresh()
				case <-openItem.ClickedCh:
					a.showWindow()
				case <-activityItem.ClickedCh:
					a.showWindow()
					wailsruntime.EventsEmit(a.ctx, "navigate", "activity")
				case <-syncItem.ClickedCh:
					if a.daemon != nil {
						go func() {
							ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
							defer cancel()
							a.daemon.P2P.SyncAllGames(ctx)
						}()
					}
				case <-snapshotItem.ClickedCh:
					if a.daemon != nil {
						go func() {
							a.daemon.SnapshotAll(a.trayTexts().snapshotReason)
							select {
							case prompt <- struct{}{}:
							default:
							}
						}()
					}
				case <-resumeItem.ClickedCh:
					if a.daemon != nil {
						a.daemon.ResumeSync()
					}
				case <-quitItem.ClickedCh:
					a.quitFromTray()
				}
			}
		}()
	}, func() { trayReady.Store(false) })
}

// trayFacts gathers what the tray's status line is made from.
func (a *App) trayFacts() trayFacts {
	d := a.daemon
	facts := trayFacts{Pause: d.SyncPauseStatus()}
	games, _ := d.Store.ListGames()
	facts.Games = len(games)
	facts.Conflicts = len(d.P2P.Sync.ActiveConflicts()) + len(d.P2P.Sync.ActiveRootConflicts()) + len(d.P2P.Sync.WaitingThere())
	if a.server != nil {
		names := map[string]string{}
		for _, g := range games {
			names[g.ID] = g.Name
		}
		seen := map[string]bool{}
		for _, t := range a.server.Transfers().Active {
			if !seen[t.GameID] {
				seen[t.GameID] = true
				name := names[t.GameID]
				if name == "" {
					name = t.GameID
				}
				facts.Syncing = append(facts.Syncing, name)
			}
		}
	}
	return facts
}

func (a *App) stopTray() {
	systray.Quit()
}

func (a *App) showWindow() { a.raise() }

// trayGrace is how long a hidden start waits for the tray before giving up
// and showing the window. systray is up within a few hundred milliseconds
// where a host exists; where none does, it never will be, and nobody should
// stare at an empty desktop for long wondering whether the app started.
const trayGrace = 5 * time.Second

// showIfTrayNeverAppears is the safety net for a hidden start.
//
// StartHidden asks Wails not to show the window, on the assumption that the
// tray icon is the way back to it. When that assumption fails — a Linux
// desktop with no StatusNotifier host — a hidden window is an app the person
// has no way to reach, so it is shown after all. Mirrors beforeClose, which
// declines to hide to a tray that is not there.
func (a *App) showIfTrayNeverAppears() {
	deadline := time.Now().Add(trayGrace)
	for time.Now().Before(deadline) {
		if trayReady.Load() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	if a.daemon != nil {
		a.daemon.Log.Log("warn", "started hidden but no tray icon appeared; showing the window so it can be reached")
	}
	a.raise()
}

// beforeClose intercepts the window X button: hide to tray instead of
// quitting, so syncing keeps running in the background. If the tray never
// materialized (Linux DE without a StatusNotifier host), fall through to a
// normal quit — a hidden window with no tray would be unreachable.
func (a *App) beforeClose(ctx context.Context) bool {
	if a.reallyQuit {
		return false // allow shutdown
	}
	if !trayReady.Load() {
		return false // no tray to come back from — quit normally
	}
	// Settings -> General: closing the window quits, as the tray's Quit does.
	if a.daemon != nil {
		if s, err := a.daemon.Store.GetSettings(); err == nil && !s.CloseToTray {
			return false
		}
	}
	a.hidden.Store(true)
	wailsruntime.WindowHide(ctx)
	if a.daemon != nil {
		a.daemon.Log.Log("info", "window hidden to tray; syncing continues in the background")
	}
	return true // prevent close
}
