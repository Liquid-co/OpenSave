package main

import "strings"

// The tray's small message catalog. English is the source of truth, as in
// frontend/src/locales/en.json: any locale missing a string falls back to it.
// The window tells the Go side which language it picked through SetLocale;
// before that, the tray follows the operating system's language.
type trayLocale string

const (
	trayEn     trayLocale = "en"
	trayZhHans trayLocale = "zh-Hans"
	trayZhHant trayLocale = "zh-Hant"
)

type trayStrings struct {
	tooltip           string
	statusStarting    string
	statusStartingTip string
	recentActivity    string
	recentActivityTip string
	openActivity      string
	openActivityTip   string
	openApp           string
	openAppTip        string
	syncAll           string
	syncAllTip        string
	snapshotAll       string
	snapshotAllTip    string
	pause             string
	pauseTip          string
	pause15           string
	pause1h           string
	pause3h           string
	pauseUntilResume  string
	resume            string
	resumeTip         string
	quit              string
	quitTip           string
	snapshotReason    string

	conflictOne       string
	conflictMany      string
	pausedUntilResume string
	pausedWithTime    string
	syncingOne        string
	syncingMany       string
	noneTracked       string
	watchingOne       string
	watchingMany      string
	hoursLeft         string
	hoursMinutesLeft  string
	underMinuteLeft   string
	minutesLeft       string
}

var trayCatalog = map[trayLocale]trayStrings{
	trayEn: {
		tooltip:           "OpenSave — game save sync",
		statusStarting:    "Starting…",
		statusStartingTip: "Where your saves stand",
		recentActivity:    "Recent activity",
		recentActivityTip: "The last few things that happened",
		openActivity:      "Open Activity",
		openActivityTip:   "See everything that happened",
		openApp:           "Open OpenSave",
		openAppTip:        "Show the OpenSave window",
		syncAll:           "Sync all games",
		syncAllTip:        "Sync every tracked game now",
		snapshotAll:       "Snapshot every game now",
		snapshotAllTip:    "Take a snapshot of every tracked game",
		pause:             "Pause syncing",
		pauseTip:          "Stop syncing for a while; snapshots are still taken",
		pause15:           "For 15 minutes",
		pause1h:           "For 1 hour",
		pause3h:           "For 3 hours",
		pauseUntilResume:  "Until I resume",
		resume:            "Resume syncing",
		resumeTip:         "Start syncing again and catch up",
		quit:              "Quit",
		quitTip:           "Stop syncing and exit",
		snapshotReason:    "Snapshot of every game, from the tray",

		conflictOne:       "1 game needs a decision",
		conflictMany:      "%d games need a decision",
		pausedUntilResume: "Syncing paused until you resume",
		pausedWithTime:    "Syncing paused · %s",
		syncingOne:        "Syncing %s…",
		syncingMany:       "Syncing %d games…",
		noneTracked:       "No games tracked yet",
		watchingOne:       "Watching 1 game",
		watchingMany:      "Watching %d games",
		hoursLeft:         "%dh left",
		hoursMinutesLeft:  "%dh %dm left",
		underMinuteLeft:   "under a minute left",
		minutesLeft:       "%dm left",
	},
	trayZhHans: {
		tooltip:           "OpenSave — 游戏存档同步",
		statusStarting:    "正在启动…",
		statusStartingTip: "查看存档同步状态",
		recentActivity:    "最近动态",
		recentActivityTip: "最近发生的几条动态",
		openActivity:      "打开动态页",
		openActivityTip:   "查看全部动态记录",
		openApp:           "打开 OpenSave",
		openAppTip:        "显示 OpenSave 窗口",
		syncAll:           "立即同步所有游戏",
		syncAllTip:        "立刻同步所有已追踪的游戏",
		snapshotAll:       "立即为所有游戏创建快照",
		snapshotAllTip:    "为每个已追踪的游戏创建一份快照",
		pause:             "暂停同步",
		pauseTip:          "暂时停止同步，快照仍会照常创建",
		pause15:           "15 分钟",
		pause1h:           "1 小时",
		pause3h:           "3 小时",
		pauseUntilResume:  "直到我手动恢复",
		resume:            "恢复同步",
		resumeTip:         "重新开始同步并补上进度",
		quit:              "退出",
		quitTip:           "停止同步并退出 OpenSave",
		snapshotReason:    "从托盘为所有游戏创建快照",

		conflictOne:       "有 1 个游戏需要你处理",
		conflictMany:      "有 %d 个游戏需要你处理",
		pausedUntilResume: "同步已暂停，直到手动恢复",
		pausedWithTime:    "同步已暂停 · %s",
		syncingOne:        "正在同步 %s…",
		syncingMany:       "正在同步 %d 个游戏…",
		noneTracked:       "尚未追踪任何游戏",
		watchingOne:       "正在监视 1 个游戏",
		watchingMany:      "正在监视 %d 个游戏",
		hoursLeft:         "剩余 %d 小时",
		hoursMinutesLeft:  "剩余 %d 小时 %d 分钟",
		underMinuteLeft:   "剩余不足 1 分钟",
		minutesLeft:       "剩余 %d 分钟",
	},
	trayZhHant: {
		tooltip:           "OpenSave — 遊戲存檔同步",
		statusStarting:    "正在啟動…",
		statusStartingTip: "查看存檔同步狀態",
		recentActivity:    "最近動態",
		recentActivityTip: "最近發生的幾條動態",
		openActivity:      "開啟動態頁",
		openActivityTip:   "查看全部動態紀錄",
		openApp:           "開啟 OpenSave",
		openAppTip:        "顯示 OpenSave 視窗",
		syncAll:           "立即同步所有遊戲",
		syncAllTip:        "立刻同步所有已追蹤的遊戲",
		snapshotAll:       "立即為所有遊戲建立快照",
		snapshotAllTip:    "為每個已追蹤的遊戲建立一份快照",
		pause:             "暫停同步",
		pauseTip:          "暫時停止同步，快照仍會照常建立",
		pause15:           "15 分鐘",
		pause1h:           "1 小時",
		pause3h:           "3 小時",
		pauseUntilResume:  "直到我手動恢復",
		resume:            "恢復同步",
		resumeTip:         "重新開始同步並補上進度",
		quit:              "結束",
		quitTip:           "停止同步並結束 OpenSave",
		snapshotReason:    "從托盤為所有遊戲建立快照",

		conflictOne:       "有 1 個遊戲需要你處理",
		conflictMany:      "有 %d 個遊戲需要你處理",
		pausedUntilResume: "同步已暫停，直到手動恢復",
		pausedWithTime:    "同步已暫停 · %s",
		syncingOne:        "正在同步 %s…",
		syncingMany:       "正在同步 %d 個遊戲…",
		noneTracked:       "尚未追蹤任何遊戲",
		watchingOne:       "正在監視 1 個遊戲",
		watchingMany:      "正在監視 %d 個遊戲",
		hoursLeft:         "剩餘 %d 小時",
		hoursMinutesLeft:  "剩餘 %d 小時 %d 分鐘",
		underMinuteLeft:   "剩餘不足 1 分鐘",
		minutesLeft:       "剩餘 %d 分鐘",
	},
}

