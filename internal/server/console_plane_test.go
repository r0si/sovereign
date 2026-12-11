package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/config"
	"github.com/r0si/sovereign/internal/crypto"
	"github.com/r0si/sovereign/internal/testutil"
)

// consolePlaneServer builds a routed server with the operator plane on or off.
func consolePlaneServer(t *testing.T, consoleEnabled bool) *Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	database := testutil.SetupTestDB(t)
	cfg := config.DefaultConfig()
	cfg.Server.JWTSecret = "test-secret-for-plane-split-32ch!"
	cfg.Server.ConsoleEnabled = consoleEnabled
	setServerTestKeys(cfg)
	crypto.InitLootEncryption(cfg.Crypto.LootKey)
	s := New(cfg, database)
	s.SetupRoutes()
	return s
}

func probePath(t *testing.T, s *Server, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("Accept", "application/json")
	req.RemoteAddr = "10.9.9.9:12345"
	s.router.ServeHTTP(w, req)
	return w
}

// TestConsolePlaneIsAbsentWhenDisabled is the point of server.console_enabled: an
// instance that faces a redirector answers no login page, no language setter and no
// operator API. Everything an implant needs must still be registered.
func TestConsolePlaneIsAbsentWhenDisabled(t *testing.T) {
	s := consolePlaneServer(t, false)

	for _, path := range []string{"/login", "/lang/set", "/api/v1/agents", "/api/agents", "/api/settings"} {
		code := probePath(t, s, http.MethodGet, path).Code
		if code != http.StatusNotFound {
			t.Fatalf("%s on a beacon-only instance = %d, want 404", path, code)
		}
	}
	// POST matters too: the login form is the route an attacker would find.
	for _, path := range []string{"/login", "/api/login"} {
		code := probePath(t, s, http.MethodPost, path).Code
		if code != http.StatusNotFound {
			t.Fatalf("POST %s = %d, want 404", path, code)
		}
	}

	// The beacon plane must survive: health/readiness for orchestrators, beacon
	// ingest for implants and the external-C2 socket.
	for _, path := range []string{"/health", "/ready"} {
		if code := probePath(t, s, http.MethodGet, path).Code; code != http.StatusOK {
			t.Fatalf("%s = %d, want 200", path, code)
		}
	}
	// A beacon-shaped request is accepted by the handler and rejected on its body
	// (400 invalid beacon payload) — not 404, which would mean the route is gone.
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/beacon", strings.NewReader("{}"))
	req.RemoteAddr = "10.9.9.9:12345"
	s.router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "beacon") {
		t.Fatalf("beacon ingest on a beacon-only instance = %d %q, want 400 with a beacon error", w.Code, w.Body.String())
	}
}

// TestConsolePlaneIsPresentByDefault is the other half of the switch: with the
// default configuration the login page and operator API exist, so the knob cannot
// silently disable the console for everybody.
func TestConsolePlaneIsPresentWhenEnabled(t *testing.T) {
	s := consolePlaneServer(t, true)

	if code := probePath(t, s, http.MethodGet, "/login").Code; code == http.StatusNotFound {
		t.Fatal("/login answered 404 with console_enabled at its default")
	}
	// The operator API exists: unauthenticated access is refused by auth (401/403),
	// which is a different answer from "no such route".
	if code := probePath(t, s, http.MethodGet, "/api/v1/agents").Code; code == http.StatusNotFound {
		t.Fatal("/api/v1/agents answered 404 with the console enabled")
	}
}
