//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

// Persistence installers report the artifacts they actually created, so a
// remove step deletes exactly those. Before this, removal guessed the names:
// on Linux it matched the crontab line by the CURRENT executable path (which
// changes when the payload is moved or updated, leaving the old @reboot entry
// behind forever), and on Windows the startup-folder cleanup only knew its own
// two names while the installer also drops a hidden copy under
// %APPDATA%\Microsoft\Crypto\RSA.

// persistedCronPath is the executable path the @reboot crontab entry points at.
// Set when the entry is installed or found, read by removePersistenceLinux.
var persistedCronPath string

// persistenceManifestPathFn is the manifest location. A variable so tests can
// point it at a temp directory instead of the real agent state folder.
var persistenceManifestPathFn = func() string {
	return getBeaconStateFilePath("persistence")
}

// persistenceManifestPath records installed artifacts for a later removal in a
// different process (an operator removing persistence after a restart has no
// in-memory record).
func persistenceManifestPath() string {
	return persistenceManifestPathFn()
}

// savePersistenceManifest records the installed artifact paths, one per line.
// Best effort: a failed write only costs precise removal, never the install.
func savePersistenceManifest(entries ...string) {
	var kept []string
	for _, e := range entries {
		if e = strings.TrimSpace(e); e != "" {
			kept = append(kept, e)
		}
	}
	if len(kept) == 0 {
		return
	}
	_ = writeStateFileAtomic(persistenceManifestPath(), []byte(strings.Join(kept, "\n")+"\n"), 0o600, false)
}

// loadPersistenceManifest returns the recorded artifact paths.
func loadPersistenceManifest() []string {
	data, err := os.ReadFile(persistenceManifestPath())
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// clearPersistenceManifest forgets the record once everything is removed.
func clearPersistenceManifest() {
	_ = os.Remove(persistenceManifestPath())
}

// startupDirs returns every startup folder the installers may have written to.
// The auto-install path uses %APPDATA%; the explicit one falls back to
// %LOCALAPPDATA% when APPDATA is unset, so cleanup must look at both.
func startupDirs() []string {
	var dirs []string
	for _, base := range []string{os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")} {
		if base == "" {
			continue
		}
		dirs = append(dirs, filepath.Join(base, `Microsoft\Windows\Start Menu\Programs\Startup`))
	}
	return dirs
}

// cronRemovalPaths collects every executable path a cron entry might point at:
// the one installed in this process, the one recorded on disk, and where the
// binary runs from now.
func cronRemovalPaths(currentExe string) []string {
	paths := []string{currentExe}
	if persistedCronPath != "" {
		paths = append(paths, persistedCronPath)
	}
	for _, entry := range loadPersistenceManifest() {
		if strings.Contains(entry, string(filepath.Separator)) && !strings.HasSuffix(entry, ".desktop") {
			paths = append(paths, entry)
		}
	}
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// filterCronLines drops every crontab line that references one of paths,
// keeping the rest byte for byte (including the trailing newline shape).
func filterCronLines(crontab string, paths []string) string {
	lines := strings.Split(crontab, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		drop := false
		for _, p := range paths {
			if p != "" && strings.Contains(line, p) {
				drop = true
				break
			}
		}
		if !drop {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// copyFileWithSync copies src to dst and flushes it before closing. Returns
// copied=false when dst already holds identical bytes, so a repeated install
// does not rewrite (and re-timestamp) the artifact. An unsynced copy of the
// payload is a startup entry that can be zero-length after a power cut.
// An existing short/incomplete dst is replaced rather than trusted.
func copyFileWithSync(src, dst string) (bool, error) {
	incoming, err := os.ReadFile(src)
	if err != nil {
		return false, err
	}
	if existing, err := os.ReadFile(dst); err == nil && bytes.Equal(existing, incoming) {
		return false, nil
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0755)
	if err != nil {
		return false, err
	}
	if _, err := out.Write(incoming); err != nil {
		out.Close()
		os.Remove(dst)
		return false, err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(dst)
		return false, err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return false, err
	}
	return true, nil
}
