package main

// Tests for the P3 credential-purge parser and shared enumeration helpers.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPurgeTargetParser(t *testing.T) {
	targets, err := parsePurgeTarget("chrome")
	if err != nil || len(targets) != 1 || targets[0] != "chrome" {
		t.Fatalf("parse chrome = %v %v", targets, err)
	}
	all, err := parsePurgeTarget("ALL")
	if err != nil || len(all) != 7 {
		t.Fatalf("parse all = %v %v", all, err)
	}
	for _, name := range all {
		if !purgeTargets[name] {
			t.Errorf("all included non-target %q", name)
		}
	}
	for _, bad := range []string{"", "edge", "firefox", "chrome|ie", "all,chrome"} {
		if _, err := parsePurgeTarget(bad); err == nil {
			t.Errorf("target %q must be rejected", bad)
		}
	}
}

func TestPurgeUserHomesEnumeratesProfiles(t *testing.T) {
	dir := t.TempDir()
	// Simulate C:\Users with one real profile and one default profile.
	users := filepath.Join(dir, "Users")
	mk := func(p string) {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", p, err)
		}
	}
	mk(filepath.Join(users, "Alice"))
	mk(filepath.Join(users, "Public"))
	mk(filepath.Join(users, "Default"))
	getenv := func(key string) string {
		switch key {
		case "SystemDrive":
			return dir
		case "USERPROFILE":
			return filepath.Join(users, "Alice")
		}
		return ""
	}
	homes := purgeUserHomes("windows", getenv)
	joined := strings.Join(homes, "|")
	if !strings.Contains(joined, filepath.Join(users, "Alice")) {
		t.Fatalf("alice profile missing: %v", homes)
	}
	if strings.Contains(joined, "Public") || strings.Contains(joined, "Default") {
		t.Fatalf("public/default profiles must be skipped: %v", homes)
	}
}

func TestPurgeChromiumLoginDataMatchesPerProfile(t *testing.T) {
	home := t.TempDir()
	base := filepath.Join(home, "AppData", "Local", "Google", "Chrome", "User Data")
	mk := func(p string) {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", p, err)
		}
	}
	mk(filepath.Join(base, "Default"))
	mk(filepath.Join(base, "Profile 1"))
	if err := os.WriteFile(filepath.Join(base, "Default", "Login Data"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "Profile 1", "Login Data"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	files := chromiumLoginDataFiles(home, "chrome")
	if len(files) != 2 {
		t.Fatalf("expected 2 Login Data files, got %v", files)
	}
	for _, f := range files {
		if !strings.HasSuffix(f, "Login Data") {
			t.Errorf("unexpected candidate %q", f)
		}
	}
}
