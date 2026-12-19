//go:build linux || darwin
// +build linux darwin

package main

// Non-Windows stub for qq_key_extract: the QQ/NTQQ client process layout and
// memory reader are Windows-only, so the task reports an explicit error.

import "fmt"

func qqKeyExtractPlatform(pid int, name string) (qqKeyReport, error) {
	return qqKeyReport{Process: name, PID: pid}, fmt.Errorf("qq_key_extract is Windows-only")
}
