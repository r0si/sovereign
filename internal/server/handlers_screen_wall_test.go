package server

// Tests for GET /api/screens/latest, the screen wall aggregate read.

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/zshell/internal/db"
)

// tinyScreenPNG is a valid 1x1 transparent PNG so MIME and dimension parsing
// run on real bytes rather than a synthetic payload.
var tinyScreenPNG = []byte{
	0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
	0x89, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
	0x42, 0x60, 0x82,
}

type screenWallResp struct {
	Screens []struct {
		AgentID    string `json:"agent_id"`
		Hostname   string `json:"hostname"`
		OS         string `json:"os"`
		Status     string `json:"status"`
		HasImage   bool   `json:"has_image"`
		Image      string `json:"image"`
		Mime       string `json:"mime"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		Source     string `json:"source"`
		CaptureID  string `json:"capture_id"`
		CapturedAt string `json:"captured_at"`
	} `json:"screens"`
	Count       int    `json:"count"`
	Total       int    `json:"total"`
	GeneratedAt string `json:"generated_at"`
}

// wallCtx builds a bare GET context for the handler.
func wallCtx(target string) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, target, nil)
	return c, w
}

func decodeScreenPNGDataURL(t *testing.T, got string) []byte {
	t.Helper()
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(got, prefix) {
		t.Fatalf("image data URL prefix wrong: %.60q", got)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(got, prefix))
	if err != nil {
		t.Fatalf("image data URL base64: %v", err)
	}
	return raw
}

func TestHandleScreensLatestAggregatesVisibleBeacons(t *testing.T) {
	s := newAgentTestServer(t)
	s.cfg.Server.DataDir = t.TempDir()
	now := time.Now()
	// last_seen desc: alpha (newest) > bravo > charlie.
	seed := []db.Implant{
		{ID: "wall-bravo", Hostname: "WIN-B", OS: "windows", LastSeen: now.Add(-2 * time.Minute)},
		{ID: "wall-charlie", Hostname: "WIN-C", OS: "windows", LastSeen: now.Add(-5 * time.Minute)},
		{ID: "wall-alpha", Hostname: "WIN-A", OS: "linux", LastSeen: now.Add(-10 * time.Second)},
	}
	for i := range seed {
		if err := s.db.Create(&seed[i]).Error; err != nil {
			t.Fatalf("seed agent: %v", err)
		}
	}

	// alpha: two persisted files; the newer mtime must win. Also a non-image
	// file that the screenshot list ignores.
	dirA := filepath.Join(s.cfg.Server.DataDir, "screenshots", "wall-alpha")
	if err := os.MkdirAll(dirA, 0o700); err != nil {
		t.Fatal(err)
	}
	oldPath := filepath.Join(dirA, "screenshot_1_1.png")
	newPath := filepath.Join(dirA, "screenshot_2_2.png")
	if err := os.WriteFile(oldPath, []byte("old-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, tinyScreenPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := now.Add(-time.Hour)
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirA, "notes.txt"), []byte("ignore me"), 0o600); err != nil {
		t.Fatal(err)
	}

	// bravo: no persisted file at all, but a live monitor frame in memory.
	s.screenMonitorMu.Lock()
	s.ensureScreenMonitorMapsLocked()
	s.screenMonitorImplants["wall-bravo"] = now
	s.screenMonitorMu.Unlock()
	s.screenFrameMu.Lock()
	s.screenFrames = map[string]cachedScreenFrame{
		"wall-bravo": {data: base64.StdEncoding.EncodeToString(tinyScreenPNG), mime: "image/png", capturedAt: now.Add(-3 * time.Second)},
	}
	s.screenFrameMu.Unlock()

	// charlie: nothing anywhere -> placeholder entry.

	c, w := wallCtx("/api/screens/latest")
	s.handleScreensLatest(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp screenWallResp
	unmarshalData(t, w.Body.Bytes(), &resp)
	if resp.Count != 3 || resp.Total != 3 || len(resp.Screens) != 3 {
		t.Fatalf("counts = %d/%d, len=%d; want 3/3/3", resp.Count, resp.Total, len(resp.Screens))
	}
	if resp.GeneratedAt == "" {
		t.Error("generated_at missing")
	}
	if got := []string{resp.Screens[0].AgentID, resp.Screens[1].AgentID, resp.Screens[2].AgentID}; got[0] != "wall-alpha" || got[1] != "wall-bravo" || got[2] != "wall-charlie" {
		t.Fatalf("screen order = %v, want last_seen desc", got)
	}

	alpha := resp.Screens[0]
	if alpha.Hostname != "WIN-A" || alpha.OS != "linux" || !alpha.HasImage || alpha.Source != "file" {
		t.Fatalf("alpha entry unexpected: %+v", alpha)
	}
	if alpha.CaptureID != "screenshot_2_2.png" || alpha.Mime != "image/png" || alpha.Width != 1 || alpha.Height != 1 {
		t.Fatalf("alpha metadata unexpected: %+v", alpha)
	}
	if alpha.CapturedAt == "" {
		t.Error("alpha captured_at missing")
	}
	if raw := decodeScreenPNGDataURL(t, alpha.Image); string(raw) != string(tinyScreenPNG) {
		t.Fatalf("alpha image bytes differ from newest file on disk (%d vs %d)", len(raw), len(tinyScreenPNG))
	}

	bravo := resp.Screens[1]
	if !bravo.HasImage || bravo.Source != "live" || bravo.Width != 1 || bravo.Height != 1 {
		t.Fatalf("bravo entry unexpected: %+v", bravo)
	}
	if !strings.HasPrefix(bravo.CaptureID, "live-") {
		t.Fatalf("live capture id = %q", bravo.CaptureID)
	}
	if raw := decodeScreenPNGDataURL(t, bravo.Image); string(raw) != string(tinyScreenPNG) {
		t.Fatal("live image bytes differ")
	}

	charlie := resp.Screens[2]
	if charlie.HasImage || charlie.Image != "" || charlie.Source != "" {
		t.Fatalf("charlie should be a placeholder entry: %+v", charlie)
	}
	if charlie.Hostname != "WIN-C" || charlie.Status != "offline" {
		t.Fatalf("charlie metadata unexpected: %+v", charlie)
	}

	// limit bounds the page while total still describes the whole visible fleet.
	c2, w2 := wallCtx("/api/screens/latest?limit=2")
	s.handleScreensLatest(c2)
	var resp2 screenWallResp
	unmarshalData(t, w2.Body.Bytes(), &resp2)
	if len(resp2.Screens) != 2 || resp2.Count != 2 || resp2.Total != 3 {
		t.Fatalf("limit=2 -> len=%d count=%d total=%d", len(resp2.Screens), resp2.Count, resp2.Total)
	}

	// Read-only: no queued tasks, no audit rows, monitor map untouched.
	var tasks int64
	if err := s.db.Model(&db.Task{}).Count(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	if tasks != 0 {
		t.Fatalf("screen wall aggregate queued %d tasks, want 0", tasks)
	}
	var audits int64
	if err := s.db.Model(&db.AuditLog{}).Count(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if audits != 0 {
		t.Fatalf("screen wall aggregate wrote %d audit rows, want 0", audits)
	}
}

func TestHandleScreensLatestExpiredLiveFallsBackToFile(t *testing.T) {
	s := newAgentTestServer(t)
	s.cfg.Server.DataDir = t.TempDir()
	agent := db.Implant{ID: "wall-expired", Hostname: "WIN-E", OS: "windows", LastSeen: time.Now()}
	if err := s.db.Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.cfg.Server.DataDir, "screenshots", agent.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "screenshot_9_9.png"), tinyScreenPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	// A dead stream entry (older than screenMonitorStaleAfter) is not live: the
	// aggregate read must drop it and use the persisted file instead.
	s.screenMonitorMu.Lock()
	s.ensureScreenMonitorMapsLocked()
	s.screenMonitorImplants["wall-expired"] = time.Now().Add(-2 * screenMonitorStaleAfter)
	s.screenMonitorMu.Unlock()
	s.screenFrameMu.Lock()
	s.screenFrames = map[string]cachedScreenFrame{"wall-expired": {data: "should-not-be-used", mime: "image/jpeg", capturedAt: time.Now()}}
	s.screenFrameMu.Unlock()

	c, w := wallCtx("/api/screens/latest")
	s.handleScreensLatest(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp screenWallResp
	unmarshalData(t, w.Body.Bytes(), &resp)
	if len(resp.Screens) != 1 || resp.Screens[0].Source != "file" || !resp.Screens[0].HasImage {
		t.Fatalf("expired live entry was used: %+v", resp.Screens)
	}
}

func TestHandleScreensLatestRejectsBadLimit(t *testing.T) {
	s := newAgentTestServer(t)
	for _, target := range []string{
		"/api/screens/latest?limit=0",
		"/api/screens/latest?limit=65",
		"/api/screens/latest?limit=abc",
		"/api/screens/latest?limit=-1",
	} {
		c, w := wallCtx(target)
		s.handleScreensLatest(c)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: status=%d, want 400; body=%s", target, w.Code, w.Body.String())
		}
		var env struct {
			Success bool   `json:"success"`
			Error   string `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.Success || env.Error == "" {
			t.Errorf("%s: error envelope unexpected: %s", target, w.Body.String())
		}
	}
}

