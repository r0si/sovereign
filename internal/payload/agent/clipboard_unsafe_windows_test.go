//go:build windows
// +build windows

package main

import "unsafe"

// unsafePointerOfUint16 returns the address of a []uint16's backing array, for the
// clipboard tests that feed raw allocations to the decode helpers.
func unsafePointerOfUint16(units []uint16) unsafe.Pointer {
	if len(units) == 0 {
		return nil
	}
	return unsafe.Pointer(&units[0])
}
