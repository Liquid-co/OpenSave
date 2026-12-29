package main

import (
	"math"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Controllers, for using OpenSave from one (lib/controller.js in either
// interface).
//
// A page can ask the browser engine for them, and on macOS ours does, as on
// Linux for all but Valve's (pads_linux.go). On Windows that switched Xbox controllers off (GitHub #191). The
// first time a page asks for controllers, or only listens for one to arrive,
// WebView2's browser process loads Windows.Gaming.Input, and keeps it, and
// what it has opened, until OpenSave quits: a page that stops asking does not
// unload it. An Xbox controller switched off and on again on the Xbox
// Wireless Adapter then went off by itself, and one in use could go off as
// OpenSave quit.
//
// So on Windows the page asks the engine for nothing: the app reads Xbox
// controllers itself, through XInput, as games do, while its window is in
// front (pads_windows.go). For any other kind the page still asks the engine.

// Who reads the controller, in a padReport.
const (
	padsNone    = "none"    // nobody: there is no controller
	padsApp     = "app"     // the app, and the report says what is pressed
	padsBrowser = "browser" // the page, from the browser engine
)

// padReport is what the page is told, each time it changes, as a
// "controller" event.
type padReport struct {
	From string `json:"from"`
	// Buttons has bit n set while button n is down, numbered as browsers
	// number a standard gamepad's.
	Buttons uint32 `json:"buttons"`
	// Axes are the left stick's x and y and the right stick's, from -1 to 1,
	// right and down being positive.
	Axes [4]float64 `json:"axes"`
}

const (
	// stickRest is how far from the middle a stick at rest may lie. It is
	// below what the page takes for a movement, and keeps a stick that
	// trembles there from sending reports all the time.
	stickRest = 0.15
	// stickSteps is how finely a stick is told, for the same reason.
	stickSteps = 50
)

// steadyTilt is a stick's tilt, from -1 to 1, as it is told to the page.
func steadyTilt(t float64) float64 {
	t = min(max(t, -1), 1)
	if math.Abs(t) < stickRest {
		return 0
	}
	return math.Round(t*stickSteps) / stickSteps
}

// WatchController starts or stops reading controllers for the page, which
// wants them read while its window is in front and controller navigation is
// not Off. It says whether the app reads them on this system: where it does
// not, the page asks the browser engine instead.
func (a *App) WatchController(on bool) bool {
	return a.pads.watch(on)
}

func (a *App) tellController(r padReport) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "controller", r)
	}
}
