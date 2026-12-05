package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/config"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/testutil"
)

type readinessTestCloser struct {
	running bool
}

func (c *readinessTestCloser) Close() error {
	c.running = false
	return nil
}

func (c *readinessTestCloser) IsRunning() bool {
	return c.running
}

type listenerReadySnapshot struct {
	Status string `json:"status"`
	Checks struct {
		Listeners        json.RawMessage            `json:"listeners"`
		ListenerFailures []listenerReadinessFailure `json:"listener_failures"`
	} `json:"checks"`
}

func newListenerReadyServer(t *testing.T) *Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg := config.DefaultConfig()
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = 18080
	cfg.Server.TLSEnabled = false
	return &Server{
		db:             testutil.SetupTestDB(t),
		cfg:            cfg,
		extraListeners: make(map[string]io.Closer),
	}
}

func createListenerReadyRow(t *testing.T, s *Server, name string, enabled bool, status string) db.Listener {
	t.Helper()
	row := db.Listener{
		Name: name, Scheme: "http", Type: "http", Protocol: "http",
		Host: "127.0.0.1", Port: 19081, Enabled: enabled, Status: status,
	}
	if err := s.db.Create(&row).Error; err != nil {
		t.Fatalf("create listener: %v", err)
	}
	return row
}

func probeListenerReady(t *testing.T, s *Server) (int, listenerReadySnapshot) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/ready", nil)
	s.handleReadyCheck(c)
	var payload listenerReadySnapshot
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode ready response: %v; body=%s", err, w.Body.String())
	}
	return w.Code, payload
}

func listenerReadyCount(t *testing.T, payload listenerReadySnapshot) int64 {
	t.Helper()
	var count int64
	if err := json.Unmarshal(payload.Checks.Listeners, &count); err != nil {
		t.Fatalf("listeners is no longer a count: %s (%v)", payload.Checks.Listeners, err)
	}
	return count
}

func TestReadyRejectsUnavailableEnabledListeners(t *testing.T) {
	tests := []struct {
		name       string
		status     string
		runtime    string
		wantReason string
	}{
		// A persisted error with a live socket must NOT fail /ready: the
		// status is history (written when a bind or probe failed) and the
		// restore path used to leave it behind across restarts. The stale
		// row is corrected instead, which TestReadyClearsStaleErrorStatus
		// pins.
		{name: "enabled error with stopped runtime", status: "error", runtime: "stopped", wantReason: "database status is error"},
		{name: "enabled but absent from registry", status: "running", runtime: "missing", wantReason: "not running in this process"},
		{name: "registry unavailable", status: "running", runtime: "unavailable", wantReason: "registry is unavailable"},
		{name: "runtime reports stopped", status: "running", runtime: "stopped", wantReason: "runtime reports stopped"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newListenerReadyServer(t)
			row := createListenerReadyRow(t, s, "broken-c2", true, tc.status)
			key := listenerKey(&row)
			switch tc.runtime {
			case "running":
				s.extraListeners[key] = &readinessTestCloser{running: true}
			case "stopped":
				s.extraListeners[key] = &readinessTestCloser{running: false}
			case "unavailable":
				s.extraListeners = nil
			}

			code, payload := probeListenerReady(t, s)
			if code != http.StatusServiceUnavailable {
				t.Fatalf("status=%d, want 503; body=%+v", code, payload)
			}
			if got := listenerReadyCount(t, payload); got != 1 {
				t.Fatalf("listeners count=%d, want 1", got)
			}
			if len(payload.Checks.ListenerFailures) != 1 {
				t.Fatalf("listener failures=%+v, want one actionable failure", payload.Checks.ListenerFailures)
			}
			failure := payload.Checks.ListenerFailures[0]
			if failure.ListenerID != row.ID || failure.Name != row.Name || failure.Address == "" {
				t.Fatalf("failure does not identify the listener: %+v", failure)
			}
			if !strings.Contains(failure.Reason, tc.wantReason) {
				t.Fatalf("failure reason=%q, want it to contain %q", failure.Reason, tc.wantReason)
			}
		})
	}
}

// TestReadyClearsStaleErrorStatus pins the defect that kept the console
// unready after a listener recovered: only failures were persisted at
// startup, so a single bind error stayed status="error" forever while the
// socket was serving. Readiness now decides from the live registry and
// repairs the row.
func TestReadyClearsStaleErrorStatus(t *testing.T) {
	s := newListenerReadyServer(t)
	row := createListenerReadyRow(t, s, "stale-8443", true, "error")
	s.extraListeners[listenerKey(&row)] = &readinessTestCloser{running: true}

	code, payload := probeListenerReady(t, s)
	if code != http.StatusOK {
		t.Fatalf("status=%d, want 200 for a listener that is actually serving; payload=%+v", code, payload)
	}
	if len(payload.Checks.ListenerFailures) != 0 {
		t.Fatalf("live listener reported as failing: %+v", payload.Checks.ListenerFailures)
	}
	var reloaded db.Listener
	if err := s.db.First(&reloaded, row.ID).Error; err != nil {
		t.Fatalf("reload listener: %v", err)
	}
	if reloaded.Status != "running" {
		t.Fatalf("stale status=%q, want it corrected to running", reloaded.Status)
	}
}

