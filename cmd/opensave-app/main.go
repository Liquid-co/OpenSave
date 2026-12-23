// Command opensave-app is the OpenSave desktop application: the daemon
// embedded in-process behind a Wails (webview) UI.
package main

import (
	_ "embed"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed build/appicon.png
var appIcon []byte

// instanceID names the single-instance lock: a second launch finds the first
// by it and hands over focus. A build for testing beside a running OpenSave
// sets its own (-ldflags "-X main.instanceID=…"), or it would find that one
// and quit; releases never set it.
var instanceID = defaultInstanceID

// defaultInstanceID is the installed app's. See notify_windows.go for what
// else is told apart by it.
const defaultInstanceID = "opensave-desktop-single-instance"

func main() {
	// WebKitGTK's DMA-BUF renderer instantly crashes or blanks the window
	// on a range of GPU/driver combos (AMD handhelds like the ROG Ally,
	// NVIDIA+Wayland). Shared-memory rendering is imperceptibly slower for
	// a UI like ours and works everywhere — default to it, but respect an
	// explicit user override of the variable.
	if runtime.GOOS == "linux" && os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") == "" {
		os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
	}

	// After a self-update this waits for the replaced process to exit (and
	// removes its leftover binary) before claiming the single-instance lock.
	cleanupReplacedBinary()

	// A different OpenSave already running (a new build, the installed app
	// beside a portable one) is asked to quit, so this one starts instead of
	// bringing the old one back (instance_windows.go).
	replaceOtherInstance()

	tuneGC()

	app := NewApp()
	// The classic interface or the new one: see interface.go.
	app.ui = loadInterfaces()
	// As large as it was left, and where: see window.go.
	app.window = loadWindowMemory()
	width, height := app.window.size()

	err := wails.Run(&options.App{
		Title:            "OpenSave",
		Width:            width,
		Height:           height,
		MinWidth:         windowMinWide,
		MinHeight:        windowMinHigh,
		WindowStartState: app.window.startState(),
		AssetServer: &assetserver.Options{
			Assets: app.ui,
		},
		BackgroundColour: &options.RGBA{R: 12, G: 12, B: 13, A: 1},
		Frameless:        true,
		// A save folder dropped onto the window opens the Track card with it
		// filled in (frontend/src/lib/filedrop.js). Wails hands over the real
		// path, which a page in a browser never gets.
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true},
		// Launched by the autostart entry: sit in the tray, do not bring the
		// window up over whatever the person is doing. startup() shows it
		// anyway if no tray ever appears, so this cannot strand the app.
		StartHidden: launchedHidden(),
		// Only one OpenSave window ever; a second launch focuses the existing
		// one instead of opening a duplicate (blank) window.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               instanceID,
			OnSecondInstanceLaunch: app.onSecondInstanceLaunch,
		},
		OnStartup:     app.startup,
		OnShutdown:    app.shutdown,
		OnBeforeClose: app.closing,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
		},
		Linux: &linux.Options{
			// Window/taskbar icon — without this, Linux shows a blank icon.
			Icon: appIcon,
			// Must match the .desktop file's StartupWMClass/Name so docks
			// group the running window with its launcher entry.
			ProgramName:         "OpenSave",
			WindowIsTranslucent: false,
			WebviewGpuPolicy:    linux.WebviewGpuPolicyOnDemand,
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "opensave: %v\n", err)
		os.Exit(1)
	}
}

// tuneGC trades a little CPU for a smaller footprint. OpenSave is a
// background app, and Go's default (let the heap double before collecting)
// meant a large save's manifests showed up as twice their size in Task
// Manager. The soft limit makes the runtime collect and hand memory back to
// the OS harder as it approaches 1GiB. Explicit GOGC / GOMEMLIMIT win.
func tuneGC() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(1 << 30)
	}
}
