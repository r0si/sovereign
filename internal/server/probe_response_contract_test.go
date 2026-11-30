package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestProbeResponseEnvelopeContract(t *testing.T) {
	s := mustTenantServer(t)
	for _, tc := range []struct {
		path  string
		serve func(*gin.Context)
	}{
		{path: "/health", serve: s.handleHealthCheck},
		{path: "/ready", serve: s.handleReadyCheck},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, tc.path, nil)
			tc.serve(c)
			var payload map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if _, wrapped := payload["success"]; wrapped {
				t.Fatalf("public probe %s unexpectedly used the success envelope: %s", tc.path, w.Body.String())
			}
			if _, ok := payload["status"]; !ok {
				t.Fatalf("public probe %s has no top-level status: %s", tc.path, w.Body.String())
			}
		})
	}

	t.Run("/api/v1/health", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
		s.apiHealth(c)
		var payload struct {
			Success bool           `json:"success"`
			Data    map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if !payload.Success || payload.Data["status"] != "ok" {
			t.Fatalf("API health did not use the success envelope: %s", w.Body.String())
		}
	})
}
