//go:build darwin
// +build darwin

package main

import (
	"strings"
	"testing"
)

func TestDarwinHeldInputFallback(t *testing.T) {
	if _, err := remoteInputDispatch(`{"type":"mouse_down","x":1,"y":2,"button":"left"}`); err == nil || !strings.Contains(err.Error(), "pointer injection is not available") {
		t.Fatalf("macOS pointer down error = %v", err)
	}
	if _, err := remoteInputDispatch(`{"type":"key_up","key":"c"}`); err != nil {
		t.Fatalf("macOS key_up fallback: %v", err)
	}
}

func TestDarwinKeyDownUsesFullKeyScript(t *testing.T) {
	script, ok := darwinKeyScript("c", []string{"ctrl"})
	if !ok || !strings.Contains(script, `keystroke "c"`) || !strings.Contains(script, "control down") {
		t.Fatalf("darwin key_down script = %q, %v", script, ok)
	}
}
