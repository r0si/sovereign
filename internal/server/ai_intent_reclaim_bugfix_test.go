package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/r0si/sovereign/internal/db"
)

// TestStaleExecutingIntentIsReclaimed: only "pending" intents were swept, so an
// intent claimed as "executing" whose handler died (panic after the claim, crash
// between claim and save, restart mid-execution) stayed in that state forever. It
// was invisible (the listing asks for "pending"), un-approvable (not pending) and
// counted by nothing.
func TestStaleExecutingIntentIsReclaimed(t *testing.T) {
	s := mustTenantServer(t)
	now := time.Now()

	stale := db.AIExecutionIntent{
		ID: "intent-stale", TenantID: 1, OwnerID: 1, Owner: "op", ToolName: "execute_command",
		Risk: aiToolRiskWrite, RequiredPerm: db.PermTasksWrite, Arguments: `{}`, Status: "executing",
		CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now.Add(-2 * aiIntentExecutingTTL),
	}
	fresh := db.AIExecutionIntent{
		ID: "intent-fresh", TenantID: 1, OwnerID: 1, Owner: "op", ToolName: "execute_command",
		Risk: aiToolRiskWrite, RequiredPerm: db.PermTasksWrite, Arguments: `{}`, Status: "executing",
		CreatedAt: now, UpdatedAt: now,
	}
	for _, row := range []db.AIExecutionIntent{stale, fresh} {
		if err := s.db.Create(&row).Error; err != nil {
			t.Fatalf("seed intent: %v", err)
		}
	}

	s.reclaimStaleAIIntents(now)

	var storedStale, storedFresh db.AIExecutionIntent
	if err := s.db.First(&storedStale, "id = ?", stale.ID).Error; err != nil {
		t.Fatalf("reload stale: %v", err)
	}
	if storedStale.Status != "timed_out" {
		t.Fatalf("stale executing intent is %q, want timed_out", storedStale.Status)
	}
	if err := s.db.First(&storedFresh, "id = ?", fresh.ID).Error; err != nil {
		t.Fatalf("reload fresh: %v", err)
	}
	if storedFresh.Status != "executing" {
		t.Fatalf("a live execution was reclaimed: %q", storedFresh.Status)
	}
}

// TestIntentListReclaimsWedgedRows drives the same reclamation through the read
// path, which is what an operator actually touches.
func TestIntentListReclaimsWedgedRows(t *testing.T) {
	s := mustTenantServer(t)
	now := time.Now()
	wedged := db.AIExecutionIntent{
		ID: "intent-wedged", TenantID: 1, OwnerID: 1, Owner: "op", ToolName: "execute_command",
		Risk: aiToolRiskWrite, RequiredPerm: db.PermTasksWrite, Arguments: `{}`, Status: "executing",
		CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-2 * aiIntentExecutingTTL),
	}
	if err := s.db.Create(&wedged).Error; err != nil {
		t.Fatalf("seed intent: %v", err)
	}

	c, w := tenantScopedAdminContext(s, t, "intent-op", 1)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	s.handleAIIntentsList(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	var stored db.AIExecutionIntent
	if err := s.db.First(&stored, "id = ?", wedged.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.Status != "timed_out" {
		t.Fatalf("status = %q, want the listing to reclaim it", stored.Status)
	}
}
