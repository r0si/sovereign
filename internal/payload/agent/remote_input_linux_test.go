//go:build linux
// +build linux

package main

import "testing"

func TestXdotoolKeyNameHeldModifiers(t *testing.T) {
	for key, want := range map[string]string{
		"ctrl": "Control_L", "control": "Control_L",
		"alt": "Alt_L", "shift": "Shift_L", "meta": "Super_L",
	} {
		got, ok := xdotoolKeyName(key)
		if !ok || got != want {
			t.Fatalf("xdotoolKeyName(%q) = %q, %v; want %q", key, got, ok, want)
		}
	}
}

func TestXdotoolMouseButtonHeldTransitions(t *testing.T) {
	for button, want := range map[string]string{
		"": "1", "left": "1", "right": "3", "middle": "2", " RIGHT ": "3",
	} {
		got, ok := xdotoolMouseButton(button)
		if !ok || got != want {
			t.Fatalf("xdotoolMouseButton(%q) = %q, %v; want %q, true", button, got, ok, want)
		}
	}
	if _, ok := xdotoolMouseButton("thumb"); ok {
		t.Fatal("unsupported button accepted")
	}
}
