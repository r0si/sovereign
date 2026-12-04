//go:build linux
// +build linux

package main

import (
	"strings"
	"testing"
)

// The ydotool keycodes are the Linux input-event-codes; letters follow the
// physical keyboard rows, digits the number row. A wrong code types a different
// character on the victim, which is silent and destructive, so the table is
// pinned against the kernel layout rather than left to review.
func TestYdotoolKeyCodesMatchKernelLayout(t *testing.T) {
	want := map[string]string{
		"q": "16", "w": "17", "e": "18", "r": "19", "t": "20", "y": "21", "u": "22", "i": "23", "o": "24", "p": "25",
		"a": "30", "s": "31", "d": "32", "f": "33", "g": "34", "h": "35", "j": "36", "k": "37", "l": "38",
		"z": "44", "x": "45", "c": "46", "v": "47", "b": "48", "n": "49", "m": "50",
		"0": "11", "1": "2", "2": "3", "3": "4", "4": "5", "5": "6", "6": "7", "7": "8", "8": "9", "9": "10",
		"enter": "28", "tab": "15", "space": "57", "escape": "1", "left": "105", "right": "106", "up": "103", "down": "108",
	}
	for k, code := range want {
		got, ok := ydotoolKeyCode(k)
		if !ok || got != code {
			t.Errorf("ydotoolKeyCode(%q) = %q,%v want %q", k, got, ok, code)
		}
	}
	if _, ok := ydotoolKeyCode("A"); !ok {
		t.Error("uppercase letter should resolve")
	}
	if _, ok := ydotoolKeyCode("nonsense-key"); ok {
		t.Error("unknown key must not resolve")
	}
}

func TestYdotoolKeySpecModifiers(t *testing.T) {
	spec, ok := ydotoolKeySpec("c", []string{"ctrl"})
	if !ok {
		t.Fatal("ctrl+c should resolve")
	}
	if spec != "29:1,46:1,46:0,29:0" {
		t.Fatalf("spec = %q, want 29:1,46:1,46:0,29:0", spec)
	}
}

// TestLinuxSessionDetection pins the Wayland/X11 decision so a Wayland box is
// never handed the X11 capture or injection path.
func TestLinuxSessionDetection(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	t.Setenv("WAYLAND_DISPLAY", "")
	if !linuxSessionIsWayland() {
		t.Error("XDG_SESSION_TYPE=wayland must be detected")
	}
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if linuxSessionIsWayland() {
		t.Error("XDG_SESSION_TYPE=x11 must win over a stray WAYLAND_DISPLAY")
	}
	t.Setenv("XDG_SESSION_TYPE", "")
	if !linuxSessionIsWayland() {
		t.Error("WAYLAND_DISPLAY must be the fallback signal")
	}
	t.Setenv("WAYLAND_DISPLAY", "")
	if linuxSessionIsWayland() {
		t.Error("no signals must mean X11")
	}
}

// TestWaylandWithoutYdotoolExplainsItself proves the failure is diagnosable:
// under Wayland with no ydotool the operator must be told what to install, not
// handed a bare "xdotool failed".
func TestWaylandWithoutYdotoolExplainsItself(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	t.Setenv("PATH", t.TempDir()) // nothing resolvable: no ydotool, no xdotool

	_, err := remoteInputDispatch(`{"type":"move","x":10,"y":20}`)
	if err == nil {
		t.Fatal("Wayland without ydotool must fail")
	}
	if !strings.Contains(err.Error(), "ydotool") || !strings.Contains(err.Error(), "Wayland") {
		t.Fatalf("error does not name the fix: %v", err)
	}
}

// TestX11WithoutToolsExplainsItself covers the plain X11 case.
func TestX11WithoutToolsExplainsItself(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("PATH", t.TempDir())

	_, err := remoteInputDispatch(`{"type":"move","x":10,"y":20}`)
	if err == nil || !strings.Contains(err.Error(), "xdotool") {
		t.Fatalf("X11 without xdotool must say so: %v", err)
	}
}
