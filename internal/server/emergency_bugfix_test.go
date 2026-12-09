package server

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

// TestEmergencyStopRejectsAForeignGroup: the group-scoped kill resolved the group
// id with an unscoped First, so a tenant admin could name another tenant's group,
// have the request accepted, and see it echoed in the audit row and the fleet
// broadcast. agent_groups carries its own tenant_id, so the lookup is scoped now.
func TestEmergencyStopRejectsAForeignGroup(t *testing.T) {
	s := mustTenantServer(t)
	// The id is app-generated for groups, so it has to be set explicitly or the
	// handler reads an empty group_id and silently kills the whole fleet.
	foreign := db.AgentGroup{ID: "group-theirs", Name: "their-group", TenantID: 2}
	if err := s.db.Create(&foreign).Error; err != nil {
		t.Fatalf("seed group: %v", err)
	}

	user := db.User{Username: "es-op", TenantID: 1, Role: db.RoleAdmin, IsActive: true}
	if err := s.db.Create(&user).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
	// Emergency stop re-authenticates the caller, so the principal needs a
	// password this test knows.
	hash, err := middleware.HashPassword("es-password")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if err := s.db.Model(&db.User{}).Where("id = ?", user.ID).Update("password_hash", hash).Error; err != nil {
		t.Fatalf("set password: %v", err)
	}

	c, w := tenantScopedAdminContext(s, t, "es-op", 1)
	form := url.Values{"password": {"es-password"}, "group_id": {foreign.ID}}
	c.Request = httptest.NewRequest("POST", "/", strings.NewReader(form.Encode()))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c.Set("user_id", user.ID)
	s.handleEmergencyStop(c)

	if w.Code != 404 {
		t.Fatalf("status = %d, want 404 for a foreign group (%s)", w.Code, w.Body.String())
	}
}
