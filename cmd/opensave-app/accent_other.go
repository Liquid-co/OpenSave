//go:build !windows

package main

// systemAccent has no portable answer outside Windows (macOS keeps it behind
// AppKit, Linux desktops each their own way), so the option is not offered
// there.
func systemAccent() string { return "" }
