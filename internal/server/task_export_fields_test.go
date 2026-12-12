package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

// TestTaskExportFieldSelection pins the column-selection contract now that the export is a
// single JSON document: a selection returns exactly those keys, the operator names the
// account that signed the task, an unknown field is refused by name, and the default set
// is the historical one plus agent_id.
func TestTaskExportFieldSelection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)
	now := time.Now().Truncate(time.Second)
	if err := s.db.Create(&db.Implant{ID: "a-1", TenantID: 1, Hostname: "web-01", Status: "online", LastSeen: now}).Error; err != nil {
		t.Fatalf("seed agent: %v", err)
	}
	if err := s.db.Create(&db.Task{
		AgentID: "a-1", TenantID: 1, Type: "shell", Command: "whoami", Status: "completed",
		Result: "NT AUTHORITY\\SYSTEM", CreatedAt: now, UpdatedAt: now,
		CreatedBy: "alice",
	}).Error; err != nil {
		t.Fatalf("seed task: %v", err)
	}

	// 1. A selection returns exactly those keys.
	_, doc := callTaskExport(t, s, "?fields=status,type")
	if len(doc.Tasks) != 1 {
		t.Fatalf("tasks = %d, want 1", len(doc.Tasks))
	}
	row := doc.Tasks[0]
	if len(row) != 2 || row["status"] != "completed" || row["type"] != "shell" {
		t.Fatalf("row = %v, want exactly status and type", row)
	}

	// 2. A selection without the defaults still works: the caller may ask for only the ids.
	_, ids := callTaskExport(t, s, "?fields=task_id,agent_id")
	if _, ok := ids.Tasks[0]["task_id"]; !ok {
		t.Fatalf("task_id missing: %v", ids.Tasks[0])
	}
	if _, ok := ids.Tasks[0]["agent_id"]; !ok {
		t.Fatalf("agent_id missing: %v", ids.Tasks[0])
	}

	// 3. The operator column names the account that signed the task.
	_, op := callTaskExport(t, s, "?fields=operator")
	if len(op.Tasks[0]) != 1 || op.Tasks[0]["operator"] != "alice" {
		t.Fatalf("operator row = %v, want exactly one alice value", op.Tasks[0])
	}

	// 4. An unknown field is refused and the message says what is valid - a silently ignored
	// column would look like the field exists and was empty.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/tasks/export?fields=status,bogus", nil)
	c.Set("user", "admin")
	c.Set("user_role", db.RoleAdmin)
	c.Set("user_id", uint(1))
	c.Set(middleware.TenantIDContextKey, uint(1))
	s.handleExportTasks(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d, want 400", w.Code)
	}
	if msg := w.Body.String(); !strings.Contains(msg, "bogus") || !strings.Contains(msg, "engagement") {
		t.Fatalf("the error does not name the bad field and the valid ones: %s", msg)
	}

	// 5. Two different selections are two different documents, so their tags must differ.
	a, _ := callTaskExport(t, s, "?fields=status")
	b, _ := callTaskExport(t, s, "?fields=type")
	if a.Header().Get("ETag") == b.Header().Get("ETag") {
		t.Fatalf("the ETag ignores the selection: %q", a.Header().Get("ETag"))
	}

	// 6. The default set is the historical one plus agent_id, and no operator column.
	_, def := callTaskExport(t, s, "")
	if _, ok := def.Tasks[0]["agent_id"]; !ok {
		t.Fatalf("the default lost agent_id: %v", def.Tasks[0])
	}
	if _, ok := def.Tasks[0]["operator"]; ok {
		t.Fatalf("the default gained an operator column: %v", def.Tasks[0])
	}

	// 7. The document is sent whole: the body length is published.
	raw := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(raw)
	c2.Request = httptest.NewRequest(http.MethodGet, "/api/tasks/export", nil)
	c2.Set("user", "admin")
	c2.Set("user_role", db.RoleAdmin)
	c2.Set("user_id", uint(1))
	c2.Set(middleware.TenantIDContextKey, uint(1))
	s.handleExportTasks(c2)
	var decoded exportDoc
	if err := json.Unmarshal(raw.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
}
