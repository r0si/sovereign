//go:build linux || darwin
// +build linux darwin

package main

// Non-Windows stub for the NTFS USN reader. The USN journal is an NTFS
// feature, so runFileFastSearch receives an honest error here and performs
// its documented file_search fallback (on Linux an optional locate/find
// restricted walk is not attempted: the portable walk is the fallback).

import "fmt"

func readUSNRecords(_ fastSearchOpts) ([]usnRecord, int, bool, string, error) {
	return nil, 0, false, "", fmt.Errorf("file_fast_search: NTFS USN journal is Windows-only")
}
