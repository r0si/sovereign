package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
)

// TestResolveListenerForRequestIsTenantScoped: the payload generators got the
// listener id from the FORM BODY and resolved it with a bare First, so a tenant
// operator could name another tenant's listener and receive a generated payload
// pointing at it (plus their host/port/domain in the artifact).
func TestResolveListenerForRequestIsTenantScoped(t *testing.T) {
	s := mustTenantServer(t)
	foreign := db.Listener{
		TenantID: 2, Name: "theirs", Scheme: "http", Type: "http", Protocol: "http",
		Host: "10.9.9.9", Port: 8443, Enabled: true, Status: "running",
	}
	if err := s.db.Create(&foreign).Error; err != nil {
		t.Fatalf("seed listener: %v", err)
	}

	c, _ := tenantScopedAdminContext(s, t, "gen-op", 1)
	if _, err := s.resolveListenerForRequest(c, foreign.ID); err == nil {
		t.Fatal("a foreign listener resolved for an operator request")
	}
	// The system path (an implant's own beacon, a signed staging token) keeps
	// resolving by id: those ids are already trusted.
	if _, err := s.resolveListener(foreign.ID); err != nil {
		t.Fatalf("the system lookup must still resolve: %v", err)
	}

	own := db.Listener{
		TenantID: 1, Name: "mine", Scheme: "http", Type: "http", Protocol: "http",
		Host: "10.1.1.1", Port: 8000, Enabled: true, Status: "running",
	}
	if err := s.db.Create(&own).Error; err != nil {
		t.Fatalf("seed own listener: %v", err)
	}
	resolved, err := s.resolveListenerForRequest(c, own.ID)
	if err != nil {
		t.Fatalf("own listener did not resolve: %v", err)
	}
	if resolved.C2URL != "http://10.1.1.1:8000" {
		t.Fatalf("C2URL = %q", resolved.C2URL)
	}
}

// TestListenersPickerIsTenantScoped: the generate and infrastructure pickers read
// one GLOBAL cached slice, so they listed every tenant's listeners.
func TestListenersPickerIsTenantScoped(t *testing.T) {
	s := mustTenantServer(t)
	// The cache is package-level; clear it so the test sees its own rows.
	listenerCacheMu.Lock()
	listenerCacheByTenant = map[uint]listenerCacheEntry{}
	listenerCacheMu.Unlock()

	for _, seed := range []struct {
		tenantID uint
		name     string
	}{{1, "pick-mine"}, {2, "pick-theirs"}} {
		if err := s.db.Create(&db.Listener{
			TenantID: seed.tenantID, Name: seed.name, Scheme: "http", Type: "http",
			Protocol: "http", Host: "127.0.0.1", Port: 7100, Enabled: true, Status: "running",
		}).Error; err != nil {
			t.Fatalf("seed %s: %v", seed.name, err)
		}
	}

	c, _ := tenantScopedAdminContext(s, t, "pick-op", 1)
	got := s.getListeners(c)
	if len(got) != 1 || got[0].Name != "pick-mine" {
		t.Fatalf("picker = %+v, want only the caller's tenant", got)
	}
}

// TestResolveListenerUsesTheBoundDNSZone: resolveListener reported Host as the DNS
// zone while the bind and the listener key use DNSDomain, so after a Host edit the
// generated one-liner named a zone the server never answered.
func TestResolveListenerUsesTheBoundDNSZone(t *testing.T) {
	s := mustTenantServer(t)
	l := db.Listener{
		Name: "dns-zone", Scheme: "dns", Type: "dns", Protocol: "dns",
		Host: "stale.example.test", DNSDomain: "c2.example.test",
		Enabled: true, Status: "running",
	}
	if err := s.db.Create(&l).Error; err != nil {
		t.Fatalf("seed listener: %v", err)
	}
	resolved, err := s.resolveListener(l.ID)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved.DNSDomain != "c2.example.test" {
		t.Fatalf("DNSDomain = %q, want the zone the listener binds", resolved.DNSDomain)
	}
	if resolved.C2URL != "dns://c2.example.test" {
		t.Fatalf("C2URL = %q", resolved.C2URL)
	}
}

// TestListenerHostEditMovesTheBoundZone: changing Host on a dns listener used to
// leave DNSDomain (the bound zone and the registry key) pointing at the old name.
func TestListenerHostEditMovesTheBoundZone(t *testing.T) {
	s := newListenerCRUDTestServer(t)
	l := db.Listener{
		Name: "dns-move", Scheme: "dns", Type: "dns", Protocol: "dns",
		Host: "old.example.test", DNSDomain: "old.example.test",
		Enabled: true, Status: "stopped",
	}
	if err := s.db.Create(&l).Error; err != nil {
		t.Fatalf("seed listener: %v", err)
	}

	w, c := newJSONRequest(http.MethodPut, "/", `{"host":"new.example.test","enabled":false}`)
	c.Params = gin.Params{{Key: "id", Value: itoa(int(l.ID))}}
	s.handleUpdateListener(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	var stored db.Listener
	if err := s.db.First(&stored, l.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.DNSDomain != "new.example.test" {
		t.Fatalf("DNSDomain = %q, want the new host", stored.DNSDomain)
	}
}

// TestListenersPageStillRenders keeps the picker change honest for the page path.
func TestListenersPageStillRenders(t *testing.T) {
	s := mustTenantServer(t)
	listenerCacheMu.Lock()
	listenerCacheByTenant = map[uint]listenerCacheEntry{}
	listenerCacheMu.Unlock()

	c, w := tenantScopedAdminContext(s, t, "page-op", 1)
	c.Request = httptest.NewRequest(http.MethodGet, "/infrastructure", nil)
	s.handleInfrastructurePage(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
}
