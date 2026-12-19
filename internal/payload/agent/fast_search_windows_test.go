//go:build windows
// +build windows

package main

// Windows-only parser test for the USN reader's volume-root validation.

import "testing"

func TestFastSearchVolumeDevicePath(t *testing.T) {
	if _, err := volumeDevicePath(`C:\Secret\sub`); err == nil {
		t.Fatal("non-volume-root path must be rejected by the USN reader")
	}
	for _, in := range []string{`C:\`, `C:`, `c:/`} {
		want := `\\.\` + string(in[0]) + `:`
		if in[0] == 'c' {
			want = `\\.\c:`
		}
		if got, err := volumeDevicePath(in); err != nil || got != want {
			t.Fatalf("volumeDevicePath(%q) = %q, %v (want %q)", in, got, err, want)
		}
	}
	if _, err := volumeDevicePath(`CC:\`); err == nil {
		t.Fatal("malformed drive root must be rejected")
	}
}
