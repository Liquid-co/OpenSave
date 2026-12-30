package main

import (
	"reflect"
	"testing"

	"github.com/opensave/opensave/internal/syncpause"
)

func TestTrayCatalogIsComplete(t *testing.T) {
	en := trayCatalog[trayEn]
	v := reflect.ValueOf(en)
	for loc, s := range trayCatalog {
		got := reflect.ValueOf(s)
		for i := 0; i < v.NumField(); i++ {
			name := v.Type().Field(i).Name
			if got.Field(i).String() == "" {
				t.Errorf("%s: %s is empty", loc, name)
			}
		}
	}
	for loc := range trayCatalog {
		if _, ok := map[trayLocale]bool{trayEn: true, trayZhHans: true, trayZhHant: true}[loc]; !ok {
			t.Errorf("unexpected locale %q", loc)
		}
	}
}

func TestLocaleFromTag(t *testing.T) {
	for _, c := range []struct {
		tag  string
		want trayLocale
	}{
		{"", trayEn},
		{"en-US", trayEn},
		{"fr-FR", trayEn},
		{"zh", trayZhHans},
		{"zh-CN", trayZhHans},
		{"zh-Hans", trayZhHans},
		{"zh_CN.UTF-8", trayZhHans},
		{"zh-SG", trayZhHans},
		{"zh-TW", trayZhHant},
		{"zh-HK", trayZhHant},
		{"zh-MO", trayZhHant},
		{"zh-Hant", trayZhHant},
		{"zh_TW.UTF-8:zh:en_US", trayZhHant},
	} {
		if got := localeFromTag(c.tag); got != c.want {
			t.Errorf("localeFromTag(%q) = %q, want %q", c.tag, got, c.want)
		}
	}
}

func TestResolveTrayLocale(t *testing.T) {
	if got := resolveTrayLocale("system", "zh-CN"); got != trayZhHans {
		t.Errorf("system on zh-CN = %q, want zh-Hans", got)
	}
	if got := resolveTrayLocale("", "zh-TW"); got != trayZhHant {
		t.Errorf("empty on zh-TW = %q, want zh-Hant", got)
	}
	if got := resolveTrayLocale("en", "zh-CN"); got != trayEn {
		t.Errorf("explicit en = %q, want en", got)
	}
	if got := resolveTrayLocale("zh-Hans", "en-US"); got != trayZhHans {
		t.Errorf("explicit zh-Hans = %q, want zh-Hans", got)
	}
}

func TestTrayStatusInSimplifiedChinese(t *testing.T) {
	s := trayCatalog[trayZhHans]
	paused := syncpause.Status{Paused: true, RemainingSeconds: 42*60 - 10}
	for _, c := range []struct {
		facts trayFacts
		want  string
	}{
		{trayFacts{Games: 6, Conflicts: 1, Pause: paused, Syncing: []string{"Hades"}}, "有 1 个游戏需要你处理"},
		{trayFacts{Games: 6, Conflicts: 3}, "有 3 个游戏需要你处理"},
		{trayFacts{Games: 6, Pause: paused, Syncing: []string{"Hades"}}, "同步已暂停 · 剩余 42 分钟"},
		{trayFacts{Games: 6, Pause: syncpause.Status{Paused: true, UntilRestart: true}}, "同步已暂停，直到手动恢复"},
		{trayFacts{Games: 6, Pause: syncpause.Status{Paused: true, RemainingSeconds: 3600}}, "同步已暂停 · 剩余 1 小时"},
		{trayFacts{Games: 6, Pause: syncpause.Status{Paused: true, RemainingSeconds: 5400}}, "同步已暂停 · 剩余 1 小时 30 分钟"},
		{trayFacts{Games: 6, Pause: syncpause.Status{Paused: true, RemainingSeconds: 20}}, "同步已暂停 · 剩余不足 1 分钟"},
		{trayFacts{Games: 6, Syncing: []string{"Hades"}}, "正在同步 Hades…"},
		{trayFacts{Games: 6, Syncing: []string{"Hades", "Celeste"}}, "正在同步 2 个游戏…"},
		{trayFacts{Games: 0}, "尚未追踪任何游戏"},
		{trayFacts{Games: 1}, "正在监视 1 个游戏"},
		{trayFacts{Games: 6}, "正在监视 6 个游戏"},
	} {
		if got := trayStatusIn(s, c.facts); got != c.want {
			t.Errorf("%+v: %q, want %q", c.facts, got, c.want)
		}
	}
}

func TestTrayStatusInTraditionalChinese(t *testing.T) {
	s := trayCatalog[trayZhHant]
	for _, c := range []struct {
		facts trayFacts
		want  string
	}{
		{trayFacts{Conflicts: 2}, "有 2 個遊戲需要你處理"},
		{trayFacts{Pause: syncpause.Status{Paused: true, RemainingSeconds: 3600}}, "同步已暫停 · 剩餘 1 小時"},
		{trayFacts{Games: 1}, "正在監視 1 個遊戲"},
		{trayFacts{Games: 0}, "尚未追蹤任何遊戲"},
	} {
		if got := trayStatusIn(s, c.facts); got != c.want {
			t.Errorf("%+v: %q, want %q", c.facts, got, c.want)
		}
	}
}

func TestSetLocaleUpdatesTrayAndPromptsRefresh(t *testing.T) {
	a := &App{trayRefresh: make(chan struct{}, 1)}
	a.SetLocale("zh-CN")
	if got := a.trayTexts(); got != trayCatalog[trayZhHans] {
		t.Errorf("after zh-CN, tray strings = %+v", got)
	}
	select {
	case <-a.trayRefresh:
	default:
		t.Error("SetLocale did not prompt a tray refresh")
	}
	a.SetLocale("en")
	if got := a.trayTexts(); got != trayCatalog[trayEn] {
		t.Errorf("after en, tray strings = %+v", got)
	}
}
