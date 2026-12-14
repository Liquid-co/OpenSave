//go:build windows

package main

import (
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// systemAccent is the accent colour picked in Windows' own Personalisation
// settings, as "#rrggbb", or "" when it cannot be read. Windows keeps it as
// a DWORD in 0xAABBGGRR order under the window manager's key; the same value
// is what its title bars and taskbar use.
func systemAccent() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\DWM`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AccentColor")
	if err != nil {
		return ""
	}
	return accentHexFromABGR(uint32(v))
}

func accentHexFromABGR(v uint32) string {
	r, g, b := v&0xff, (v>>8)&0xff, (v>>16)&0xff
	return fmt.Sprintf("#%02x%02x%02x", r, g, b)
}
