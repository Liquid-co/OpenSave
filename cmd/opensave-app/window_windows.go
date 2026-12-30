//go:build windows

package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procFindWindowExW    = user32.NewProc("FindWindowExW")
	procIsWindowVisible  = user32.NewProc("IsWindowVisible")
	procIsIconic         = user32.NewProc("IsIconic")
	procIsZoomed         = user32.NewProc("IsZoomed")
	procGetPlacement     = user32.NewProc("GetWindowPlacement")
	procMonitorFromWin   = user32.NewProc("MonitorFromWindow")
	procGetWindowRect    = user32.NewProc("GetWindowRect")
	procSetWindowPos     = user32.NewProc("SetWindowPos")
	procMonitorFromRect  = user32.NewProc("MonitorFromRect")
	procGetMonitorInfoW  = user32.NewProc("GetMonitorInfoW")
	procGetDpiForMonitor = windows.NewLazySystemDLL("shcore.dll").NewProc("GetDpiForMonitor")
)

const (
	monitorDefaultToNull    = 0
	monitorDefaultToNearest = 2
	swpNoZOrder             = 0x0004
	swpNoActivate           = 0x0010
	// The class Wails gives the app's window
	// (internal/frontend/desktop/windows/window.go).
	wailsWindowClass = "wailsWindow"
)

type winRect struct{ left, top, right, bottom int32 }

func (r winRect) box() box { return box{int(r.left), int(r.top), int(r.right), int(r.bottom)} }

// windowPlacement is WINDOWPLACEMENT: normal is the box the window has when it
// neither fills the screen nor is minimised, whichever it is now.
type windowPlacement struct {
	length, flags, showCmd uint32
	min, max               [2]int32
	normal                 winRect
}

type monitorInfo struct {
	size    uint32
	monitor winRect
	work    winRect
	flags   uint32
}

func windowIsOurs() bool { return true }

// ownWindow is this process's window, or 0 before there is one.
func ownWindow() uintptr {
	class, err := windows.UTF16PtrFromString(wailsWindowClass)
	if err != nil {
		return 0
	}
	var hwnd uintptr
	for {
		hwnd, _, _ = procFindWindowExW.Call(0, hwnd, uintptr(unsafe.Pointer(class)), 0)
		if hwnd == 0 {
			return 0
		}
		var pid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == uint32(os.Getpid()) {
			return hwnd
		}
	}
}

func boxOf(hwnd uintptr) (box, bool) {
	var r winRect
	ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return r.box(), ok != 0
}

// boxToGoBackTo is the box a window filling its screen has when it no longer
// does. Windows gives it counted from the screen's free area, not its corner.
func boxToGoBackTo(hwnd uintptr) (box, bool) {
	at := windowPlacement{length: uint32(unsafe.Sizeof(windowPlacement{}))}
	if ok, _, _ := procGetPlacement.Call(hwnd, uintptr(unsafe.Pointer(&at))); ok == 0 {
		return box{}, false
	}
	monitor, _, _ := procMonitorFromWin.Call(hwnd, monitorDefaultToNearest)
	info, ok := infoOf(monitor)
	if !ok {
		return box{}, false
	}
	dx, dy := info.work.left-info.monitor.left, info.work.top-info.monitor.top
	r := at.normal
	return winRect{r.left + dx, r.top + dy, r.right + dx, r.bottom + dy}.box(), true
}

func infoOf(monitor uintptr) (monitorInfo, bool) {
	info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if monitor == 0 {
		return info, false
	}
	ok, _, _ := procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info)))
	return info, ok != 0
}

// screenAt is the screen b is on, or failing that, with nearest, the one
// closest to it: the part of it that is not the taskbar's, and its scale.
func screenAt(b box, nearest bool) (area box, dpi int, ok bool) {
	how := uintptr(monitorDefaultToNull)
	if nearest {
		how = monitorDefaultToNearest
	}
	r := winRect{int32(b.left), int32(b.top), int32(b.right), int32(b.bottom)}
	monitor, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), how)
	info, ok := infoOf(monitor)
	if !ok {
		return box{}, 0, false
	}
	x, y := uint32(usualDPI), uint32(usualDPI)
	if procGetDpiForMonitor.Find() == nil { // Windows 8.1 and later
		procGetDpiForMonitor.Call(monitor, 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y)))
	}
	return info.work.box(), int(x), true
}

// putBack moves the window, not yet shown, to where it was left. The first time
// it is in the middle of the screen, where Wails puts it, and on a small screen
// that was with its title bar above the top: it is made to fit there too.
func (m *windowMemory) putBack() {
	hwnd := ownWindow()
	if hwnd == 0 {
		return
	}
	p := m.left()
	if !p.hasSize() {
		b, ok := boxOf(hwnd)
		if !ok {
			return
		}
		_, dpi, ok := screenAt(b, true)
		if !ok {
			return
		}
		p = windowPlace{X: b.left, Y: b.top, Width: b.width(), Height: b.height(), DPI: dpi}
	}
	// The screen its title bar was on; or, that one gone, the nearest now.
	area, dpi, ok := screenAt(box{p.X, p.Y, p.X + p.Width, p.Y + titleBar}, false)
	if !ok {
		area, dpi, ok = screenAt(box{p.X, p.Y, p.X + p.Width, p.Y + p.Height}, true)
	}
	if !ok {
		return
	}
	want := fitOn(p, area, dpi)
	// Twice if need be: crossing to a screen of another scale, the window is
	// resized for it on the way, on top of the size asked for.
	for range 2 {
		procSetWindowPos.Call(hwnd, 0, uintptr(want.left), uintptr(want.top), uintptr(want.width()), uintptr(want.height()), swpNoZOrder|swpNoActivate)
		if now, ok := boxOf(hwnd); !ok || now == want {
			return
		}
	}
}

// lookAtWindow is how the window is now; false while it is in the tray or
// minimised, when it has no place of its own.
func (a *App) lookAtWindow() (windowPlace, bool) {
	hwnd := ownWindow()
	if hwnd == 0 {
		return windowPlace{}, false
	}
	is := func(proc *windows.LazyProc) bool { yes, _, _ := proc.Call(hwnd); return yes != 0 }
	if !is(procIsWindowVisible) || is(procIsIconic) {
		return windowPlace{}, false
	}
	read, whole := boxOf, is(procIsZoomed)
	if whole {
		read = boxToGoBackTo
	}
	b, ok := read(hwnd)
	if !ok {
		return windowPlace{}, false
	}
	_, dpi, ok := screenAt(b, true)
	if !ok {
		return windowPlace{}, false
	}
	return windowPlace{X: b.left, Y: b.top, Width: b.width(), Height: b.height(), DPI: dpi, Maximised: whole}, true
}

// lookBeforeItGoes keeps the window's place as it is closed or hidden, rather
// than as it was up to a few seconds before.
func (a *App) lookBeforeItGoes() {
	if p, ok := a.lookAtWindow(); ok {
		a.window.note(p)
	}
}
