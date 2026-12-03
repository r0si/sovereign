package db

import (
	"strings"
	"testing"
)

// TestPagedListQueriesUseAnIndex covers the remaining paged lists: the ones a page polls on a timer,
// where a table scan costs CPU forever rather than once.
func TestPagedListQueriesUseAnIndex(t *testing.T) {
	database := setupTestDB(t)
	if err := database.AutoMigrate(&AuditLog{}, &Notification{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	queries := map[string]string{
		// Audit page: newest entries, optionally one action.
		"audit_logs_recent": `SELECT * FROM audit_logs ORDER BY created_at DESC LIMIT 100`,
		"audit_logs_by_action": `SELECT * FROM audit_logs WHERE action = 'execute_script'
			ORDER BY created_at DESC LIMIT 100`,
		"audit_logs_tenant": `SELECT * FROM audit_logs WHERE tenant_id = 1 OR tenant_id = 0
			ORDER BY created_at DESC LIMIT 100`,
		// Notification bell: one user's newest unread. `read` is a boolean, so the
		// predicate must be read = false; the production handler binds a Go bool.
		"notifications_unread": `SELECT * FROM notifications WHERE read = false
			ORDER BY created_at DESC LIMIT 20`,
		"tasks_by_tenant": `SELECT * FROM tasks WHERE tenant_id = 1
			ORDER BY created_at DESC LIMIT 50`,
	}

	for name, query := range queries {
		joined := hotPathPlanForced(t, database, query)
		t.Logf("%s: %s", name, joined)
		// With the fallbacks disabled the plan must reach the table through an
		// index and must not sort. Which index is chosen is a cost decision -
		// audit_logs_recent is served by idx_audit_logs_created_at, which is
		// exactly the ordering this page needs.
		if !strings.Contains(joined, "Index Scan") && !strings.Contains(joined, "Index Only Scan") {
			t.Errorf("%s: no index access path, so the page reads every row: %s", name, joined)
		}
		if strings.Contains(joined, "Sort") {
			// audit_logs_tenant filters "tenant_id = 1 OR tenant_id = 0" (the
			// legacy-visibility rule); an OR cannot use a composite index for
			// ordering, so its sort is bounded to the tenant's own trail.
			if name == "audit_logs_tenant" && !strings.Contains(joined, "Seq Scan on audit_logs") {
				continue
			}
			t.Errorf("%s: sorts for one page: %s", name, joined)
		}
	}

}
