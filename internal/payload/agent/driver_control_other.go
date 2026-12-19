//go:build linux || darwin
// +build linux darwin

package main

// Non-Windows stubs for the BYOVD control-plane tasks. Both are Windows-only
// (kernel driver services and DeviceIoControl are Win32 concepts).

import "fmt"

func driverIoctlWindows(_ driverIoctlRequest) (string, error) {
	return "", fmt.Errorf("driver_ioctl is Windows-only")
}

func driverUnloadWindows(_ string) (string, error) {
	return "", fmt.Errorf("driver_unload is Windows-only")
}
