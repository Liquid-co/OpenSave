//go:build !windows

package main

import (
	"os"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// windowIsOurs is false in the Steam Deck's gaming mode, which gives every
// window the whole screen: that says nothing about the size it should have on
// the desktop.
func windowIsOurs() bool {
	return os.Getenv("GAMESCOPE_WAYLAND_DISPLAY") == "" && os.Getenv("XDG_CURRENT_DESKTOP") != "gamescope"
}

// putBack does nothing here: the window was made its size already, and where
// it goes is the desktop's to say.
func (m *windowMemory) putBack() {}

// lookAtWindow is how the window is now. Its size is asked of the thread the
// window is drawn on, so never call this from there.
func (a *App) lookAtWindow() (windowPlace, bool) {
	if a.hidden.Load() || runtime.WindowIsMinimised(a.ctx) {
		return windowPlace{}, false
	}
	if runtime.WindowIsMaximised(a.ctx) {
		return windowPlace{Maximised: true}, true
	}
	width, height := runtime.WindowGetSize(a.ctx)
	if width <= 0 || height <= 0 {
		return windowPlace{}, false
	}
	return windowPlace{Width: width, Height: height, DPI: usualDPI}, true
}

// lookBeforeItGoes: closing is said on the thread the window is drawn on,
// which lookAtWindow would then wait for.
func (a *App) lookBeforeItGoes() {}
