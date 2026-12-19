//go:build linux || darwin
// +build linux darwin

package main

// Non-Windows stub for the resident plugin host: PE reflective mapping is
// Windows-only. Every host task reports the honest platform error.

import "fmt"

func hostModulePlatformSupported() error {
	return fmt.Errorf("resident PE module host is Windows-only")
}

func moduleHostLoad(_ []byte, _ string, _ string) (string, error) {
	return "", fmt.Errorf("module_load is Windows-only (PE resident host unavailable on this platform)")
}

func moduleHostLoadFile(_, _, _ string) (string, error) {
	return "", fmt.Errorf("module_load is Windows-only (PE resident host unavailable on this platform)")
}

func moduleHostCall(_, export, _ string) (string, error) {
	return "", fmt.Errorf("module_call: %s (resident PE module host is Windows-only)", export)
}

func moduleHostUnload(id string) (string, error) {
	return "", fmt.Errorf("module_unload: resident PE module host is Windows-only (module %s)", id)
}

func moduleHostListJSON() (string, error) {
	return `{"modules":[],"count":0,"platform":"non-windows","note":"resident PE module host is Windows-only"}`, nil
}
