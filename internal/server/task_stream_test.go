package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

// taskStreamRouter wires only the task routes, with an authenticated operator identity
// carrying tasks.read — the same shape the real auth group provides.
func taskStreamRouter(s *Server) *gin.Engine {
	router := gin.New()
	auth := router.Group("/")
	auth.Use(func(c *gin.Context) {
		c.Set("user", "stream-viewer")
		c.Set("user_role", "stream-custom")
		c.Set("user_id", uint(2))
		c.Set(middleware.TenantIDContextKey, uint(1))
		middleware.SetResolvedRolePermissions(c, permKeys(map[string]bool{
			db.PermAgentsRead: true,
			db.PermTasksRead:  true,
		}))
	})
	s.registerTaskRoutes(auth)
	return router
}

// TestTaskStreamSendsTerminalStateAndCloses pins the automation contract: one GET
// returns the task state and an `end` frame, so a script does not need its own polling
// loop. A completed task must not keep the connection open.
func TestTaskStreamSendsTerminalStateAndCloses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)
	seedIOCAgent(t, s, "stream-agent-done")
	task := db.Task{AgentID: "stream-agent-done", Type: "shell", Command: "whoami", Status: "completed", Result: "nt authority\\system"}
	if err := s.db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/tasks/%d/stream", task.ID), nil)
	taskStreamRouter(s).ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("content-type = %q, want text/event-stream", ct)
	}
	body := w.Body.String()
	if !strings.Contains(body, "event: task") || !strings.Contains(body, `"status":"completed"`) {
		t.Fatalf("first frame missing the task state:\n%s", body)
	}
	if !strings.Contains(body, "event: end") {
		t.Fatalf("no end frame for a terminal task:\n%s", body)
	}
	if !strings.Contains(body, `"result":"nt authority\\system"`) {
		t.Fatalf("result not carried in the stream:\n%s", body)
	}
}

// TestTaskStreamFollowsStatusChanges is the reason the endpoint exists: a pending task
// becomes completed while the operator is watching, and the change arrives without the
// client asking again.
func TestTaskStreamFollowsStatusChanges(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previous := taskStreamInterval
	taskStreamInterval = 20 * time.Millisecond
	t.Cleanup(func() { taskStreamInterval = previous })

	s := mustTenantServer(t)
	seedIOCAgent(t, s, "stream-agent-live")
	task := db.Task{AgentID: "stream-agent-live", Type: "shell", Command: "whoami", Status: "pending"}
	if err := s.db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}

	go func() {
		time.Sleep(80 * time.Millisecond)
		if err := s.db.Model(&db.Task{}).Where("id = ?", task.ID).
			Updates(map[string]interface{}{"status": "completed", "result": "ok"}).Error; err != nil {
			t.Errorf("update task: %v", err)
		}
	}()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/tasks/%d/stream", task.ID), nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		taskStreamRouter(s).ServeHTTP(w, req)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stream did not close after the task reached a terminal state")
	}

	body := w.Body.String()
	if !strings.Contains(body, `"status":"pending"`) {
		t.Fatalf("first frame should be the pending state:\n%s", body)
	}
	if !strings.Contains(body, `"status":"completed"`) {
		t.Fatalf("stream did not deliver the status change:\n%s", body)
	}
	if count := strings.Count(body, "event: task"); count < 2 {
		t.Fatalf("expected at least two task frames, got %d:\n%s", count, body)
	}
	if !strings.Contains(body, "event: end") {
		t.Fatalf("stream must end with an end frame:\n%s", body)
	}
}

// TestTaskStreamHidesForeignTasks keeps the stream under the same visibility rules as
// the JSON endpoint: no task id guessing across tenants or invisible agents.
func TestTaskStreamHidesForeignTasks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)
	task := db.Task{AgentID: "agent-from-another-tenant", Type: "shell", Status: "completed"}
	if err := s.db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/tasks/%d/stream", task.ID), nil)
	taskStreamRouter(s).ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("foreign task stream = %d, want 404", w.Code)
	}
	if strings.Contains(w.Body.String(), "event:") {
		t.Fatalf("a refused request must not stream frames:\n%s", w.Body.String())
	}
}

func TestTaskStreamRejectsBadID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/tasks/not-a-number/stream", nil)
	taskStreamRouter(s).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad id = %d, want 400", w.Code)
	}
}
