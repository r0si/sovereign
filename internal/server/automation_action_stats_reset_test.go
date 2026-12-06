package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
)

// TestResetAutomationActionStats pins the operator-visible half of the counter:
// once a rule is fixed, clearing the counters removes the readiness warning,
// and the clear is attributed in the audit trail.
func TestResetAutomationActionStats(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)
	if err := s.db.Create(&db.User{Username: "stats-op", Role: db.RoleAdmin, IsActive: true}).Error; err != nil {
		t.Fatalf("seed operator: %v", err)
	}
	resetRuleActionStats()
	t.Cleanup(resetRuleActionStats)

	recordRuleActionOutcome("rule-1", false, errors.New("webhook refused"))
	if got := automationActionFailingCount(); got != 1 {
		t.Fatalf("failing rules = %d, want 1", got)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/automation/action-stats/reset", nil)
	c.Set("user", "stats-op")
	c.Set("user_role", db.RoleAdmin)
	s.handleResetAutomationActionStats(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", w.Code, w.Body.String())
	}
	if got := automationActionFailingCount(); got != 0 {
		t.Fatalf("failing rules after reset = %d, want 0", got)
	}
	var audits []db.AuditLog
	if err := s.db.Where("action = ?", "automation_action_stats_reset").Find(&audits).Error; err != nil {
		t.Fatalf("query audit: %v", err)
	}
	if len(audits) != 1 || audits[0].User != "stats-op" {
		t.Fatalf("reset audit rows = %+v, want one attributed to stats-op", audits)
	}
}
