package db

import (
	"log/slog"
	"path/filepath"
	"testing"
	"time"
)

// TestSQLitePoolConfig pins the invariant that the SQLite connection pool is
// clamped to a single writer connection.
func TestSQLitePoolConfig(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pool.db")
	database, err := InitDBWithDriver("sqlite", "", dbPath, slog.LevelWarn, 1, 1, time.Minute)
	if err != nil {
		t.Fatalf("InitDBWithDriver: %v", err)
	}
	sqlDB, err := database.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	stats := sqlDB.Stats()
	if stats.MaxOpenConnections != 1 {
		t.Fatalf("sqlite pool max_open_conns = %d, want 1 (single writer deployment)", stats.MaxOpenConnections)
	}
}

// TestSQLiteForeignKeysEnforced proves that foreign key enforcement is active
// on a fresh SQLite database.
func TestSQLiteForeignKeysEnforced(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "fk-enforced.db")
	database, err := InitDBWithDriver("sqlite", "", dbPath, slog.LevelWarn, 1, 1, time.Minute)
	if err != nil {
		t.Fatalf("InitDBWithDriver: %v", err)
	}
	sqlDB, err := database.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	_ = database.Exec(`CREATE TABLE fk_parent (id INTEGER PRIMARY KEY)`).Error
	_ = database.Exec(`CREATE TABLE fk_child (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES fk_parent(id))`).Error
	_ = database.Exec(`INSERT INTO fk_parent (id) VALUES (1)`).Error

	if res := database.Exec(`INSERT INTO fk_child (id, parent_id) VALUES (1, 999)`); res.Error == nil {
		t.Fatal("an orphan row was accepted: foreign key enforcement is not active")
	}
}

func TestSQLiteSimpleQuery(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "query.db")
	database, err := InitDBWithDriver("sqlite", "", dbPath, slog.LevelWarn, 1, 1, time.Minute)
	if err != nil {
		t.Fatalf("InitDBWithDriver: %v", err)
	}
	sqlDB, err := database.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	var result int
	if err := database.Raw("SELECT 1").Scan(&result).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if result != 1 {
		t.Fatalf("unexpected result: %d", result)
	}
}
