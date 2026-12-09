package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/config"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

// jsonSettingsCtx posts a settings body the way the console does: a JSON object,
// not a form. Reading only c.PostForm meant every console save applied NOTHING
// and still answered "saved".
func jsonSettingsCtx(t *testing.T, s *Server, body map[string]interface{}) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	c, w := tenantScopedAdminContext(s, t, "json-settings-op", 1)
	c.Set("user_role", db.RoleAdmin)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(payload)))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, w
}

func newJSONSettingsServer(t *testing.T) *Server {
	t.Helper()
	s := mustTenantServer(t)
	s.configPath = filepath.Join(t.TempDir(), "config.yaml")
	cfg := config.DefaultConfig()
	if err := cfg.EnsureStorageKeys(); err != nil {
		t.Fatalf("ensure storage keys: %v", err)
	}
	s.configMu.Lock()
	s.cfg = cfg
	s.configMu.Unlock()
	return s
}

// TestAgentSettingsAcceptJSONBody: the console's Agent settings form used to be a
// no-op that still reported success (and cleared skip_tls plus the working-hours
// window on the way).
func TestAgentSettingsAcceptJSONBody(t *testing.T) {
	s := newJSONSettingsServer(t)
	s.configMu.Lock()
	s.cfg.Implant.DefaultInterval = 7
	s.cfg.Implant.DefaultWorkingStart = "09:00"
	s.cfg.Implant.DefaultWorkingEnd = "17:00"
	s.configMu.Unlock()

	c, w := jsonSettingsCtx(t, s, map[string]interface{}{
		"interval":    "42",
		"jitter":      "15",
		"skip_tls":    "true",
		"user_agent":  "Mozilla/5.0",
		"working_tz":  "UTC",
		"working_end": "18:00",
	})
	s.handleSaveAgentConfig(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}

	s.configMu.RLock()
	defer s.configMu.RUnlock()
	if s.cfg.Implant.DefaultInterval != 42 || s.cfg.Implant.DefaultJitter != 15 {
		t.Fatalf("interval/jitter = %d/%d, want 42/15", s.cfg.Implant.DefaultInterval, s.cfg.Implant.DefaultJitter)
	}
	if !s.cfg.Implant.DefaultSkipTLS {
		t.Fatal("skip_tls was not applied from the JSON body")
	}
	if s.cfg.Implant.DefaultUA != "Mozilla/5.0" {
		t.Fatalf("user_agent = %q", s.cfg.Implant.DefaultUA)
	}
	if s.cfg.Implant.DefaultWorkingEnd != "18:00" {
		t.Fatalf("working_end = %q", s.cfg.Implant.DefaultWorkingEnd)
	}
	// Omitted fields keep their value instead of being wiped by omission.
	if s.cfg.Implant.DefaultWorkingStart != "09:00" {
		t.Fatalf("an omitted working_start was cleared: %q", s.cfg.Implant.DefaultWorkingStart)
	}
}

// TestAgentSettingsRejectBadNumbers: an unparsable value used to be ignored and
// the handler still answered "saved successfully".
func TestAgentSettingsRejectBadNumbers(t *testing.T) {
	s := newJSONSettingsServer(t)
	s.configMu.Lock()
	s.cfg.Implant.DefaultInterval = 11
	s.configMu.Unlock()

	for _, body := range []map[string]interface{}{
		{"interval": "abc"},
		{"interval": "-5"},
		{"jitter": "101"},
		{"max_random_interval_ms": "soon"},
	} {
		c, w := jsonSettingsCtx(t, s, body)
		s.handleSaveAgentConfig(c)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%v: status = %d, want 400 (%s)", body, w.Code, w.Body.String())
		}
	}
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	if s.cfg.Implant.DefaultInterval != 11 {
		t.Fatalf("a rejected save mutated the config: interval = %d", s.cfg.Implant.DefaultInterval)
	}
}

// TestServerSettingsAcceptJSONBody covers the second endpoint that silently did
// nothing for the console.
func TestServerSettingsAcceptJSONBody(t *testing.T) {
	s := newJSONSettingsServer(t)
	c, w := jsonSettingsCtx(t, s, map[string]interface{}{
		"log_level":         "debug",
		"offline_threshold": "90",
	})
	s.handleSaveServerConfig(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	if s.cfg.Logging.Level != "debug" {
		t.Fatalf("log_level = %q", s.cfg.Logging.Level)
	}
	if s.cfg.Server.OfflineThreshold != 90 {
		t.Fatalf("offline_threshold = %d", s.cfg.Server.OfflineThreshold)
	}

	c, w = jsonSettingsCtx(t, s, map[string]interface{}{"offline_threshold": "not-a-number"})
	s.handleSaveServerConfig(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad threshold status = %d, want 400", w.Code)
	}
}

// TestMalleableSettingsAcceptJSONBody: the console's malleable save used to turn
// the profile OFF (an absent "enabled" read as false) and clear the cover it could
// not see.
func TestMalleableSettingsAcceptJSONBody(t *testing.T) {
	s := newJSONSettingsServer(t)
	s.configMu.Lock()
	s.cfg.Malleable.Enabled = true
	s.cfg.Malleable.RequestPrepend = "keep-me"
	s.configMu.Unlock()

	c, w := jsonSettingsCtx(t, s, map[string]interface{}{
		"enabled":      "true",
		"status_code":  "200",
		"content_type": "text/html",
		"prepend":      "<html>",
		"headers_text": "X-Test: one",
	})
	s.handleSaveMalleableProfile(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	if !s.cfg.Malleable.Enabled {
		t.Fatal("the profile was disabled by its own save")
	}
	if s.cfg.Malleable.Prepend != "<html>" || s.cfg.Malleable.ContentType != "text/html" {
		t.Fatalf("malleable fields not applied: %+v", s.cfg.Malleable)
	}
	if s.cfg.Malleable.Headers["X-Test"] != "one" {
		t.Fatalf("headers = %+v", s.cfg.Malleable.Headers)
	}
	// A field the console does not submit keeps its stored cover.
	if s.cfg.Malleable.RequestPrepend != "keep-me" {
		t.Fatalf("an omitted request_prepend was cleared: %q", s.cfg.Malleable.RequestPrepend)
	}
}

// TestChangePasswordAcceptsJSONBody: the console's password form always answered
// "Current password incorrect" because the current password arrived as "".
func TestChangePasswordAcceptsJSONBody(t *testing.T) {
	// Same minimal server the password tests use (the cooldown map must be wired).
	s := newPasswordChangeServer(t)
	user := seedPasswordUser(t, s, "pw-json-op", "Old-Password-123!")

	payload, _ := json.Marshal(map[string]string{
		"current_password": "Old-Password-123!",
		"new_password":     "New-Password-456!",
		"confirm_password": "New-Password-456!",
	})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(payload)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("user_id", user.ID)
	c.Set("user", user.Username)
	c.Set("user_role", user.Role)
	s.handleChangePassword(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}

	var reloaded db.User
	if err := s.db.First(&reloaded, user.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !middleware.CheckPassword(reloaded.PasswordHash, "New-Password-456!") {
		t.Fatal("the new password was not stored")
	}
}
