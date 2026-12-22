//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/opensave/opensave/internal/sysintegration"
	"github.com/wailsapp/wails/v2/pkg/options"
	"golang.org/x/sys/windows"
)

// A second OpenSave started while one is running only tells that one to show
// itself, and exits: Wails' single-instance lock. With the same program that
// is what anyone wants. With a different one — a new build, a portable copy
// beside the installed app — it brought back the old window, running the old
// code, and the one just started was gone. The old one was often running
// unseen in the tray, so it looked as though the new one had opened old.
//
// So a launch of a different OpenSave replaces the running one: it asks it to
// quit, as the installer does (sysintegration.QuitFlag, understood since
// 2.4.0), waits for it to finish, and then starts as the only one. Not a
// start from the autostart entry: that one never pushes aside an OpenSave
// somebody opened, and lets Wails hand over as before.

// replaceWait is how long a launch waits for the running OpenSave to finish
// quitting. Quitting waits for snapshots and uploads under way, each at most
// half a minute (daemon.Stop).
const replaceWait = 2 * time.Minute

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procFindWindowW              = user32.NewProc("FindWindowW")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procSendMessageW             = user32.NewProc("SendMessageW")
)

// The names Wails gives the hidden window a running instance listens on
// (internal/frontend/desktop/windows/single_instance.go), and the message it
// takes a second launch's arguments in.
const (
	wmCopyData          = 0x004A
	singleInstanceData  = 1542
	wailsInstancePrefix = "wails-app-"
)

type copyDataStruct struct {
	dwData uintptr
	cbData uint32
	lpData uintptr
}

// replaceOtherInstance makes way for this launch when the OpenSave running is
// another program. It returns at once when none is running, when it is this
// same program, or when this launch is not one that should replace it.
func replaceOtherInstance() {
	for _, arg := range os.Args[1:] {
		if arg == sysintegration.QuitFlag || arg == sysintegration.StartHiddenFlag {
			return
		}
	}
	hwnd := findInstanceWindow(instanceID)
	if hwnd == 0 {
		return
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == uint32(os.Getpid()) {
		return
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return // one we may not look at (another account, elevated): leave it to Wails
	}
	defer windows.CloseHandle(proc)

	theirs, err := processPath(proc)
	if err != nil {
		return
	}
	ours, err := os.Executable()
	if err != nil || samePath(ours, theirs) {
		return
	}
	if !askToQuit(hwnd) {
		return
	}
	// Until it has gone, its lock stands and this launch would only show it.
	windows.WaitForSingleObject(proc, uint32(replaceWait/time.Millisecond))
}

func findInstanceWindow(id string) uintptr {
	class, err1 := windows.UTF16PtrFromString(wailsInstancePrefix + id + "-sic")
	name, err2 := windows.UTF16PtrFromString(wailsInstancePrefix + id + "-siw")
	if err1 != nil || err2 != nil {
		return 0
	}
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(name)))
	return hwnd
}

func processPath(proc windows.Handle) (string, error) {
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(proc, 0, &buf[0], &n); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:n]), nil
}

// samePath compares two program paths as Windows does: case aside, and
// through any link to the file.
func samePath(a, b string) bool {
	clean := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		return strings.ToLower(filepath.Clean(p))
	}
	return clean(a) == clean(b)
}

// askToQuit sends the running instance the arguments of a launch with
// QuitFlag, as Wails does for a second launch, which it answers by quitting
// the way the tray's Quit does.
func askToQuit(hwnd uintptr) bool {
	wd, _ := os.Getwd()
	data, err := json.Marshal(options.SecondInstanceData{Args: []string{sysintegration.QuitFlag}, WorkingDirectory: wd})
	if err != nil {
		return false
	}
	text, err := syscall.UTF16FromString(string(data))
	if err != nil {
		return false
	}
	cd := copyDataStruct{
		dwData: singleInstanceData,
		cbData: uint32(len(text) * 2),
		lpData: uintptr(unsafe.Pointer(&text[0])),
	}
	procSendMessageW.Call(hwnd, wmCopyData, 0, uintptr(unsafe.Pointer(&cd)))
	return true
}
