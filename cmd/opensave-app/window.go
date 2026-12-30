package main

// The window opens as it was left: the size it had, and filling the screen if
// it did. On Windows also where it was; elsewhere the desktop places windows
// (on Wayland an app cannot even ask), and it opens in the middle as before.
//
// Kept in a file in OpenSave's folder, for the reason the interface is
// (interface.go): the window is made before the daemon has opened the
// database. Losing it costs nothing but the usual size.
//
// It is looked at every few seconds rather than only on closing: a window can
// go without being closed, with the computer or with an update.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/opensave/opensave/internal/config"
	"github.com/wailsapp/wails/v2/pkg/options"
)

const (
	windowFileName = "window.json"
	windowWidth    = 1280
	windowHeight   = 800
	windowMinWide  = 960
	windowMinHigh  = 600
	windowLookEach = 5 * time.Second
	// usualDPI is a screen at 100%, which the sizes above are for.
	usualDPI = 96
)

// windowPlace is how the window was left. While it fills the screen the rest
// says what it goes back to when it no longer does.
type windowPlace struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	DPI       int  `json:"dpi"` // of the screen it was on: the size is in that screen's pixels
	Maximised bool `json:"maximised"`
}

func (p windowPlace) hasSize() bool { return p.Width > 0 && p.Height > 0 }

type windowMemory struct {
	mu   sync.Mutex
	file string // "" when OpenSave's folder could not be found: nothing is kept
	kept windowPlace
	stop chan struct{}
	once sync.Once
}

// loadWindowMemory finds OpenSave's folder the way the daemon does and reads
// how the window was left.
func loadWindowMemory() *windowMemory {
	if !windowIsOurs() {
		return newWindowMemory("")
	}
	paths, err := config.Resolve()
	if err != nil {
		return newWindowMemory("")
	}
	return newWindowMemory(filepath.Join(paths.HomeDir, windowFileName))
}

func newWindowMemory(file string) *windowMemory {
	m := &windowMemory{file: file, stop: make(chan struct{})}
	if file == "" {
		return m
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return m
	}
	var p windowPlace
	if json.Unmarshal(raw, &p) != nil {
		return m
	}
	if p.DPI <= 0 {
		p.DPI = usualDPI
	}
	m.kept = p
	return m
}

// size is what to make the window, at 100%: Wails scales it for the screen.
func (m *windowMemory) size() (width, height int) {
	p := m.left()
	if !p.hasSize() {
		return windowWidth, windowHeight
	}
	return max(p.Width*usualDPI/p.DPI, windowMinWide), max(p.Height*usualDPI/p.DPI, windowMinHigh)
}

func (m *windowMemory) startState() options.WindowStartState {
	if m.left().Maximised {
		return options.Maximised
	}
	return options.Normal
}

// left is how the window was left.
func (m *windowMemory) left() windowPlace {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.kept
}

// note keeps how the window is now, if that has changed.
func (m *windowMemory) note(now windowPlace) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if now.Maximised && !now.hasSize() {
		// What it goes back to is not known here: what it was before.
		was := m.kept
		was.Maximised = true
		now = was
	}
	if m.file == "" || now == m.kept {
		return
	}
	raw, err := json.Marshal(now)
	if err != nil || writeFileAtomic(m.file, append(raw, '\n')) != nil {
		return // tried again the next time it is looked at
	}
	m.kept = now
}

// watch keeps the window's place as it changes, until forget.
func (m *windowMemory) watch(look func() (windowPlace, bool)) {
	if m.file == "" {
		return
	}
	tick := time.NewTicker(windowLookEach)
	defer tick.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-tick.C:
			if p, ok := look(); ok {
				m.note(p)
			}
		}
	}
}

// done stops looking at the window: it is about to go.
func (m *windowMemory) done() { m.once.Do(func() { close(m.stop) }) }

// box is a rectangle on the screens, in pixels.
type box struct{ left, top, right, bottom int }

func (b box) width() int  { return b.right - b.left }
func (b box) height() int { return b.bottom - b.top }

// titleBar is the strip along the top a window is moved by, at 100%.
const titleBar = 44

// fitOn is where to put the window back on a screen whose free area is `area`
// and whose scale is dpi. Where it was, unless its title bar could not be
// reached there — the screen it was on is gone, or smaller now, or the taskbar
// has moved — and then as near as it fits.
func fitOn(p windowPlace, area box, dpi int) box {
	scaled := func(n int) int { return n * dpi / usualDPI }
	within := func(n, least, most int) int { return max(min(n, most), min(least, most)) }
	wide := within(p.Width*dpi/p.DPI, scaled(windowMinWide), area.width())
	high := within(p.Height*dpi/p.DPI, scaled(windowMinHigh), area.height())
	b := box{p.X, p.Y, p.X + wide, p.Y + high}

	inSight := min(b.right, area.right) - max(b.left, area.left)
	reach := scaled(160) // enough of it to take hold of
	slack := scaled(8)   // a window put against an edge can be a few pixels over
	if inSight >= reach && b.top >= area.top-slack && b.top+scaled(titleBar) <= area.bottom {
		return b
	}
	x := within(p.X, area.left, area.right-wide)
	y := within(p.Y, area.top, area.bottom-high)
	return box{x, y, x + wide, y + high}
}
