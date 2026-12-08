package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/r0si/sovereign/internal/db"
)

// TestBroadcastScreenshotPatchCarriesRect: a patch must reach the console with
// its damage rectangle, and must NOT replace the cached full frame -- a console
// opened later needs a complete picture, not the newest fragment.
func TestBroadcastScreenshotPatchCarriesRect(t *testing.T) {
	database := newContractDB(t)
	agent := db.Implant{ID: "agent-patch", Hostname: "h", Status: "online"}
	if err := database.Create(&agent).Error; err != nil {
		t.Fatalf("create agent: %v", err)
	}
	s := &Server{db: database, ctx: context.Background()}
	s.operatorSessions = &operatorSessionTracker{sessions: make(map[uint]*WSOperatorSession)}
	operator := newTestOperatorSession(1, "screen-op")
	operator.CanViewScreen = true
	s.operatorSessions.add(operator)

	s.screenMonitorMu.Lock()
	s.ensureScreenMonitorMapsLocked()
	s.screenMonitorImplants[agent.ID] = time.Now()
	s.screenMonitorMu.Unlock()

	decode := func(raw string) map[string]string {
		t.Helper()
		var payload map[string]string
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatalf("payload is not flat JSON: %v (%s)", err, raw)
		}
		return payload
	}

	full := base64.StdEncoding.EncodeToString([]byte("full-frame"))
	s.BroadcastScreenshot(agent.ID, full)
	if got := decode(drainSession(operator)); got["rect"] != "" {
		t.Fatalf("a full frame carried a rect: %v", got)
	}

	patch := base64.StdEncoding.EncodeToString([]byte("patch"))
	s.BroadcastScreenshotPatch(agent.ID, patch, "64,32,64,64")
	got := decode(drainSession(operator))
	if got["rect"] != "64,32,64,64" {
		t.Fatalf("patch rect = %q, want 64,32,64,64", got["rect"])
	}
	if got["data"] != patch {
		t.Fatalf("patch data = %q, want %q", got["data"], patch)
	}

	// The HTTP fallback still serves the last FULL frame.
	cached, ok := s.latestScreenFrame(agent.ID)
	if !ok || cached.data != full {
		t.Fatalf("cached frame = %q (ok=%v), want the full frame %q", cached.data, ok, full)
	}
}
