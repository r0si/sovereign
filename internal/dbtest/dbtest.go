// Package dbtest provides isolated SQLite databases for tests that need
// real on-disk driver semantics (transactions, pragmas, migrations).
package dbtest

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/r0si/sovereign/internal/db"
	"gorm.io/gorm"
)

// Open creates a private SQLite database file in t.TempDir() and migrates all models.
func Open(t testing.TB) (*gorm.DB, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := gorm.Open(sqlite.Open(dbPath+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open SQLite test connection: %v", err)
	}
	testSQL, err := database.DB()
	if err != nil {
		t.Fatalf("get SQLite test connection: %v", err)
	}
	testSQL.SetMaxOpenConns(1)
	testSQL.SetMaxIdleConns(1)
	if err := database.AutoMigrate(db.AllModels()...); err != nil {
		_ = testSQL.Close()
		t.Fatalf("AutoMigrate: %v", err)
	}
	t.Cleanup(func() {
		_ = testSQL.Close()
	})
	return database, dbPath
}
