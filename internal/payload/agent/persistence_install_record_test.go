//go:build linux || windows || darwin

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// withPersistenceState isolates the install record and the startup env for one
// test, restoring the globals afterwards.
func withPersistenceState(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	prevPath := persistedCronPath
	prevPrefix := persistencePrefix
	prevManifest := persistenceManifestPathFn
	persistedCronPath = ""
	persistencePrefix = "TestAgent"
	persistenceManifestPathFn = func() string { return filepath.Join(dir, "persistence") }
	t.Cleanup(func() {
		persistedCronPath = prevPath
		persistencePrefix = prevPrefix
		persistenceManifestPathFn = prevManifest
	})
	return dir
}

// TestCronRemovalMatchesInstalledPath pins the defect: removal used to match the
// crontab line by the CURRENT executable path, so after the payload was moved or
// updated the old @reboot entry was never deleted.
func TestCronRemovalMatchesInstalledPath(t *testing.T) {
	dir := withPersistenceState(t)
	installed := filepath.Join(dir, "old", "agent")
	moved := filepath.Join(dir, "new", "agent")
	persistedCronPath = installed
	cron := "@reboot " + installed + "\n0 3 * * * /usr/bin/backup\n"
	got := filterCronLines(cron, cronRemovalPaths(moved))
	want := "0 3 * * * /usr/bin/backup\n"
	if got != want {
		t.Fatalf("cron after removal = %q, want %q", got, want)
	}
	// The unrelated entry must survive a second pass.
	if again := filterCronLines(got, cronRemovalPaths(moved)); again != got {
		t.Fatalf("second pass changed unrelated lines: %q", again)
	}
}

func TestCronRemovalUsesManifest(t *testing.T) {
	dir := withPersistenceState(t)
	installed := filepath.Join(dir, "manifest", "agent")
	savePersistenceManifest(installed)
	cron := "@reboot " + installed + "\n"
	if got := filterCronLines(cron, cronRemovalPaths(filepath.Join(dir, "elsewhere"))); got != "" {
		t.Fatalf("manifest path not matched: %q", got)
	}
}

func TestCronRemovalKeepsUnrelatedLines(t *testing.T) {
	dir := withPersistenceState(t)
	current := filepath.Join(dir, "current", "agent")
	cron := "*/5 * * * * /usr/bin/other\n@reboot " + current + "\n"
	got := filterCronLines(cron, cronRemovalPaths(current))
	if got != "*/5 * * * * /usr/bin/other\n" {
		t.Fatalf("cron = %q", got)
	}
}

func TestCronRemovalDedupesPaths(t *testing.T) {
	dir := withPersistenceState(t)
	p := filepath.Join(dir, "agent")
	persistedCronPath = p
	savePersistenceManifest(p)
	paths := cronRemovalPaths(p)
	if len(paths) != 1 || paths[0] != p {
		t.Fatalf("paths = %v, want exactly [%s]", paths, p)
	}
}

func TestPersistenceManifestRoundTrip(t *testing.T) {
	withPersistenceState(t)
	if got := loadPersistenceManifest(); got != nil {
		t.Fatalf("empty manifest = %v, want nil", got)
	}
	savePersistenceManifest("/opt/a/agent", "  ", "/home/u/.config/autostart/x.desktop")
	want := []string{"/opt/a/agent", "/home/u/.config/autostart/x.desktop"}
	got := loadPersistenceManifest()
	if len(got) != len(want) {
		t.Fatalf("manifest = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("manifest[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	clearPersistenceManifest()
	if got := loadPersistenceManifest(); got != nil {
		t.Fatalf("manifest survived clear: %v", got)
	}
}

func TestStartupDirsCoverBothEnvRoots(t *testing.T) {
	dir := withPersistenceState(t)
	t.Setenv("APPDATA", filepath.Join(dir, "roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "local"))
	dirs := startupDirs()
	if len(dirs) != 2 {
		t.Fatalf("startupDirs = %v, want both roots", dirs)
	}
	seen := map[string]bool{}
	for _, d := range dirs {
		seen[d] = true
	}
	for _, want := range []string{
		filepath.Join(dir, "roaming", `Microsoft\Windows\Start Menu\Programs\Startup`),
		filepath.Join(dir, "local", `Microsoft\Windows\Start Menu\Programs\Startup`),
	} {
		if !seen[want] {
			t.Fatalf("startupDirs missing %q: %v", want, dirs)
		}
	}
	// Unset both: no phantom entry.
	t.Setenv("APPDATA", "")
	t.Setenv("LOCALAPPDATA", "")
	if dirs := startupDirs(); len(dirs) != 0 {
		t.Fatalf("startupDirs without env = %v, want none", dirs)
	}
}

func TestPersistenceNamesCoverStartupVariants(t *testing.T) {
	names := persistenceNames("startup_file", "TestAgent")
	want := map[string]bool{"svchost.exe": true, "TestAgent.exe": true}
	if len(names) != len(want) {
		t.Fatalf("startup names = %v, want %v", names, want)
	}
	for _, n := range names {
		if !want[n] {
			t.Fatalf("unexpected startup name %q", n)
		}
	}
}

// TestCopyFileWithSyncSkipsIdentical keeps a repeated install from rewriting the
// startup artifact (which would fight a running copy on Windows).
func TestCopyFileWithSyncSkipsIdentical(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.exe")
	dst := filepath.Join(dir, "dst.exe")
	if err := os.WriteFile(src, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	if copied, err := copyFileWithSync(src, dst); err != nil || !copied {
		t.Fatalf("first copy = %v, %v; want true, nil", copied, err)
	}
	if copied, err := copyFileWithSync(src, dst); err != nil || copied {
		t.Fatalf("second copy = %v, %v; want false, nil (identical)", copied, err)
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "payload" {
		t.Fatalf("dst = %q, %v", got, err)
	}
	if err := os.WriteFile(src, []byte("payload-v2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if copied, err := copyFileWithSync(src, dst); err != nil || !copied {
		t.Fatalf("changed source copy = %v, %v; want true, nil", copied, err)
	}
	if got, _ := os.ReadFile(dst); string(got) != "payload-v2" {
		t.Fatalf("dst not updated: %q", got)
	}
}
