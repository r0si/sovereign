package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

// TestTaskExportCarriesTheEngagement covers the Engagement column.
//
// The agent list can already be filtered by engagement, so an export that cannot say which exercise a task
// belonged to would contradict the filter that selected it. The cell is filled from the agent's engagement
// and stays empty for an agent that belongs to none - which is the honest value, not a placeholder.
func TestTaskExportCarriesTheEngagement(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)

	now := time.Now().UTC().Truncate(time.Second)
	engagement := db.Engagement{TenantID: 1, Name: "DMZ exercise", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour)}
	if err := s.db.Create(&engagement).Error; err != nil {
		t.Fatalf("seed engagement: %v", err)
	}

	for _, agent := range []db.Implant{
		{ID: "in-scope", TenantID: 1, Hostname: "web-01", Status: "online", LastSeen: now, EngagementID: &engagement.ID},
		{ID: "unscoped", TenantID: 1, Hostname: "web-02", Status: "online", LastSeen: now},
	} {
		agent := agent
		if err := s.db.Create(&agent).Error; err != nil {
			t.Fatalf("seed agent: %v", err)
		}
	}
	for i, agentID := range []string{"in-scope", "unscoped"} {
		if err := s.db.Create(&db.Task{
			AgentID: agentID, TenantID: 1, Type: "shell", Command: "whoami", Status: "completed",
			CreatedAt: now.Add(-time.Duration(i) * time.Minute),
		}).Error; err != nil {
			t.Fatalf("seed task: %v", err)
		}
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/tasks/export", nil)
	c.Set("user", "admin")
	c.Set("user_role", db.RoleAdmin)
	c.Set("user_id", uint(1))
	c.Set(middleware.TenantIDContextKey, uint(1))
	s.handleExportTasks(c)

	var doc exportDoc
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode: %v (%s)", err, w.Body.String())
	}
	if len(doc.Tasks) != 2 {
		t.Fatalf("tasks = %d, want 2 rows", len(doc.Tasks))
	}
	byAgent := make(map[string]string, 2)
	for _, row := range doc.Tasks {
		agent, _ := row["agent"].(string)
		engagement, _ := row["engagement"].(string)
		if _, ok := row["engagement"]; !ok {
			t.Fatalf("the export lost the engagement key: %v", row)
		}
		byAgent[agent] = engagement
	}
	if got := byAgent["web-01"]; got != "DMZ exercise" {
		t.Fatalf("in-scope engagement = %q, want the exercise name", got)
	}
	if got, ok := byAgent["web-02"]; !ok || got != "" {
		t.Fatalf("unscoped engagement = %q (present=%v), want an empty cell", got, ok)
	}
}
