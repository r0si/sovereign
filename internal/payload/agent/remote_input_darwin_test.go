//go:build darwin
// +build darwin

package main

import (
	"strings"
	"testing"
)

func TestDarwinPointerInjectionIsRefusedHonestly(t *testing.T) {
	if _, err := remoteInputDispatch(`{"type":"mouse_down","x":1,"y":2,"button":"left"}`); err == nil || !strings.Contains(err.Error(), "pointer injection is not available") {
		t.Fatalf("macOS pointer down error = %v", err)
	}
}

// TestDarwinKeyUpIsRefused proves the agent does not claim a release it never
// performed. System Events presses and releases in one call, so a held-key
// release cannot be honoured; answering "released" was a success with no effect.
func TestDarwinKeyUpIsRefused(t *testing.T) {
	out, err := remoteInputDispatch(`{"type":"key_up","key":"c"}`)
	if err == nil {
		t.Fatalf("macOS key_up reported success (%q); it must refuse", out)
	}
	if !strings.Contains(err.Error(), "key_up is not supported on macOS") {
		t.Fatalf("error does not explain the refusal: %v", err)
	}
}

func TestDarwinKeyDownUsesFullKeyScript(t *testing.T) {
	script, ok := darwinKeyScript("c", []string{"ctrl"})
	if !ok || !strings.Contains(script, `keystroke "c"`) || !strings.Contains(script, "control down") {
		t.Fatalf("darwin key_down script = %q, %v", script, ok)
	}
}
