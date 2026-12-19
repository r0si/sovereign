//go:build linux || darwin
// +build linux darwin

package main

// Non-Windows stubs for the kernel rootkit tasks: minifilter-style file and
// registry hiding plus driver-triggered injection are Windows kernel features.

import "fmt"

func rootkitLoad(_ string, _ string) (string, error) {
	return "", fmt.Errorf("rootkit_load is Windows-only")
}

func rootkitUnload(_ string) (string, error) {
	return "", fmt.Errorf("rootkit_unload is Windows-only")
}

func rootkitStatus() (string, error) {
	return "", fmt.Errorf("rootkit_status is Windows-only")
}

func rootkitHideChange(_ bool, _ string, _ string) (string, error) {
	return "", fmt.Errorf("rootkit_hide is Windows-only")
}

func rootkitProtectChange(_ bool, _ string) (string, error) {
	return "", fmt.Errorf("rootkit_protect is Windows-only")
}

func rootkitInject(_ uint32, _ []byte) (string, error) {
	return "", fmt.Errorf("rootkit_inject is Windows-only")
}
