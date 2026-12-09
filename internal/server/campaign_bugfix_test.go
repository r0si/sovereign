package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
)

// TestCampaignMitreIsTenantScoped: /campaigns/:id/mitre used the context-ignoring
// findOrFailPreload, so another tenant's campaign name, phase counts and timeline
// were served to whoever guessed the id. Every sibling campaign route resolves
// through loadCampaignScoped.
func TestCampaignMitreIsTenantScoped(t *testing.T) {
	s := mustTenantServer(t)
	foreign := db.Campaign{ID: "camp-theirs", Name: "theirs", Status: "active", TenantID: 2}
	if err := s.db.Create(&foreign).Error; err != nil {
		t.Fatalf("seed campaign: %v", err)
	}

	c, w := tenantScopedAdminContext(s, t, "camp-op", 1)
	c.Params = gin.Params{{Key: "id", Value: foreign.ID}}
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	s.handleCampaignMitre(c)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for a foreign campaign (%s)", w.Code, w.Body.String())
	}
	if body := w.Body.String(); strings.Contains(body, "theirs") || strings.Contains(body, "camp-theirs") {
		t.Fatalf("the refusal leaked the campaign: %s", body)
	}
}

// TestMITRETimelineFallbackIsTenantScoped: without a campaign id the timeline is a
// fleet-wide task list, and it ran on the bare pool handle -- every tenant's task
// types and counts were returned.
func TestMITRETimelineFallbackIsTenantScoped(t *testing.T) {
	s := mustTenantServer(t)
	seedTenantAgent(t, s, "tl-mine", 1)
	seedTenantAgent(t, s, "tl-theirs", 2)

	mine := seedTask(t, s, "tl-mine", "shell", "whoami", "completed")
	if err := s.db.Model(&db.Task{}).Where("id = ?", mine.ID).Update("tenant_id", 1).Error; err != nil {
		t.Fatalf("stamp tenant: %v", err)
	}
	for i := 0; i < 2; i++ {
		foreign := seedTask(t, s, "tl-theirs", "shell", "whoami", "completed")
		if err := s.db.Model(&db.Task{}).Where("id = ?", foreign.ID).Update("tenant_id", 2).Error; err != nil {
			t.Fatalf("stamp tenant: %v", err)
		}
	}

	c, w := tenantScopedAdminContext(s, t, "tl-op", 1)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	s.handleMitreTimeline(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	var phases []struct {
		Phase     string `json:"phase"`
		TaskCount int    `json:"task_count"`
	}
	unmarshalData(t, w.Body.Bytes(), &phases)
	total := 0
	for _, p := range phases {
		total += p.TaskCount
	}
	if total != 1 {
		t.Fatalf("timeline counted %d tasks, want 1 (only the caller's tenant): %s", total, w.Body.String())
	}
}
