package fsx

// HeldOpen reports whether another program has a file open in a way that lets
// nobody delete or replace it: a backup or a virus scanner reading it, or a
// game. Only Windows has that.
func HeldOpen(path string) bool { return heldOpen(path) }
