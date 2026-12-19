//go:build linux || darwin
// +build linux darwin

package main

// Non-Windows stubs for the Defender exclusion tasks: Windows Defender is a
// Windows component, so every one of them reports an explicit Windows-only
// error instead of pretending to succeed.

import "fmt"

func defenderExcludeList() (string, error) {
	return "", fmt.Errorf("defender_exclude_list is Windows-only")
}

func defenderExcludeChange(action, kind, value string) (string, error) {
	return "", fmt.Errorf("defender_exclude_%s is Windows-only", action)
}
