package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/config"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/testutil"
)

func newTasksTestServer(t *testing.T) *Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	s := &Server{db: testutil.SetupTestDB(t)}
	s.agentPendingTasks = make(map[string]int)
	s.metrics = NewMetricsCollector(s)
	return s
}

func seedTask(t *testing.T, s *Server, agentID, taskType, command, status string) db.Task {
	t.Helper()
	task := db.Task{
		AgentID: agentID,
		Type:    taskType,
		Command: command,
		Status:  status,
	}
	if err := s.db.Create(&task).Error; err != nil {
		t.Fatalf("seed task: %v", err)
	}
	return task
}

// seedAgent creates a bare implant row. Required since task handlers gate on
// agent visibility (getAgentOrFail) — tasks without an owning agent 404.
func seedAgent(t *testing.T, s *Server, agentID string) {
	t.Helper()
	if err := s.db.Create(&db.Implant{ID: agentID}).Error; err != nil {
		t.Fatalf("seed agent: %v", err)
	}
}

func TestHandleGetAgentTasks_Empty(t *testing.T) {
	s := newTasksTestServer(t)
	seedAgent(t, s, "agent-1")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/agents/agent-1/tasks", nil)
	c.Params = gin.Params{{Key: "id", Value: "agent-1"}}

	s.handleGetAgentTasks(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Tasks []db.Task `json:"tasks"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v; body=%s", err, w.Body.String())
	}
	if len(resp.Tasks) != 0 {
		t.Fatalf("expected empty tasks, got %d", len(resp.Tasks))
	}
}

func TestHandleGetAgentTasks_WithData(t *testing.T) {
	s := newTasksTestServer(t)
	seedAgent(t, s, "agent-tasks")
	seedTask(t, s, "agent-tasks", "shell", "whoami", "completed")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/agents/agent-tasks/tasks", nil)
	c.Params = gin.Params{{Key: "id", Value: "agent-tasks"}}
	c.Set("user_role", db.RoleAdmin)

	s.handleGetAgentTasks(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Data struct {
			Tasks []db.Task `json:"tasks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v; body=%s", err, w.Body.String())
	}
	if len(resp.Data.Tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(resp.Data.Tasks))
	}
	if resp.Data.Tasks[0].Command != "whoami" {
		t.Fatalf("expected command 'whoami', got %q", resp.Data.Tasks[0].Command)
	}
}

func TestAPI_BulkTaskStatus_Success(t *testing.T) {
	s := newTasksTestServer(t)
	t1 := seedTask(t, s, "agent-1", "shell", "whoami", "completed")
	t2 := seedTask(t, s, "agent-1", "ls", "ls /", "failed")

	body, _ := json.Marshal(map[string]interface{}{"task_ids": []uint{t1.ID, t2.ID}})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPost, "/api/tasks/status", bytes.NewReader(body))

	s.apiBulkTaskStatus(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Success bool             `json:"success"`
		Data    map[uint]db.Task `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v; body=%s", err, w.Body.String())
	}
	if !resp.Success {
		t.Fatal("expected success=true")
	}
	if len(resp.Data) != 2 {
		t.Fatalf("expected 2 task results, got %d", len(resp.Data))
	}
	if resp.Data[t1.ID].Status != "completed" {
		t.Fatalf("expected task %d status completed, got %q", t1.ID, resp.Data[t1.ID].Status)
	}
	if resp.Data[t2.ID].Status != "failed" {
		t.Fatalf("expected task %d status failed, got %q", t2.ID, resp.Data[t2.ID].Status)
	}
}

func TestAPI_BulkTaskStatus_RequiresTaskIDs(t *testing.T) {
	s := newTasksTestServer(t)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPost, "/api/tasks/status", nil)

	s.apiBulkTaskStatus(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d; body=%s", w.Code, w.Body.String())
	}
}

func TestAPI_BulkTaskStatus_MaxTaskIDs(t *testing.T) {
	s := newTasksTestServer(t)

	ids := make([]uint, MaxTaskIDsPerRequest+1)
	body, _ := json.Marshal(map[string]interface{}{"task_ids": ids})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPost, "/api/tasks/status", bytes.NewReader(body))

	s.apiBulkTaskStatus(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d; body=%s", w.Code, w.Body.String())
	}
}

func TestHandleExportTasks_JSON(t *testing.T) {
	s := newTasksTestServer(t)
	seedTask(t, s, "agent-1", "shell", "whoami", "completed")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/tasks/export", nil)

	s.handleExportTasks(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", w.Code, w.Body.String())
	}
	ct := w.Header().Get("Content-Type")
	if !strings.Contains(ct, "application/json") {
		t.Fatalf("expected json content type, got %q", ct)
	}
	if !strings.Contains(w.Body.String(), "whoami") {
		t.Fatalf("expected the task command in the export, body=%s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"tasks"`) {
		t.Fatalf("expected the tasks array, body=%s", w.Body.String())
	}
}

