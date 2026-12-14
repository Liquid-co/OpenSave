//go:build windows

package main

import "testing"

// Windows stores the colour as 0xAABBGGRR: red is the low byte.
func TestAccentHexFromABGR(t *testing.T) {
	if got := accentHexFromABGR(0xff3b78d4); got != "#d4783b" {
		t.Fatalf("0xff3b78d4 read as %s, want #d4783b", got)
	}
	if got := accentHexFromABGR(0x00d77800); got != "#0078d7" {
		t.Fatalf("Windows' default blue read as %s, want #0078d7", got)
	}
}
