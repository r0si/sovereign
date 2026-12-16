package db

import (
	"fmt"
	"log/slog"
	"os"
)

const restoreCandidateSuffix = ".restore-pending"

// RestoreCandidatePath is the staged restore file consumed at the next startup
// and after the live connection closes during shutdown.
func RestoreCandidatePath(dbPath string) string {
	return dbPath + restoreCandidateSuffix
}

// ApplyPendingRestore swaps a staged database into place. It is safe to call
// on every startup and shutdown: no staged file means no work. An invalid
// candidate is left untouched with an error so the operator can inspect or
// delete it; a failed swap restores the old file.
func ApplyPendingRestore(dbPath string) error {
	candidate := RestoreCandidatePath(dbPath)
	if _, err := os.Stat(candidate); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat staged restore: %w", err)
	}
	if err := VerifySQLiteFile(candidate); err != nil {
		return fmt.Errorf("staged restore rejected: %w", err)
	}

	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(dbPath + suffix); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove database sidecar %s: %w", suffix, err)
		}
	}

	previous := dbPath + ".restore-old"
	_ = os.Remove(previous)
	hadLive := false
	if _, err := os.Stat(dbPath); err == nil {
		if err := os.Rename(dbPath, previous); err != nil {
			return fmt.Errorf("move live database aside: %w", err)
		}
		hadLive = true
	}
	if err := os.Rename(candidate, dbPath); err != nil {
		if hadLive {
			_ = os.Rename(previous, dbPath)
		}
		return fmt.Errorf("install staged restore: %w", err)
	}
	if hadLive {
		_ = os.Remove(previous)
	}
	slog.Info("Staged database restore applied", "path", dbPath)
	return nil
}
