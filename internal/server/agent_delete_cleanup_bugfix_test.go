package server

import (
	"testing"
	"time"

	"github.com/r0si/sovereign/internal/db"
)

// TestDeleteAgentDropsItsScreenMonitorState: deleting an agent left both the
// screen-monitor slot and its cached frame behind (a whole base64 JPEG, reclaimed
// only by the daily sweep), and the slot kept answering "still streaming" to code
// that gates on it.
func TestDeleteAgentDropsItsScreenMonitorState(t *testing.T) {
	s := mustTenantServer(t)
	if err := s.db.Create(&db.Implant{ID: "sm-delete", TenantID: 1, Hostname: "h", Status: "online", LastSeen: time.Now()}).Error; err != nil {
		t.Fatalf("seed agent: %v", err)
	}

	key := "sm-delete"
	s.screenMonitorMu.Lock()
	s.ensureScreenMonitorMapsLocked()
	s.screenMonitorImplants[key] = time.Now()
	s.screenMonitorOps[key] = screenMonitorOp{kind: "start", at: time.Now()}
	s.screenMonitorMu.Unlock()
	s.screenFrameMu.Lock()
	if s.screenFrames == nil {
		s.screenFrames = make(map[string]cachedScreenFrame)
	}
	s.screenFrames[key] = cachedScreenFrame{data: "Zm9v", mime: "image/png", capturedAt: time.Now()}
	s.screenFrameMu.Unlock()

	if !s.deleteAgentRecord("sm-delete") {
		t.Fatal("deleteAgentRecord reported failure")
	}
	if s.IsScreenMonitoring(key) {
		t.Fatal("the deleted agent still holds a screen-monitor slot")
	}
	if _, ok := s.latestScreenFrame(key); ok {
		t.Fatal("the deleted agent kept its cached frame")
	}
	s.screenMonitorMu.Lock()
	_, opLeft := s.screenMonitorOps[key]
	s.screenMonitorMu.Unlock()
	if opLeft {
		t.Fatal("the deleted agent kept its single-flight reservation")
	}
}

// TestListAgentScreenshotsRejectsTraversal: the directory was built with a bare
// filepath.Join over a URL parameter, unlike every other per-agent path in the
// tree (which use safeJoin).
func TestListAgentScreenshotsRejectsTraversal(t *testing.T) {
	s := mustTenantServer(t)
	for _, id := range []string{"../../etc", "..\\..\\etc", "a/../../b"} {
		if _, err := s.listAgentScreenshots(id); err == nil {
			t.Fatalf("id %q produced a directory listing instead of a rejection", id)
		}
	}
	// A plain id is still a valid (empty) listing.
	if got, err := s.listAgentScreenshots("agent-1"); err != nil || len(got) != 0 {
		t.Fatalf("plain id: got %v err %v", got, err)
	}
}
