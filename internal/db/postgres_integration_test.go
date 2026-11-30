package db_test

import (
	"testing"

	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/dbtest"
)

func TestPostgresIntegrationMigrationBootstrapIsIdempotent(t *testing.T) {
	database, schema := dbtest.Open(t)
	if schema == "" {
		t.Fatal("dbtest returned an empty schema")
	}
	for pass := 0; pass < 2; pass++ {
		if err := database.AutoMigrate(db.AllModels()...); err != nil {
			t.Fatalf("AutoMigrate pass %d: %v", pass+1, err)
		}
	}
	for _, table := range []string{"tenants", "implants", "tasks", "audit_logs"} {
		if !database.Migrator().HasTable(table) {
			t.Fatalf("migration did not create %s", table)
		}
	}
	if !database.Migrator().HasColumn(&db.Task{}, "tenant_id") {
		t.Fatal("migration did not create tasks.tenant_id")
	}
}