func TestHandleTaskHistory_Renders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{}
	cfg.Server.OfflineThreshold = 60
	s := &Server{db: testutil.SetupTestDB(t), cfg: cfg}
	seedTask(t, s, "agent-1", "shell", "whoami", "completed")
	seedTask(t, s, "agent-1", "shell", "badcommand", "failed")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/tasks", nil)
	c.Set("Accept", "text/html")
	c.Set("user_role", db.RoleAdmin)

	s.handleTaskHistory(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "whoami") {
		t.Fatalf("expected task command in rendered page, body=%s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "badcommand") {
		t.Fatalf("expected failed task in rendered page, body=%s", w.Body.String())
	}
}

func TestHandleTaskHistory_KeywordSearch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{}
	cfg.Server.OfflineThreshold = 60
	s := &Server{db: testutil.SetupTestDB(t), cfg: cfg}

	match := seedTask(t, s, "agent-1", "shell", "whoami", "completed")
	match.Result = "corp\\admin"
	if err := s.db.Save(&match).Error; err != nil {
		t.Fatalf("save result: %v", err)
	}
	seedTask(t, s, "agent-1", "shell", "hostname", "completed")
	fail := seedTask(t, s, "agent-1", "shell", "netstat", "failed")
	fail.Error = "access denied by edr"
	if err := s.db.Save(&fail).Error; err != nil {
		t.Fatalf("save error: %v", err)
	}

	cases := []struct {
		q    string
		want string
	}{
		{"whoami", "whoami"},         // command
		{"corp\\admin", "whoami"},    // result body
		{"access denied", "netstat"}, // error body
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/tasks?q="+tc.q, nil)
		c.Set("user_role", db.RoleAdmin)
		s.handleTaskHistory(c)
		if w.Code != http.StatusOK {
			t.Fatalf("q=%q: expected 200, got %d; body=%s", tc.q, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), tc.want) {
			t.Fatalf("q=%q: expected %q in body, got %s", tc.q, tc.want, w.Body.String())
		}
	}

	// Non-matching keyword must not return unrelated rows.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/tasks?q=zzz-no-match", nil)
	c.Set("user_role", db.RoleAdmin)
	s.handleTaskHistory(c)
	if strings.Contains(w.Body.String(), "whoami") || strings.Contains(w.Body.String(), "netstat") {
		t.Fatalf("q=zzz-no-match should return no task commands, body=%s", w.Body.String())
	}
}

func TestHandleTaskHistory_ClaimedByFilter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{}
	cfg.Server.OfflineThreshold = 60
	s := &Server{db: testutil.SetupTestDB(t), cfg: cfg}

	mine := seedTask(t, s, "agent-1", "shell", "mine-cmd", "pending")
	mine.OperatorClaimedBy = "alice"
	if err := s.db.Save(&mine).Error; err != nil {
		t.Fatalf("save claim: %v", err)
	}
	seedTask(t, s, "agent-1", "shell", "unclaimed-cmd", "pending")

	// claimed_by=alice
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/tasks?claimed_by=alice", nil)
	c.Set("user_role", db.RoleAdmin)
	s.handleTaskHistory(c)
	if !strings.Contains(w.Body.String(), "mine-cmd") {
		t.Fatalf("claimed_by=alice should include mine-cmd, body=%s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "unclaimed-cmd") {
		t.Fatalf("claimed_by=alice should exclude unclaimed-cmd, body=%s", w.Body.String())
	}

	// claimed_by=me resolves against the session user.
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/tasks?claimed_by=me", nil)
	c.Set("user", "alice")
	c.Set("user_role", db.RoleAdmin)
	s.handleTaskHistory(c)
	if !strings.Contains(w.Body.String(), "mine-cmd") {
		t.Fatalf("claimed_by=me should include alice's task, body=%s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "unclaimed-cmd") {
		t.Fatalf("claimed_by=me should exclude unclaimed-cmd, body=%s", w.Body.String())
	}
}

func TestHandleTaskHistoryServerSort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{}
	cfg.Server.OfflineThreshold = 60
	s := &Server{db: testutil.SetupTestDB(t), cfg: cfg}
	seedTask(t, s, "agent-1", "shell", "zeta", "completed")
	seedTask(t, s, "agent-1", "shell", "alpha", "completed")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/tasks?sort=command&dir=asc", nil)
	c.Set("Accept", "application/json")
	c.Set("user_role", db.RoleAdmin)
	s.handleTaskHistory(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	var response struct {
		Tasks []db.Task `json:"tasks"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Tasks) != 2 || response.Tasks[0].Command != "alpha" || response.Tasks[1].Command != "zeta" {
		t.Fatalf("server sort order = %+v", response.Tasks)
	}
}

func TestTaskHistoryOrderAllowlistsClientInput(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request, _ = http.NewRequest(http.MethodGet, "/tasks?sort=command;DROP+TABLE+tasks&dir=asc", nil)
	if got := taskHistoryOrder(c); got != "created_at desc, id desc" {
		t.Fatalf("unsafe sort input produced %q", got)
	}
	c, _ = gin.CreateTestContext(httptest.NewRecorder())
	c.Request, _ = http.NewRequest(http.MethodGet, "/tasks?sort=status&dir=sideways", nil)
	if got := taskHistoryOrder(c); got != "status desc, id desc" {
		t.Fatalf("invalid direction produced %q", got)
	}
}
