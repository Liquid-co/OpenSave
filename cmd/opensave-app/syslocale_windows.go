//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// LOCALE_NAME_MAX_LENGTH in winnt.h.
const localeNameMaxLength = 85

var getUserDefaultLocaleName = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultLocaleName")

// systemLocaleTag returns the user's Windows UI language as a BCP-47 tag,
// e.g. "zh-CN" or "zh-TW", the same shape navigator.language gives the window.
func systemLocaleTag() string {
	buf := make([]uint16, localeNameMaxLength)
	n, _, _ := getUserDefaultLocaleName.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}
