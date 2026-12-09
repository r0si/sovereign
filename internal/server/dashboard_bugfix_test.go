package server

import (
	"testing"

	"github.com/r0si/sovereign/internal/db"
)

// TestNavStatsListenerCountIsTenantScoped: the sidebar badge counted every
// enabled listener on the server while the dashboard's own TotalListeners was
// tenant-scoped, so a tenant operator saw one number in the badge and a different
// one on the page, and the badge disclosed the other tenants' listener count.
func TestNavStatsListenerCountIsTenantScoped(t *testing.T) {
	s := mustTenantServer(t)
	for _, seed := range []struct {
		tenantID uint
		name     string
	}{{1, "nav-mine"}, {2, "nav-theirs-1"}, {2, "nav-theirs-2"}} {
		if err := s.db.Create(&db.Listener{
			TenantID: seed.tenantID, Name: seed.name, Scheme: "http", Type: "http",
			Protocol: "http", Host: "127.0.0.1", Port: 7000, Enabled: true, Status: "running",
		}).Error; err != nil {
			t.Fatalf("seed listener %s: %v", seed.name, err)
		}
	}

	c, _ := tenantScopedAdminContext(s, t, "nav-op", 1)
	stats := s.getNavStats(c)
	got, ok := stats["listener_count"].(int64)
	if !ok {
		t.Fatalf("listener_count has type %T", stats["listener_count"])
	}
	if got != 1 {
		t.Fatalf("listener_count = %d, want 1 (only the caller's tenant)", got)
	}
}
