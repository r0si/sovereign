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
// instance that faces a redirector answers no login endpoint and no operator API.
// Everything an implant needs must still be registered.
func TestConsolePlaneIsAbsentWhenDisabled(t *testing.T) {
	s := consolePlaneServer(t, false)

	for _, path := range []string{"/login", "/lang/set", "/api/v1/agents", "/api/agents"} {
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

// TestConsolePlaneIsPresentWhenEnabled is the other half of the switch: with the
// default configuration the API login endpoint and operator API exist, so the knob
// cannot silently disable the console for everybody. The retired browser page is
// gone: GET /login is 404 and only POST /api/login authenticates.
func TestConsolePlaneIsPresentWhenEnabled(t *testing.T) {
	s := consolePlaneServer(t, true)

	if code := probePath(t, s, http.MethodPost, "/api/login").Code; code == http.StatusNotFound {
		t.Fatal("/api/login answered 404 with console_enabled at its default")
	}
	if code := probePath(t, s, http.MethodGet, "/login").Code; code != http.StatusNotFound {
		t.Fatalf("retired GET /login = %d, want 404 JSON", code)
	}
	if code := probePath(t, s, http.MethodPost, "/login").Code; code != http.StatusNotFound {
		t.Fatalf("retired POST /login = %d, want 404", code)
	}
	// The operator API exists: unauthenticated access is refused by auth (401/403),
	// which is a different answer from "no such route".
	if code := probePath(t, s, http.MethodGet, "/api/v1/agents").Code; code == http.StatusNotFound {
		t.Fatal("/api/v1/agents answered 404 with the console enabled")
	}
}

// hasHeader reports whether the recorder carries a header the global middleware chain
// sets. Used to compare the two engines' chains.
func hasHeader(w *httptest.ResponseRecorder, name string) bool {
	return w.Header().Get(name) != ""
}

// TestConsoleListenerSplitsTheEngines is the point of server.console_listen: with an
// address configured the operator plane lives on its own engine, so the beacon port has
// no login route in its handler table — not merely a filtered one.
func TestConsoleListenerSplitsTheEngines(t *testing.T) {
	gin.SetMode(gin.TestMode)
	database := testutil.SetupTestDB(t)
	cfg := config.DefaultConfig()
	cfg.Server.JWTSecret = "test-secret-for-split-engines-32!"
	cfg.Server.ConsoleListen = "127.0.0.1:18081"
	setServerTestKeys(cfg)
	crypto.InitLootEncryption(cfg.Crypto.LootKey)

	s := New(cfg, database)
	s.SetupRoutes()

	if s.consoleRouter == nil {
		t.Fatal("console_listen did not create a console engine")
	}

	// Beacon engine: no login, no language setter, no operator API; beacon ingest
	// still reaches its handler.
	beaconEngine := s.router
	for _, probe := range []struct{ method, path string }{
		{http.MethodGet, "/login"},
		{http.MethodPost, "/api/login"},
		{http.MethodGet, "/api/v1/agents"},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(probe.method, probe.path, nil)
		req.Header.Set("Accept", "application/json")
		beaconEngine.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("beacon engine %s %s = %d, want 404", probe.method, probe.path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/beacon", strings.NewReader("{}"))
	beaconEngine.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "beacon") {
		t.Fatalf("beacon ingest on the beacon engine = %d %q, want 400 with a beacon error", w.Code, w.Body.String())
	}

	// Console engine: the API login endpoint and operator API live here, and the
	// beacon ingest does not (its NoRoute answers JSON 404 for an API client).
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/login", nil)
	req.Header.Set("Accept", "application/json")
	s.consoleRouter.ServeHTTP(w, req)
	if w.Code == http.StatusNotFound {
		t.Fatal("/api/login is missing from the console engine")
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil)
	req.Header.Set("Accept", "application/json")
	s.consoleRouter.ServeHTTP(w, req)
	if w.Code == http.StatusNotFound {
		t.Fatal("/api/v1/agents is missing from the console engine")
	}

	// Both chains carry the same global middleware: the security headers are the
	// cheapest observable proof that one engine was not built by hand and left bare.
	for name, engine := range map[string]*gin.Engine{"beacon": s.router, "console": s.consoleRouter} {
		w = httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
		if !hasHeader(w, "X-Content-Type-Options") {
			t.Fatalf("%s engine is missing the security headers", name)
		}
	}
}

// TestSingleEngineKeepsBothPlanes pins the default: no console_listen means one engine,
// which is what every existing deployment runs.
func TestSingleEngineKeepsBothPlanes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := consolePlaneServer(t, true)
	if s.consoleRouter != nil {
		t.Fatal("a console engine was created without server.console_listen")
	}
}
