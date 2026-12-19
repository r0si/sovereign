package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/zshell/internal/db"
	"github.com/r0si/zshell/internal/testutil"
)

func newOpsTestServer(t *testing.T) *Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	return &Server{db: testutil.SetupTestDB(t)}
}

func TestHandleGetOpsLog_Empty(t *testing.T) {
	s := newOpsTestServer(t)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/opsec/history", nil)

	s.handleOpsecHistory(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		History []db.OpsecHistory `json:"history"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v; body=%s", err, w.Body.String())
	}
	if len(resp.History) != 0 {
		t.Fatalf("expected empty history, got %d entries", len(resp.History))
	}
}

func TestHandleGetOpsLog_WithData(t *testing.T) {
	s := newOpsTestServer(t)
	entry := db.OpsecHistory{
		AgentID:  "agent-ops",
		TaskType: "shell",
		RuleName: "test-rule",
		Allowed:  true,
		Message:  "test message",
	}
	if err := s.db.Create(&entry).Error; err != nil {
		t.Fatalf("seed opsec history: %v", err)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/opsec/history", nil)

	s.handleOpsecHistory(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		History []db.OpsecHistory `json:"history"`
	}
	unmarshalData(t, w.Body.Bytes(), &resp)
	if len(resp.History) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(resp.History))
	}
	if resp.History[0].RuleName != "test-rule" {
		t.Fatalf("expected rule name 'test-rule', got %q", resp.History[0].RuleName)
	}
}

func TestHandleBuildLogs_FilterListener(t *testing.T) {
	s := newOpsTestServer(t)
	if err := s.db.Create(&db.BuildLog{Platform: "windows", Format: "exe", ListenerID: 3, Filename: "a.exe", Status: "success"}).Error; err != nil {
		t.Fatalf("seed a: %v", err)
	}
	if err := s.db.Create(&db.BuildLog{Platform: "linux", Format: "elf", ListenerID: 9, Filename: "b.bin", Status: "success"}).Error; err != nil {
		t.Fatalf("seed b: %v", err)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/builds?listener_id=3", nil)

	s.handleBuildLogs(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Logs []db.BuildLog `json:"logs"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v; body=%s", err, w.Body.String())
	}
	if len(resp.Logs) != 1 || resp.Logs[0].Filename != "a.exe" || resp.Logs[0].ListenerID != 3 {
		t.Fatalf("unexpected logs: %+v", resp.Logs)
	}
}
