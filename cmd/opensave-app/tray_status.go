package main

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/opensave/opensave/internal/logging"
	"github.com/opensave/opensave/internal/syncpause"
)

// What the tray menu says, worked out apart from the tray itself so it can be
// tested: the tray library runs its own message loop and cannot be driven
// from a test.

// trayFacts is what the tray's first line is made from.
type trayFacts struct {
	Games     int
	Conflicts int
	Pause     syncpause.Status
	// Syncing names the games moving between devices right now.
	Syncing []string
}

// trayStatus is the tray's first line in English, kept for callers that do
// not have a language yet (and for the tests). The tray itself calls
// trayStatusIn with its current strings.
func trayStatus(f trayFacts) string {
	return trayStatusIn(trayCatalog[trayEn], f)
}

// trayStatusIn is the tray's first line: the one thing most worth knowing
// without opening the window. A decision waiting on you comes first, then a
// pause (which you might have forgotten), then what is moving.
func trayStatusIn(s trayStrings, f trayFacts) string {
	switch {
	case f.Conflicts == 1:
		return s.conflictOne
	case f.Conflicts > 1:
		return fmt.Sprintf(s.conflictMany, f.Conflicts)
	case f.Pause.Paused && f.Pause.UntilRestart:
		return s.pausedUntilResume
	case f.Pause.Paused:
		return fmt.Sprintf(s.pausedWithTime, minutesLeftIn(s, f.Pause.RemainingSeconds))
	case len(f.Syncing) == 1:
		return fmt.Sprintf(s.syncingOne, f.Syncing[0])
	case len(f.Syncing) > 1:
		return fmt.Sprintf(s.syncingMany, len(f.Syncing))
	case f.Games == 0:
		return s.noneTracked
	case f.Games == 1:
		return s.watchingOne
	default:
		return fmt.Sprintf(s.watchingMany, f.Games)
	}
}

func minutesLeft(seconds int64) string {
	return minutesLeftIn(trayCatalog[trayEn], seconds)
}

func minutesLeftIn(s trayStrings, seconds int64) string {
	m := (time.Duration(seconds)*time.Second + time.Minute - 1) / time.Minute
	switch {
	case m >= 60 && m%60 == 0:
		return fmt.Sprintf(s.hoursLeft, m/60)
	case m >= 60:
		return fmt.Sprintf(s.hoursMinutesLeft, m/60, m%60)
	case m <= 1:
		return s.underMinuteLeft
	default:
		return fmt.Sprintf(s.minutesLeft, m)
	}
}

// trayRecentMax is how long a line may be in the tray's recent activity; a
// menu does not wrap, and a path runs off the edge of the screen.
const trayRecentMax = 64

// trayRecent picks the last few things worth a glance from the activity log,
// newest first: what went through and what went wrong, before the routine.
// Falls back to the routine when nothing else has happened.
func trayRecent(entries []logging.Entry, n int) []string {
	var picked, routine []string
	for i := len(entries) - 1; i >= 0 && len(picked) < n; i-- {
		e := entries[i]
		line := shorten(e.Message)
		switch e.Level {
		case "success", "warn", "error":
			if e.Level != "success" {
				line = "⚠ " + line
			}
			picked = append(picked, line)
		default:
			if len(routine) < n {
				routine = append(routine, line)
			}
		}
	}
	if len(picked) == 0 {
		return routine
	}
	return picked
}

func shorten(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= trayRecentMax {
		return s
	}
	r := []rune(s)
	return string(r[:trayRecentMax-1]) + "…"
}
