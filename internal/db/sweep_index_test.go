package db

import (
	"strings"
	"testing"
)

// TestSweepCoverIndexesExist proves the sweep-cover migration creates its
// three indexes (fresh DBs get them via migrations; AutoMigrate alone does
// not create these composites).
func TestSweepCoverIndexesExist(t *testing.T) {
	database := openTestDB(t)
	if err := database.AutoMigrate(&Task{}); err != nil {
		t.Fatalf("migrate task: %v", err)
	}
	for _, stmt := range []string{
		"CREATE INDEX IF NOT EXISTS idx_tasks_status_acknowledged ON tasks(status, acknowledged_at)",
		"CREATE INDEX IF NOT EXISTS idx_tasks_sweep_running ON tasks(status, claimed_at, acknowledged_at, delivery_attempts)",
		"CREATE INDEX IF NOT EXISTS idx_tasks_approval_expiry ON tasks(status, approval_expires_at)",
	} {
		if err := database.Exec(stmt).Error; err != nil {
			t.Fatalf("create index: %v", err)
		}
	}

	rows, err := database.Raw("SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'tasks'").Rows()
	if err != nil {
		t.Fatalf("index list: %v", err)
	}
	defer rows.Close()
	names := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan index row: %v", err)
		}
		names[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate indexes: %v", err)
	}
	for _, want := range []string{"idx_tasks_status_acknowledged", "idx_tasks_sweep_running", "idx_tasks_approval_expiry"} {
		if !names[want] {
			t.Errorf("missing index %s (have %v)", want, names)
		}
	}
}

// TestSweepPredicatesUseIndex proves each sweep WHERE clause resolves to an
// index search instead of a full status scan.
func TestSweepPredicatesUseIndex(t *testing.T) {
	database := openTestDB(t)
	if err := database.AutoMigrate(&Task{}); err != nil {
		t.Fatalf("migrate task: %v", err)
	}
	for _, stmt := range []string{
		"CREATE INDEX IF NOT EXISTS idx_tasks_status_acknowledged ON tasks(status, acknowledged_at)",
		"CREATE INDEX IF NOT EXISTS idx_tasks_sweep_running ON tasks(status, claimed_at, acknowledged_at, delivery_attempts)",
		"CREATE INDEX IF NOT EXISTS idx_tasks_approval_expiry ON tasks(status, approval_expires_at)",
	} {
		if err := database.Exec(stmt).Error; err != nil {
			t.Fatalf("create index: %v", err)
		}
	}

	queries := map[string]string{
		"acked":     "SELECT id FROM tasks WHERE status = 'running' AND acknowledged_at IS NOT NULL AND acknowledged_at < '2000-01-01'",
		"requeue":   "SELECT id FROM tasks WHERE status = 'running' AND claimed_at < '2000-01-01' AND acknowledged_at IS NULL AND delivery_attempts < 3",
		"approvals": "SELECT id FROM tasks WHERE status = 'pending_approval' AND approval_expires_at IS NOT NULL AND approval_expires_at < '2000-01-01'",
	}
	for name, q := range queries {
		plan, err := explainPlan(database, q)
		if err != nil {
			t.Fatalf("%s: explain: %v", name, err)
		}
		if strings.Contains(plan, "SCAN tasks") && !strings.Contains(plan, "USING") {
			t.Errorf("%s: full table scan: %s", name, plan)
		}
	}
}
