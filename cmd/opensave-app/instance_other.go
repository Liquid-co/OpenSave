//go:build !windows

package main

// replaceOtherInstance is Windows-only (instance_windows.go): elsewhere the
// single-instance lock is held through the session bus or the app bundle,
// and a second launch is handed over as before.
func replaceOtherInstance() {}
