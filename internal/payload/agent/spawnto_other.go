//go:build linux || darwin

package main

// argueChildCommandLine is Windows-only: the PEB layout it rewrites does not
// exist on Linux/macOS. Keeping the stub here (instead of build tags at every
// call site) lets the injection paths call it unconditionally.
func argueChildCommandLine(uintptr, string) error { return nil }
