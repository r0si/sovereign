//go:build !windows
// +build !windows

package main

// qqClientRunning is Windows-only: the QQ client that owns the encrypted databases
// does not exist on this platform, so there is no key to look for.
func qqClientRunning() (int, bool) { return 0, false }