func TestHandleScreensLatestTenantScope(t *testing.T) {
	s := mustTenantServer(t)
	seedTenantAgent(t, s, "wall-own", 1)
	seedTenantAgent(t, s, "wall-foreign", 2)

	c, w := tenantScopedAdminContext(s, t, "wall-viewer", 1)
	c.Request, _ = http.NewRequest(http.MethodGet, "/api/screens/latest", nil)
	s.handleScreensLatest(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp screenWallResp
	unmarshalData(t, w.Body.Bytes(), &resp)
	if resp.Total != 1 || resp.Count != 1 || len(resp.Screens) != 1 || resp.Screens[0].AgentID != "wall-own" {
		t.Fatalf("tenant scope leaked: %+v", resp)
	}
}

func TestScreenWallStoredShotRejectsUnsafeOrOversizedFiles(t *testing.T) {
	s := newAgentTestServer(t)
	s.cfg.Server.DataDir = t.TempDir()

	// Traversal-shaped agent id never escapes the screenshots root.
	if _, ok := s.screenWallStoredShot("../../outside"); ok {
		t.Fatal("traversal agent id produced a frame")
	}
	if _, ok := s.screenWallStoredShot("..\\..\\outside"); ok {
		t.Fatal("backslash traversal agent id produced a frame")
	}
	// Empty file, non-image extension, directory named like an image: no frame.
	dir := filepath.Join(s.cfg.Server.DataDir, "screenshots", "wall-bad")
	if err := os.MkdirAll(filepath.Join(dir, "dir.png"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "screenshot_1.png"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "screenshot_2.txt"), tinyScreenPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.screenWallStoredShot("wall-bad"); ok {
		t.Fatal("empty/non-image entries produced a frame")
	}
	// Over the per-image cap is skipped rather than embedded.
	big := filepath.Join(dir, "screenshot_3.png")
	if err := os.WriteFile(big, make([]byte, screenWallMaxImageBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.screenWallStoredShot("wall-bad"); ok {
		t.Fatal("oversized screenshot was embedded")
	}
}
