//go:build windows

package main

// argueSupported is true here because argue_windows.go implements the PEB
// command-line rewrite. See the declaration in spawnto.go.
const argueSupported = true
