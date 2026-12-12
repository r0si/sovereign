package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

// TestTaskExportFieldPresets pins the three presets against the document they describe.
// The export is JSON only now, so the assertions are on keys rather than on a csv header.
func TestTaskExportFieldPresets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)
	now := time.Now().Truncate(time.Second)
	if err := s.db.Create(&db.Implant{ID: "a-1", TenantID: 1, Hostname: "web-01", Status: "online", LastSeen: now}).Error; err != nil {
		t.Fatalf("seed agent: %v", err)
	}
	if err := s.db.Create(&db.Task{
		AgentID: "a-1", TenantID: 1, Type: "shell", Command: "whoami", Status: "completed",
		Result: "out", CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("seed task: %v", err)
	}

	keysOf := func(query string) map[string]bool {
		_, doc := callTaskExport(t, s, query)
		keys := make(map[string]bool, len(doc.Tasks[0]))
		for key := range doc.Tasks[0] {
			keys[key] = true
		}
		return keys
	}

	// 1. minimal: identifiers plus the outcome.
	minimal := keysOf("?fields=minimal")
	for _, want := range []string{"task_id", "agent", "type", "status"} {
		if !minimal[want] {
			t.Fatalf("minimal is missing %q: %v", want, minimal)
		}
	}
	if len(minimal) != 4 {
		t.Fatalf("minimal = %v, want exactly four keys", minimal)
	}

	// 2. default is what an absent value produces.
	def := keysOf("?fields=default")
	absent := keysOf("")
	if len(def) != len(absent) {
		t.Fatalf("the default preset and an absent value disagree: %d vs %d keys", len(def), len(absent))
	}

	// 3. full includes agent_id and covers the whole catalogue.
	full := keysOf("?fields=full")
	if !full["agent_id"] {
		t.Fatalf("full is missing agent_id: %v", full)
	}
	if len(full) != len(exportFields) {
		t.Fatalf("full has %d keys, the catalogue has %d", len(full), len(exportFields))
	}

	// 4. A preset mixed with field names is refused, and the message explains the choice.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/tasks/export?fields=minimal,time", nil)
	c.Set("user", "admin")
	c.Set("user_role", db.RoleAdmin)
	c.Set("user_id", uint(1))
	c.Set(middleware.TenantIDContextKey, uint(1))
	s.handleExportTasks(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("mixed preset = %d, want 400 (%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "cannot be combined") {
		t.Fatalf("the error does not explain the rule: %s", w.Body.String())
	}

	// 5. An unknown name still lists both the fields and the presets.
	bad := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(bad)
	c2.Request = httptest.NewRequest(http.MethodGet, "/api/tasks/export?fields=bogus", nil)
	c2.Set("user", "admin")
	c2.Set("user_role", db.RoleAdmin)
	c2.Set("user_id", uint(1))
	c2.Set(middleware.TenantIDContextKey, uint(1))
	s.handleExportTasks(c2)
	if bad.Code != http.StatusBadRequest || !strings.Contains(bad.Body.String(), "presets:") {
		t.Fatalf("unknown field = %d (%s)", bad.Code, bad.Body.String())
	}

	// 6. Each preset is a different document from the default, so the tags differ.
	a, _ := callTaskExport(t, s, "?fields=minimal")
	b, _ := callTaskExport(t, s, "?fields=full")
	if a.Header().Get("ETag") == b.Header().Get("ETag") {
		t.Fatal("minimal and full share an ETag")
	}
}
