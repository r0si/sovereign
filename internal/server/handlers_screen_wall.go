package server

// GET /api/screens/latest — one aggregate read for the screen wall.
//
// The wall used to issue one GET /agents/:id/screenshot per beacon on first
// load. On a large fleet that is dozens of round trips for a single screen, so
// this endpoint returns the latest frame (live monitor cache first, then the
// newest persisted file) for up to 64 visible beacons in one response. It is
// read-only: it never starts a monitor and never queues a task.

import (
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/zshell/internal/db"
)

const (
	screenWallDefaultLimit  = 24
	screenWallMaxLimit      = 64
	screenWallMaxImageBytes = 16 << 20
)

// screenWallScreen is one beacon card on the wall. When HasImage is false the
// remaining image fields are omitted; the card shows a placeholder instead.
type screenWallScreen struct {
	AgentID    string `json:"agent_id"`
	Hostname   string `json:"hostname"`
	OS         string `json:"os"`
	Status     string `json:"status"`
	HasImage   bool   `json:"has_image"`
	Image      string `json:"image,omitempty"`
	Mime       string `json:"mime,omitempty"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Source     string `json:"source,omitempty"` // live | file
	CaptureID  string `json:"capture_id,omitempty"`
	CapturedAt string `json:"captured_at,omitempty"`
}

// screenWallStoredShot finds the newest persisted screenshot for one agent and
// returns it as a data URL. Missing directories, non-image files, empty files
// and files over the per-image cap are treated as "no screenshot yet".
func (s *Server) screenWallStoredShot(agentID string) (screenWallScreen, bool) {
	var item screenWallScreen
	dir := safeJoin(filepath.Join(s.rawDataDir(), "screenshots"), agentID)
	if dir == "" {
		return item, false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return item, false
	}
	var newest os.DirEntry
	var newestTime time.Time
	for _, e := range entries {
		if e.IsDir() || !isScreenshotFile(e.Name()) {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		if newest == nil || info.ModTime().After(newestTime) {
			newest = e
			newestTime = info.ModTime()
		}
	}
	if newest == nil {
		return item, false
	}
	fp := safeJoin(dir, newest.Name())
	if fp == "" {
		return item, false
	}
	info, err := os.Stat(fp)
	if err != nil || info.Size() <= 0 || info.Size() > screenWallMaxImageBytes {
		return item, false
	}
	data, err := os.ReadFile(fp)
	if err != nil || len(data) == 0 {
		return item, false
	}
	mime := screenshotMime(data)
	width, height := screenshotDimensions(data)
	item.HasImage = true
	item.Image = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	item.Mime = mime
	item.Width = width
	item.Height = height
	item.Source = "file"
	item.CaptureID = newest.Name()
	item.CapturedAt = newestTime.UTC().Format(time.RFC3339Nano)
	return item, true
}

// handleScreensLatest answers the screen wall's first load with one bounded
// read across visible beacons (last_seen desc). ?limit= is 1..64, default 24.
// A cached live monitor frame wins over an older persisted file, matching
// handleGetAgentScreenshot.
func (s *Server) handleScreensLatest(c *gin.Context) {
	limit := screenWallDefaultLimit
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > screenWallMaxLimit {
			respondError(c, http.StatusBadRequest, "limit must be an integer between 1 and 64")
			return
		}
		limit = n
	}

	var total int64
	if err := s.tenantScope(s.db.Model(&db.Implant{}), c).Count(&total).Error; err != nil {
		handleQueryError(c, err, "Failed to count agents for the screen wall")
		return
	}
	var agents []db.Implant
	if err := s.tenantScope(s.db.Model(&db.Implant{}), c).
		Order("last_seen DESC").Limit(limit).Find(&agents).Error; err != nil {
		handleQueryError(c, err, "Failed to list agents for the screen wall")
		return
	}

	screens := make([]screenWallScreen, 0, len(agents))
	for _, a := range agents {
		item := screenWallScreen{
			AgentID:  a.ID,
			Hostname: a.Hostname,
			OS:       a.OS,
			Status:   s.agentStatus(a).Status,
		}
		// Live monitor path first: the cached frame is the newest full frame
		// relayed by the agent while a stream is running.
		if frame, ok := s.latestScreenFrame(a.ID); ok && s.IsScreenMonitoring(a.ID) {
			if data, derr := base64.StdEncoding.DecodeString(frame.data); derr == nil && len(data) > 0 && len(data) <= screenWallMaxImageBytes {
				width, height := screenshotDimensions(data)
				item.HasImage = true
				item.Image = "data:" + frame.mime + ";base64," + frame.data
				item.Mime = frame.mime
				item.Width = width
				item.Height = height
				item.Source = "live"
				item.CaptureID = "live-" + strconv.FormatInt(frame.capturedAt.UnixNano(), 10)
				item.CapturedAt = frame.capturedAt.UTC().Format(time.RFC3339Nano)
			}
		}
		if !item.HasImage {
			if stored, ok := s.screenWallStoredShot(a.ID); ok {
				stored.AgentID, stored.Hostname, stored.OS, stored.Status = item.AgentID, item.Hostname, item.OS, item.Status
				item = stored
			}
		}
		screens = append(screens, item)
	}

	respond(c, gin.H{
		"screens":      screens,
		"count":        len(screens),
		"total":        total,
		"generated_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
}