// localeFromTag mirrors frontend/src/lib/i18n.js's scriptFor: Chinese follows
// the script the reader wants, not their region, so zh-CN / zh-SG / bare zh
// map to simplified and zh-TW / zh-HK / zh-MO map to traditional. Anything
// else falls back to English, matching the window's fallback.
func localeFromTag(tag string) trayLocale {
	t := strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexByte(t, '.'); i >= 0 {
		t = t[:i] // drop the encoding on POSIX LANG like zh_CN.UTF-8
	}
	if i := strings.IndexByte(t, ':'); i >= 0 {
		t = t[:i] // LANGUAGE is a colon-separated list
	}
	t = strings.ReplaceAll(t, "_", "-")
	if !strings.HasPrefix(t, "zh") {
		return trayEn
	}
	parts := strings.Split(t, "-")
	if len(parts) > 1 {
		switch parts[1] {
		case "hant", "cht", "tw", "hk", "mo":
			return trayZhHant
		}
	}
	return trayZhHans
}

// resolveTrayLocale settles 'system' (or no choice yet) against the OS tag,
// and sanitises any other value the same way the frontend does.
func resolveTrayLocale(raw string, osTag string) trayLocale {
	if raw == "" || raw == "system" {
		return localeFromTag(osTag)
	}
	return localeFromTag(raw)
}

func (a *App) trayTexts() trayStrings {
	if p := a.trayText.Load(); p != nil {
		return *p
	}
	return trayCatalog[trayEn]
}

// SetLocale keeps the tray in step with the window's language picker. Wails
// binds exported methods on App to window.go.main.App.
func (a *App) SetLocale(locale string) {
	s := trayCatalog[resolveTrayLocale(locale, systemLocaleTag())]
	a.trayText.Store(&s)
	if a.trayRefresh != nil {
		select {
		case a.trayRefresh <- struct{}{}:
		default:
		}
	}
}
