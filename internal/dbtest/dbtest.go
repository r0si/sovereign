// Package dbtest provides isolated PostgreSQL databases for tests that need
// real driver semantics (transactions, row locks, triggers, migrations).
package dbtest

import (
	"crypto/sha256"
	"fmt"
	"github.com/r0si/sovereign/internal/db"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

var schemaSeq atomic.Uint64

// RequireDSN returns TEST_POSTGRES_DSN. CI must provide a reachable PostgreSQL
// instance; local runs skip when the variable is absent. A configured but
// unreachable database is always fatal so a broken test environment cannot
// masquerade as a skipped suite.
func RequireDSN(t testing.TB) string {
	t.Helper()
	inCI := os.Getenv("CI") != "" || os.Getenv("FORGEC2_CI") == "1"
	dsn := strings.TrimSpace(os.Getenv("TEST_POSTGRES_DSN"))
	if dsn == "" {
		if inCI {
			t.Fatal("TEST_POSTGRES_DSN is required in CI")
		}
		t.Skip("set TEST_POSTGRES_DSN to run PostgreSQL integration tests")
	}
	dbh, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn}), &gorm.Config{})
	if err != nil {
		if inCI {
			t.Fatalf("open PostgreSQL: %v", err)
		}
		t.Skipf("PostgreSQL unreachable: %v", err)
	}
	sqlDB, _ := dbh.DB()
	if sqlDB != nil {
		if err := sqlDB.Ping(); err != nil {
			_ = sqlDB.Close()
			if inCI {
				t.Fatalf("ping PostgreSQL: %v", err)
			}
			t.Skipf("PostgreSQL unreachable: %v", err)
		}
		_ = sqlDB.Close()
	}
	return dsn
}

// Open creates a uniquely named schema, points a new GORM connection at it via
// search_path, and drops the schema during cleanup. Tests never share rows,
// migrations, triggers or temporary objects.
func Open(t testing.TB) (*gorm.DB, string) {
	t.Helper()
	dsn := RequireDSN(t)

	admin, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open PostgreSQL admin connection: %v", err)
	}
	adminSQL, err := admin.DB()
	if err != nil {
		t.Fatalf("get PostgreSQL admin connection: %v", err)
	}
	if err := adminSQL.Ping(); err != nil {
		_ = adminSQL.Close()
		t.Fatalf("ping PostgreSQL: %v", err)
	}

	sum := sha256.Sum256([]byte(t.Name()))
	schema := fmt.Sprintf("test_%x_%d", sum[:8], schemaSeq.Add(1))
	if err := admin.Exec("CREATE SCHEMA " + quoteIdent(schema)).Error; err != nil {
		_ = adminSQL.Close()
		t.Fatalf("create test schema %s: %v", schema, err)
	}

	scopedDSN, err := withSearchPath(dsn, schema)
	if err != nil {
		_ = admin.Exec("DROP SCHEMA " + quoteIdent(schema) + " CASCADE").Error
		_ = adminSQL.Close()
		t.Fatalf("set test search_path: %v", err)
	}
	database, err := gorm.Open(postgres.New(postgres.Config{DSN: scopedDSN}), &gorm.Config{})
	if err != nil {
		_ = admin.Exec("DROP SCHEMA " + quoteIdent(schema) + " CASCADE").Error
		_ = adminSQL.Close()
		t.Fatalf("open PostgreSQL test connection: %v", err)
	}
	testSQL, err := database.DB()
	if err != nil {
		_ = admin.Exec("DROP SCHEMA " + quoteIdent(schema) + " CASCADE").Error
		_ = adminSQL.Close()
		t.Fatalf("get PostgreSQL test connection: %v", err)
	}
	if err := database.AutoMigrate(db.AllModels()...); err != nil {
		_ = admin.Exec("DROP SCHEMA " + quoteIdent(schema) + " CASCADE").Error
		_ = adminSQL.Close()
		t.Fatalf("auto-migrate test schema %s: %v", schema, err)
	}

	t.Cleanup(func() {
		_ = testSQL.Close()
		if err := admin.Exec("DROP SCHEMA IF EXISTS " + quoteIdent(schema) + " CASCADE").Error; err != nil {
			t.Errorf("drop test schema %s: %v", schema, err)
		}
		_ = adminSQL.Close()
	})
	return database, schema
}

func withSearchPath(dsn, schema string) (string, error) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return "", err
		}
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		return u.String(), nil
	}
	// CI and local verification use URL DSNs. Keyword DSNs remain supported;
	// schema is generated from [a-f0-9_] and needs no quoting.
	if strings.Contains(dsn, "search_path=") {
		return "", fmt.Errorf("TEST_POSTGRES_DSN must not set search_path; dbtest isolates it per test")
	}
	return dsn + " search_path=" + schema, nil
}

func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
