//go:build linux || darwin
// +build linux darwin

package main

import "fmt"

// Hidden desktops are a Win32 window-station object with no Unix equivalent.
// The task answers with an explicit Windows-only error rather than pretending
// to launch anything.

func startHiddenDesktop(program, args string) (string, error) {
	return "", fmt.Errorf("hidden_desktop_start is Windows-only")
}

func stopHiddenDesktop(id string) (string, error) {
	return "", fmt.Errorf("hidden_desktop_stop is Windows-only")
}
