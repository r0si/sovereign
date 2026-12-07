//go:build linux || darwin
// +build linux darwin

package main

// argueSupported is false here: the command-line rewrite writes into a Windows
// PEB (argue_windows.go), and no Linux/macOS build has an equivalent. Keeping
// the flag next to that fact is what lets `set_argue` report the truth instead
// of claiming a disguise that never happens.
const argueSupported = false
