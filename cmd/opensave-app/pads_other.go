//go:build !windows && !linux

package main

// padWatcher reads no controllers here: the page asks the browser engine
// (see pads.go).
type padWatcher struct{}

func newPadWatcher(func(padReport)) *padWatcher { return &padWatcher{} }

func (*padWatcher) watch(bool) bool { return false }
