package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/config"
	"github.com/r0si/sovereign/internal/db"
)

func TestFailStaleAcknowledgedTasks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{db: newContractDB(t), cfg: config.DefaultConfig()}

	now := time.Now()
	staleAck := now.Add(-40 * time.Minute)
	freshAck := now.Add(-time.Minute)

	mk := func(id string, status string, ack *time.Time) *db.Task {
		task := &db.Task{AgentID: "agent-1", Type: "cmd", Status: status}
		if ack != nil {
			task.AcknowledgedAt = ack
		}
		if err := s.db.Create(task).Error; err != nil {
			t.Fatalf("create task %s: %v", id, err)
		}
		return task
	}

	stale := mk("stale", "running", &staleAck)
	fresh := mk("fresh", "running", &freshAck)
	noAck := mk("no-ack", "running", nil)
	pending := mk("pending", "pending", &staleAck)

	s.failStaleAcknowledgedTasks()

	reload := func(task *db.Task) db.Task {
		var out db.Task
		if err := s.db.First(&out, task.ID).Error; err != nil {
			t.Fatalf("reload task %d: %v", task.ID, err)
		}
		return out
	}

	if got := reload(stale); got.Status != "failed" {
		t.Errorf("stale acknowledged task: status = %q, want failed", got.Status)
	} else if !strings.Contains(got.Error, "no result") {
		t.Errorf("stale acknowledged task: error = %q, want timeout message", got.Error)
	}
	if got := reload(fresh); got.Status != "running" {
		t.Errorf("fresh acknowledged task must stay running, got %q", got.Status)
	}
	if got := reload(noAck); got.Status != "running" {
		t.Errorf("unacknowledged running task must stay running, got %q", got.Status)
	}
	if got := reload(pending); got.Status != "pending" {
		t.Errorf("pending task must stay pending, got %q", got.Status)
	}
}

func TestValidateAndSaveConfig_RejectsInvalid(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := config.DefaultConfig()
	setServerTestKeys(cfg)
	cfg.Implant.DefaultJitter = -5 // invalid per Validate()
	s := &Server{cfg: cfg}

	// Invalid config: must not be saved, must return 400.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPost, "/save", nil)
	s.configMu.Lock()
	ok := s.validateAndSaveConfigLocked(c, "test")
	s.configMu.Unlock()
	if ok {
		t.Fatal("validateAndSaveConfig accepted an invalid config")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid config: got %d, want 400", w.Code)
	}

	// Valid config: saved to disk and returns 200.
	dir := t.TempDir()
	s.configPath = filepath.Join(dir, "config.yaml")
	s.cfg.Implant.DefaultJitter = 10
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPost, "/save", nil)
	s.configMu.Lock()
	ok = s.validateAndSaveConfigLocked(c, "test")
	s.configMu.Unlock()
	if !ok {
		t.Fatal("validateAndSaveConfig rejected a valid config")
	}
	if w.Code != http.StatusOK {
		t.Fatalf("valid config: got %d, want 200", w.Code)
	}
	if _, err := os.Stat(s.configPath); err != nil {
		t.Fatalf("config file not written: %v", err)
	}
}
