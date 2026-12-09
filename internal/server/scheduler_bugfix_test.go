package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
)

// TestOneShotCancelAuditsTheOwningAgent pins the audit attribution of a cancel.
// The row used the one-shot id in the agent field, so the cancellation was
// recorded against an agent that had nothing to do with it and the real agent's
// history had a gap.
func TestOneShotCancelAuditsTheOwningAgent(t *testing.T) {
	s := mustTenantServer(t)
	seedTenantAgent(t, s, "sched-agent", 1)

	scheduled := db.OneShotTask{
		AgentID:   "sched-agent",
		Type:      "shell",
		Command:   "whoami",
		Status:    "pending",
		RunAt:     time.Now().Add(time.Hour),
		CreatedBy: "sched-op",
	}
	if err := s.db.Create(&scheduled).Error; err != nil {
		t.Fatalf("seed one-shot: %v", err)
	}

	c, w := tenantScopedAdminContext(s, t, "sched-op", 1)
	c.Params = gin.Params{{Key: "id", Value: itoa(int(scheduled.ID))}}
	c.Request = httptest.NewRequest(http.MethodDelete, "/", nil)
	s.handleCancelOneShotTask(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}

	var stored db.OneShotTask
	if err := s.db.First(&stored, scheduled.ID).Error; err != nil {
		t.Fatalf("reload one-shot: %v", err)
	}
	if stored.Status != "cancelled" {
		t.Fatalf("status = %q, want cancelled", stored.Status)
	}

	// The audit writer may be asynchronous (queue worker); poll briefly instead
	// of assuming the row is already committed.
	var audit db.AuditLog
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := s.db.Where("action = ?", "oneshot_cancel").First(&audit).Error
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no audit row for the cancel: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if audit.AgentID != "sched-agent" {
		t.Fatalf("audit agent_id = %q, want the owning agent (got the one-shot id?)", audit.AgentID)
	}
	if !strings.Contains(audit.Details, itoa(int(scheduled.ID))) {
		t.Fatalf("audit details = %q, want the one-shot id for traceability", audit.Details)
	}
}

// TestCreateOneShotRejectsAnUnknownType: an unknown task type used to be stored
// and only fail at dispatch time, hours later, as an "error" row nobody was told
// about. The create path answers immediately instead.
func TestCreateOneShotRejectsAnUnknownType(t *testing.T) {
	s := mustTenantServer(t)
	seedTenantAgent(t, s, "sched-agent", 1)

	c, w := tenantScopedAdminContext(s, t, "sched-op", 1)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(
		`{"agent_id":"sched-agent","type":"not_a_real_task","command":"x"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	s.handleCreateOneShotTask(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for an unknown task type (%s)", w.Code, w.Body.String())
	}
	var count int64
	s.db.Model(&db.OneShotTask{}).Count(&count)
	if count != 0 {
		t.Fatalf("%d rows were stored for a rejected type", count)
	}
}

// TestOneShotCancelStaysInsideTheTenant: a cancel by id must not reach another
// tenant's schedule, and the refusal must not mutate it.
func TestOneShotCancelStaysInsideTheTenant(t *testing.T) {
	s := mustTenantServer(t)
	seedTenantAgent(t, s, "their-sched-agent", 2)

	foreign := db.OneShotTask{
		AgentID:   "their-sched-agent",
		Type:      "shell",
		Command:   "whoami",
		Status:    "pending",
		RunAt:     time.Now().Add(time.Hour),
		CreatedBy: "their-op",
	}
	if err := s.db.Create(&foreign).Error; err != nil {
		t.Fatalf("seed one-shot: %v", err)
	}

	c, w := tenantScopedAdminContext(s, t, "sched-op", 1)
	c.Params = gin.Params{{Key: "id", Value: itoa(int(foreign.ID))}}
	c.Request = httptest.NewRequest(http.MethodDelete, "/", nil)
	s.handleCancelOneShotTask(c)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for a foreign schedule", w.Code)
	}
	var stored db.OneShotTask
	if err := s.db.First(&stored, foreign.ID).Error; err != nil {
		t.Fatalf("reload one-shot: %v", err)
	}
	if stored.Status != "pending" {
		t.Fatalf("a foreign schedule was mutated to %q", stored.Status)
	}
}
