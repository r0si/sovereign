//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"strings"
	"testing"
)

// TestValidateModuleImageForHost uses the synthetic PE64 fixture from
// pe_exports_test.go (no Windows APIs involved) to pin the checks exec_module
// runs before it allocates or maps anything.
func TestValidateModuleImageForHost(t *testing.T) {
	image := buildSyntheticPE(t, []syntheticExport{
		{name: "NtClose"},
		{name: "ForwardedThing", forwarded: "other.NtThing"},
	})
	if err := validateModuleImageForHost(image, "NtClose", "amd64", true); err != nil {
		t.Fatalf("valid PE64 image + export refused: %v", err)
	}
	// Wrong host architecture: a module must never be mapped into a process
	// that cannot execute its machine code.
	if err := validateModuleImageForHost(image, "NtClose", "arm64", true); err == nil || !strings.Contains(err.Error(), "amd64") {
		t.Fatalf("arch mismatch accepted or wrong message: %v", err)
	}
	// Wrong bitness.
	if err := validateModuleImageForHost(image, "NtClose", "amd64", false); err == nil || !strings.Contains(err.Error(), "bitness") {
		t.Fatalf("bitness mismatch accepted or wrong message: %v", err)
	}
	// Missing export.
	if err := validateModuleImageForHost(image, "NotExported", "amd64", true); err == nil {
		t.Fatal("missing export accepted")
	}
	// A forwarder resolves to a string, not code.
	if err := validateModuleImageForHost(image, "ForwardedThing", "amd64", true); err == nil {
		t.Fatal("forwarded export accepted")
	}
	// Non-PE and empty export names.
	if err := validateModuleImageForHost([]byte("MZ-not-a-pe"), "Run", "amd64", true); err == nil {
		t.Fatal("garbage image accepted")
	}
	if err := validateModuleImageForHost(image, "", "amd64", true); err == nil {
		t.Fatal("empty export name accepted")
	}
}
