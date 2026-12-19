package main

// Tests for the P4 resident plugin host parsers and registry bookkeeping.
// The actual PE mapping is Windows-only and not exercised here; these cover
// the command parsing, validation and in-memory registry behaviour.

import (
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestModuleLoadParseCommand(t *testing.T) {
	export, args, err := parseModuleLoadCommand("")
	if err != nil || export != "Run" || args != "" {
		t.Fatalf("empty = %q %q %v", export, args, err)
	}
	export, args, err = parseModuleLoadCommand("Run|hello world")
	if err != nil || export != "Run" || args != "hello world" {
		t.Fatalf("export|args = %q %q %v", export, args, err)
	}
	export, _, err = parseModuleLoadCommand("|args-only")
	if err != nil || export != "Run" {
		t.Fatalf("empty export must default to Run: %q %v", export, err)
	}
	for _, bad := range []string{"1bad", "bad name", "a|b\nc", "a|" + strings.Repeat("x", 5000)} {
		if _, _, err := parseModuleLoadCommand(bad); err == nil {
			t.Errorf("module_load command %q must be rejected", bad)
		}
	}
}

func TestModuleCallParseCommand(t *testing.T) {
	id, export, args, err := parseModuleCallCommand("mod-abcd1234|Run|arg1")
	if err != nil || id != "mod-abcd1234" || export != "Run" || args != "arg1" {
		t.Fatalf("parse = %q %q %q %v", id, export, args, err)
	}
	id, export, args, err = parseModuleCallCommand("mod-abcd1234|Ping")
	if err != nil || export != "Ping" || args != "" {
		t.Fatalf("two-field parse = %q %q %q %v", id, export, args, err)
	}
	for _, bad := range []string{"", "mod-abcd1234", "notamodule|Run", "mod-|Run", "mod-abcd1234|1bad", "mod-ab cd|Run"} {
		if _, _, _, err := parseModuleCallCommand(bad); err == nil {
			t.Errorf("module_call %q must be rejected", bad)
		}
	}
}

func TestModuleIDValidationAndUnloadParse(t *testing.T) {
	for _, ok := range []string{"mod-abcd1234", "mod-1", "mod-Ab_c9"} {
		if !validHostModuleID(ok) {
			t.Errorf("valid id %q rejected", ok)
		}
	}
	for _, bad := range []string{"", "mod-", "mod-ab|cd", "mod-ab cd", "mod-" + strings.Repeat("a", 40), "xx-abcd"} {
		if validHostModuleID(bad) {
			t.Errorf("invalid id %q accepted", bad)
		}
	}
	if _, err := parseModuleUnloadCommand("mod-abcd1234"); err != nil {
		t.Fatalf("unload parse: %v", err)
	}
	if _, err := parseModuleUnloadCommand("bad id"); err == nil {
		t.Fatal("unload with bad id must be rejected")
	}
}

func TestModuleImageDecodeValidation(t *testing.T) {
	// Empty data → explicit error.
	if _, err := decodeHostModuleImage("   "); err == nil {
		t.Fatal("empty image data must be refused")
	}
	// Non-base64 → explicit error.
	if _, err := decodeHostModuleImage("!!!notbase64!!!"); err == nil {
		t.Fatal("non-base64 data must be refused")
	}
	// Valid base64 of non-PE bytes → the shared PE contract refuses it.
	notPE := base64.StdEncoding.EncodeToString([]byte("this is not a PE image at all, just text padding for the check......"))
	if _, err := decodeHostModuleImage(notPE); err == nil {
		t.Fatal("non-PE module must be refused by the shared static contract")
	}
}

func TestHostModuleRegistryBookkeeping(t *testing.T) {
	hostModuleReleaseAll()
	defer hostModuleReleaseAll()

	m1 := &hostModule{ID: newHostModuleID(), Name: "a", Base: 0x1000, Entry: "Run"}
	m2 := &hostModule{ID: newHostModuleID(), Name: "b", Base: 0x2000, Entry: "Run"}
	if m1.ID == m2.ID {
		t.Fatal("module ids must be unique")
	}
	if err := hostModuleInsert(m1); err != nil {
		t.Fatalf("insert m1: %v", err)
	}
	if err := hostModuleInsert(m2); err != nil {
		t.Fatalf("insert m2: %v", err)
	}
	if hostModuleCount() != 2 {
		t.Fatalf("count = %d, want 2", hostModuleCount())
	}
	list := hostModuleList()
	if len(list) != 2 {
		t.Fatalf("list len = %d", len(list))
	}
	jsonText, err := json.Marshal(map[string]any{"modules": list, "count": len(list)})
	if err != nil || !strings.Contains(string(jsonText), m1.ID) {
		t.Fatalf("module_list snapshot json missing id: %s err=%v", jsonText, err)
	}
	if got, ok := hostModuleGet(m1.ID); !ok || got.Base != 0x1000 {
		t.Fatalf("get m1 = %+v %v", got, ok)
	}
	removed, ok := hostModuleRemove(m1.ID)
	if !ok || removed.ID != m1.ID || hostModuleCount() != 1 {
		t.Fatalf("remove m1 failed: ok=%v count=%d", ok, hostModuleCount())
	}
	if _, ok := hostModuleRemove(m1.ID); ok {
		t.Fatal("removing a missing id must report not found")
	}
}

func TestHostModuleResidentCap(t *testing.T) {
	hostModuleReleaseAll()
	defer hostModuleReleaseAll()
	for i := 0; i < hostModuleMaxResident; i++ {
		if err := hostModuleInsert(&hostModule{ID: newHostModuleID(), Base: uintptr(0x1000 + i)}); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}
	if err := hostModuleInsert(&hostModule{ID: newHostModuleID()}); err == nil {
		t.Fatal("insert beyond the resident cap must fail")
	}
	if hostModuleCount() != hostModuleMaxResident {
		t.Fatalf("count = %d, want cap %d", hostModuleCount(), hostModuleMaxResident)
	}
}

func TestModuleHostWatchDirResolution(t *testing.T) {
	orig := getModuleHostWatchDir()
	defer func() { _ = setModuleHostWatchDir(orig) }()

	if got := resolveModuleHostWatchDir(""); got != "" {
		t.Fatalf("empty watch dir resolved to %q", got)
	}
	if got := resolveModuleHostWatchDir("   "); got != "" {
		t.Fatalf("blank watch dir resolved to %q", got)
	}
	abs := filepath.Join(t.TempDir(), "OtherPlugins")
	if got := resolveModuleHostWatchDir(abs); got != filepath.Clean(abs) {
		t.Fatalf("absolute watch dir = %q, want %q", got, filepath.Clean(abs))
	}
	rel := resolveModuleHostWatchDir("OtherPlugins")
	if !filepath.IsAbs(rel) || filepath.Base(rel) != "OtherPlugins" {
		t.Fatalf("relative watch dir = %q, want absolute .../OtherPlugins", rel)
	}
	if !setModuleHostWatchDir("  OtherPlugins  ") {
		t.Fatal("valid watch dir rejected")
	}
	if got := getModuleHostWatchDir(); got != "OtherPlugins" {
		t.Fatalf("getModuleHostWatchDir() = %q, want OtherPlugins", got)
	}
	if setModuleHostWatchDir("bad\npath") {
		t.Fatal("newline watch dir accepted")
	}
	if got := getModuleHostWatchDir(); got != "OtherPlugins" {
		t.Fatalf("invalid update changed watch dir to %q", got)
	}
}

func TestModuleHostWatchErrorsBounded(t *testing.T) {
	setHostModuleWatchErrors(make([]string, 40))
	defer setHostModuleWatchErrors(nil)
	_, errs, last := hostModuleWatchInfo()
	if len(errs) != 32 {
		t.Fatalf("watch errors len = %d, want 32", len(errs))
	}
	if last.IsZero() {
		t.Fatal("watch last scan time was not recorded")
	}
}
