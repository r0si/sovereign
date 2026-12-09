package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
)

func webhookSettingsCtx(t *testing.T, s *Server, body string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	c, w := tenantScopedAdminContext(s, t, "hook-op", 1)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, w
}

// TestNotificationTargetsRejectANonArrayBody: the handler stored whatever it was
// given, so a body like {"notifications":"oops"} broke the reader (the GET
// unmarshals into an array and answered 500), which left the notifications page
// unusable until the row was repaired by hand.
func TestNotificationTargetsRejectANonArrayBody(t *testing.T) {
	s := mustTenantServer(t)
	// Existing configuration that must survive a rejected save.
	if err := s.db.Save(&db.ServerConfig{
		Key: "notification_targets", Value: `[{"type":"webhook","url":"https://example.test/hook"}]`,
	}).Error; err != nil {
		t.Fatalf("seed targets: %v", err)
	}

	c, w := webhookSettingsCtx(t, s, `{"notifications":"oops"}`)
	s.handleSaveSettingsWebhooks(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for a non-array body (%s)", w.Code, w.Body.String())
	}
	var stored db.ServerConfig
	if err := s.db.Where("key = ?", "notification_targets").First(&stored).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !strings.Contains(stored.Value, "example.test") {
		t.Fatalf("a rejected save rewrote the stored targets: %s", stored.Value)
	}
}

// TestNotificationTargetsNormaliseEmptySaves: an absent or null list means "no
// targets", which the reader reports as []; storing the literal "null" made the
// two empty states disagree.
func TestNotificationTargetsNormaliseEmptySaves(t *testing.T) {
	s := mustTenantServer(t)
	for _, body := range []string{`{}`, `{"notifications":null}`, `{"notifications":[]}`} {
		c, w := webhookSettingsCtx(t, s, body)
		s.handleSaveSettingsWebhooks(c)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status = %d (%s)", body, w.Code, w.Body.String())
		}
		var stored db.ServerConfig
		if err := s.db.Where("key = ?", "notification_targets").First(&stored).Error; err != nil {
			t.Fatalf("%s: reload: %v", body, err)
		}
		if stored.Value != "[]" {
			t.Fatalf("%s: stored %q, want []", body, stored.Value)
		}
		// And the reader still answers an array.
		c, w = webhookSettingsCtx(t, s, `{}`)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		s.handleGetSettingsWebhooks(c)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: GET = %d (%s)", body, w.Code, w.Body.String())
		}
		var resp struct {
			Notifications json.RawMessage `json:"notifications"`
		}
		unmarshalData(t, w.Body.Bytes(), &resp)
		if string(resp.Notifications) != "[]" {
			t.Fatalf("%s: GET notifications = %s, want []", body, resp.Notifications)
		}
	}
}
