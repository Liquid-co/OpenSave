//go:build !windows

package fsx

func heldOpen(string) bool { return false }
