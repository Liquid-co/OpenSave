//go:build !windows

package main

import "os"

// systemLocaleTag returns the POSIX locale the same way the browser would.
func systemLocaleTag() string {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		if v := os.Getenv(key); v != "" {
			return v
		}
	}
	return ""
}
