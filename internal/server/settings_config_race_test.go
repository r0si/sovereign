package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
)

// The settings save handlers mutate s.cfg (scalars, strings and maps) while
// the config reloader swaps the same struct under s.configMu and the settings
// page reads it under RLock. These tests pin that save handlers take the lock.
func TestSaveServerConfigRacesSettingsPageReader(t *testing.T) {
	s := mustTenantServer(t)
	s.configPath = filepath.Join(t.TempDir(), "config.yaml")

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request, _ = http.NewRequest(http.MethodGet, "/settings", nil)
				c.Set("user", "admin")
				c.Set("user_role", "admin")
				s.handleSettingsPage(c)
			}
		}()
	}
	for i := 0; i < 60; i++ {
		c1, _ := settingsFormCtx(s, t, "race-op", "admin", url.Values{
			"log_level":         {"info"},
			"offline_threshold": {"61"},
		}, nil)
		s.handleSaveServerConfig(c1)
		c2, _ := settingsFormCtx(s, t, "race-op", "admin", url.Values{
			"interval": {"30"},
			"jitter":   {"10"},
		}, nil)
		s.handleSaveAgentConfig(c2)
	}
	close(stop)
	wg.Wait()
}