func TestReadyListenerRecoveryReturnsOK(t *testing.T) {
	s := newListenerReadyServer(t)
	row := createListenerReadyRow(t, s, "recovering-c2", true, "running")

	if code, payload := probeListenerReady(t, s); code != http.StatusServiceUnavailable {
		t.Fatalf("missing runtime status=%d, want 503; payload=%+v", code, payload)
	}
	s.extraListeners[listenerKey(&row)] = &readinessTestCloser{running: true}

	code, payload := probeListenerReady(t, s)
	if code != http.StatusOK {
		t.Fatalf("recovered status=%d, want 200; payload=%+v", code, payload)
	}
	if got := listenerReadyCount(t, payload); got != 1 {
		t.Fatalf("listeners count=%d, want 1", got)
	}
	if len(payload.Checks.ListenerFailures) != 0 {
		t.Fatalf("recovered listener still has failures: %+v", payload.Checks.ListenerFailures)
	}
}

func TestReadyZeroListenersIsConsoleOnlyOK(t *testing.T) {
	s := newListenerReadyServer(t)
	code, payload := probeListenerReady(t, s)
	if code != http.StatusOK {
		t.Fatalf("status=%d, want 200 for console-only deployment; payload=%+v", code, payload)
	}
	if got := listenerReadyCount(t, payload); got != 0 {
		t.Fatalf("listeners count=%d, want 0", got)
	}
	if len(payload.Checks.ListenerFailures) != 0 {
		t.Fatalf("console-only deployment has listener failures: %+v", payload.Checks.ListenerFailures)
	}
}

func TestReadyIgnoresDisabledStoppedListener(t *testing.T) {
	s := newListenerReadyServer(t)
	createListenerReadyRow(t, s, "disabled-c2", false, "error")
	code, payload := probeListenerReady(t, s)
	if code != http.StatusOK {
		t.Fatalf("status=%d, want 200 for disabled listener; payload=%+v", code, payload)
	}
	if got := listenerReadyCount(t, payload); got != 1 {
		t.Fatalf("listeners count=%d, want 1", got)
	}
	if len(payload.Checks.ListenerFailures) != 0 {
		t.Fatalf("disabled listener produced failures: %+v", payload.Checks.ListenerFailures)
	}
}

func TestReadyDefaultListenerIsServedByMainHTTP(t *testing.T) {
	s := newListenerReadyServer(t)
	row := db.Listener{
		Name: "default", Scheme: "http", Type: "http", Protocol: "http",
		Host: "127.0.0.1", Port: s.cfg.Server.Port, Enabled: true, Status: "running",
	}
	if err := s.db.Create(&row).Error; err != nil {
		t.Fatalf("create default listener: %v", err)
	}
	code, payload := probeListenerReady(t, s)
	if code != http.StatusOK {
		t.Fatalf("status=%d, want 200 for main HTTP listener; payload=%+v", code, payload)
	}
	if len(payload.Checks.ListenerFailures) != 0 {
		t.Fatalf("main HTTP listener produced failures: %+v", payload.Checks.ListenerFailures)
	}
}

func TestReadySeededDefaultListenerMatchesTLSMode(t *testing.T) {
	s := newListenerReadyServer(t)
	s.cfg.Server.Host = "0.0.0.0"
	s.cfg.Server.TLSEnabled = true
	s.EnsureDefaultListener(s.cfg.Server.Host, s.cfg.Server.Port)

	code, payload := probeListenerReady(t, s)
	if code != http.StatusOK {
		t.Fatalf("status=%d, want 200 for seeded TLS default listener; payload=%+v", code, payload)
	}
	if len(payload.Checks.ListenerFailures) != 0 {
		t.Fatalf("seeded TLS default listener produced failures: %+v", payload.Checks.ListenerFailures)
	}
}

func TestReadyListenerDatabaseFailureIsActionable(t *testing.T) {
	code, payload := probeListenerReady(t, &Server{})
	if code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d, want 503; payload=%+v", code, payload)
	}
	var listenerState string
	if err := json.Unmarshal(payload.Checks.Listeners, &listenerState); err != nil {
		t.Fatalf("unavailable listeners state=%s, want diagnostic string: %v", payload.Checks.Listeners, err)
	}
	if !strings.Contains(listenerState, "database is not initialized") {
		t.Fatalf("listeners state=%q, want database diagnostic", listenerState)
	}
	if len(payload.Checks.ListenerFailures) != 1 || !strings.Contains(payload.Checks.ListenerFailures[0].Reason, "database is unavailable") {
		t.Fatalf("listener failures=%+v, want database diagnostic", payload.Checks.ListenerFailures)
	}
}
