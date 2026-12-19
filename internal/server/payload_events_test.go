package server

// Tests for the P5 delivery instrumentation (§7.2):
//   - payload host records landing opens (200 decoy) and served downloads;
//     404/probe/HEAD/POST requests are never recorded;
//   - the panel download route records only a completed 200 GET;
//   - the ring is bounded, TTL-evicted lazily on record and on read;
//   - GET /api/payloads/events returns the envelope, filters and validates.
//
// CI executes these; this workstation only vets the package per AGENTS.md.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/r0si/zshell/internal/db"
)

type payloadEventsResponse struct {
	Events []struct {
		Kind      string `json:"kind"`
		Via       string `json:"via"`
		PayloadID string `json:"payload_id"`
		Filename  string `json:"filename"`
		RemoteIP  string `json:"remote_ip"`
		UserAgent string `json:"user_agent"`
	} `json:"events"`
	Counts             map[string]int `json:"counts"`
	PayloadHostRunning bool           `json:"payload_host_running"`
	RetentionHours     int            `json:"retention_hours"`
	MaxEvents          int            `json:"max_events"`
}

func TestPayloadHostRecordsLandingOpenAndDownload(t *testing.T) {
	ph, payloadID, _ := newPayloadHostForTest(t, 0)
	log := &payloadEventLog{}
	ph.events = log
	token := ph.payloadDownloadToken(payloadID)
	h := http.HandlerFunc(ph.serveHTTP)

	do := func(method, target, ua string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, target, nil)
		req.RemoteAddr = "203.0.113.9:50000"
		req.Header.Set("User-Agent", ua)
		h.ServeHTTP(rec, req)
		return rec
	}

	// Landing shapes: root, prefix root (with and without trailing slash)
	// answer the decoy page with 200 and record one open each.
	for _, target := range []string{"/", "/s", "/s/"} {
		rec := do(http.MethodGet, target, "probe-agent/1.0")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Edge Decoy") {
			t.Fatalf("landing %s = %d body=%.120q", target, rec.Code, rec.Body.String())
		}
	}
	// HEAD landing is served but records nothing.
	if rec := do(http.MethodHead, "/", "probe-agent/1.0"); rec.Code != http.StatusOK {
		t.Fatalf("HEAD landing = %d", rec.Code)
	}
	// Unknown shapes, wrong token, wrong file, POST and traversal probes keep
	// the 404 decoy and are never recorded.
	for _, tc := range []struct{ method, target string }{
		{http.MethodGet, "/s/000000000000000000000000/beacon.exe"},
		{http.MethodGet, "/s/" + token + "/missing.exe"},
		{http.MethodGet, "/other"},
		{http.MethodGet, "/s/" + token + "/../" + payloadID + "/beacon.exe"},
		{http.MethodPost, "/"},
		{http.MethodPost, "/s/" + token + "/beacon.exe"},
	} {
		rec := do(tc.method, tc.target, "probe-agent/1.0")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s = %d, want 404", tc.method, tc.target, rec.Code)
		}
	}
	// HEAD download serves the bytes but is not a download event.
	if rec := do(http.MethodHead, "/s/"+token+"/beacon.exe", "probe-agent/1.0"); rec.Code != http.StatusOK {
		t.Fatalf("HEAD download = %d", rec.Code)
	}

	events, counts := log.snapshot(100, "")
	if counts["open"] != 3 || counts["download"] != 0 || len(events) != 3 {
		t.Fatalf("after landing probes counts=%v events=%d, want open=3 download=0", counts, len(events))
	}

	// The real download records payload id + offered filename + peer + UA.
	rec := do(http.MethodGet, "/s/"+token+"/beacon.exe", "Mozilla/5.0 Test")
	if rec.Code != http.StatusOK || rec.Body.String() != "MZ-fake-payload" {
		t.Fatalf("download = %d body=%q", rec.Code, rec.Body.String())
	}
	events, counts = log.snapshot(100, "")
	if counts["download"] != 1 || len(events) != 4 {
		t.Fatalf("after download counts=%v events=%d", counts, len(events))
	}
	top := events[0]
	if top.Kind != "download" || top.Via != "payload_host" || top.PayloadID != payloadID || top.Filename != "beacon.exe" {
		t.Fatalf("top event = %+v", top)
	}
	if top.RemoteIP != "203.0.113.9" || top.UserAgent != "Mozilla/5.0 Test" || top.At.IsZero() {
		t.Fatalf("top event metadata = %+v", top)
	}

	// Kind filter and limit: newest first, counts stay global.
	opens, counts := log.snapshot(1, "open")
	if len(opens) != 1 || opens[0].Kind != "open" || opens[0].PayloadID != "" || counts["open"] != 3 || counts["download"] != 1 {
		t.Fatalf("filtered snapshot = %+v counts=%v", opens, counts)
	}
}

func TestPayloadEventLogBoundedTTLEvictedLazily(t *testing.T) {
	var log payloadEventLog
	// Older than the 24h retention window.
	old := time.Now().UTC().Add(-payloadEventTTL - time.Hour)
	// An already-expired entry left in the ring must disappear on the next
	// record (record evicts before appending).
	log.record(payloadDeliveryEvent{Kind: "open", Via: "payload_host", At: old})
	log.record(payloadDeliveryEvent{Kind: "open", Via: "payload_host"})
	events, counts := log.snapshot(100, "")
	if len(events) != 1 || counts["open"] != 1 {
		t.Fatalf("expired entry survived a record: events=%d counts=%v", len(events), counts)
	}

	// Retention is applied on the read path too: an entry that ages past the
	// window while the log is idle is dropped by snapshot.
	var idle payloadEventLog
	idle.mu.Lock()
	// Directly seed the ring with a stale entry to simulate time passing
	// without sleeping.
	idle.events = []payloadDeliveryEvent{
		{Kind: "open", Via: "payload_host", At: old},
		{Kind: "download", Via: "panel", At: time.Now().UTC()},
	}
	idle.mu.Unlock()
	events, counts = idle.snapshot(100, "")
	if len(events) != 1 || events[0].Kind != "download" || counts["open"] != 0 || counts["download"] != 1 {
		t.Fatalf("stale entry survived an idle read: events=%+v counts=%v", events, counts)
	}

	// Overflow trims the oldest entries and keeps the newest.
	var ring payloadEventLog
	for i := 0; i < payloadEventMax+30; i++ {
		ring.record(payloadDeliveryEvent{Kind: "open", Via: "payload_host", Filename: "f" + strconv.Itoa(i)})
	}
	events, counts = ring.snapshot(payloadEventMax, "")
	if len(events) != payloadEventMax || len(ring.events) != payloadEventMax || counts["open"] != payloadEventMax {
		t.Fatalf("ring not bounded: events=%d backing=%d counts=%v", len(events), len(ring.events), counts)
	}
	// The newest entry survived and the oldest overflowed entry is gone.
	if events[0].Filename != "f"+strconv.Itoa(payloadEventMax+29) {
		t.Fatalf("newest event = %q, want f%d", events[0].Filename, payloadEventMax+29)
	}
	for _, ev := range events {
		if ev.Filename == "f0" {
			t.Fatalf("overflowed oldest entry survived the trim")
		}
	}
	// Limit over the maximum clamps instead of allocating.
	if got, _ := ring.snapshot(100000, ""); len(got) != payloadEventMax {
		t.Fatalf("oversized limit returned %d events, want cap %d", len(got), payloadEventMax)
	}
}

func TestPayloadEventLogSanitizesRecordedText(t *testing.T) {
	var log payloadEventLog
	log.record(payloadDeliveryEvent{
		Kind: "download", Via: "panel", PayloadID: "id", Filename: "a\x00b\r\nc",
		RemoteIP: "198.51.100.7", UserAgent: "ua\twith\x7fcontrol\r\n" + strings.Repeat("A", 500),
	})
	events, _ := log.snapshot(10, "")
	if len(events) != 1 {
		t.Fatalf("events=%d", len(events))
	}
	ev := events[0]
	if ev.Filename != "abc" {
		t.Fatalf("filename not sanitized: %q", ev.Filename)
	}
	if strings.ContainsAny(ev.UserAgent, "\t\x7f\r\n") || len(ev.UserAgent) > 200 || !strings.HasPrefix(ev.UserAgent, "uawithcontrol") {
		t.Fatalf("user agent not sanitized/bounded: %q (len %d)", ev.UserAgent, len(ev.UserAgent))
	}
}

func TestHandlePayloadEventsEnvelopeFilterAndValidation(t *testing.T) {
	s := mustTenantServer(t)
	seedMissingAPIAdmin(t, s)
	s.payloadEvents.record(payloadDeliveryEvent{Kind: "open", Via: "payload_host", RemoteIP: "203.0.113.5", UserAgent: "opening"})
	s.payloadEvents.record(payloadDeliveryEvent{Kind: "download", Via: "payload_host", PayloadID: "p1", Filename: "beacon.exe", RemoteIP: "203.0.113.5", UserAgent: "downloading"})
	s.payloadEvents.record(payloadDeliveryEvent{Kind: "download", Via: "panel", PayloadID: "p2", Filename: "b.exe", RemoteIP: "203.0.113.6"})

	c, w := genJSONCtx(http.MethodGet, "/api/payloads/events", "")
	s.handlePayloadEvents(c)
	if w.Code != http.StatusOK {
		t.Fatalf("events status=%d body=%s", w.Code, w.Body.String())
	}
	var resp payloadEventsResponse
	unmarshalData(t, w.Body.Bytes(), &resp)
	if len(resp.Events) != 3 || resp.Counts["open"] != 1 || resp.Counts["download"] != 2 {
		t.Fatalf("unfiltered response = %+v", resp)
	}
	if resp.Events[0].Kind != "download" || resp.Events[0].Via != "panel" || resp.Events[2].Kind != "open" {
		t.Fatalf("events not newest first: %+v", resp.Events)
	}
	if resp.PayloadHostRunning || resp.RetentionHours != 24 || resp.MaxEvents != payloadEventMax || resp.Counts == nil {
		t.Fatalf("metadata = %+v", resp)
	}
	// No audit row: this is a read-only view.
	var audited int64
	if err := s.db.Model(&db.AuditLog{}).Where("action LIKE ?", "%payload%event%").Count(&audited).Error; err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if audited != 0 {
		t.Fatalf("events read wrote %d audit rows", audited)
	}

	// Filters: kind narrows events but keeps global counts; limit caps rows.
	c, w = genJSONCtx(http.MethodGet, "/api/payloads/events?kind=DOWNLOAD&limit=1", "")
	s.handlePayloadEvents(c)
	if w.Code != http.StatusOK {
		t.Fatalf("filtered status=%d body=%s", w.Code, w.Body.String())
	}
	resp = payloadEventsResponse{}
	unmarshalData(t, w.Body.Bytes(), &resp)
	if len(resp.Events) != 1 || resp.Events[0].Kind != "download" || resp.Counts["open"] != 1 || resp.Counts["download"] != 2 {
		t.Fatalf("filtered response = %+v", resp)
	}
	c, w = genJSONCtx(http.MethodGet, "/api/payloads/events?kind=open", "")
	s.handlePayloadEvents(c)
	resp = payloadEventsResponse{}
	unmarshalData(t, w.Body.Bytes(), &resp)
	if len(resp.Events) != 1 || resp.Events[0].Kind != "open" {
		t.Fatalf("open filter response = %+v", resp.Events)
	}

	// Validation: bad kind or limit is a 400 in the error envelope.
	for _, target := range []string{
		"/api/payloads/events?limit=0",
		"/api/payloads/events?limit=513",
		"/api/payloads/events?limit=abc",
		"/api/payloads/events?kind=probe",
	} {
		c, w = genJSONCtx(http.MethodGet, target, "")
		s.handlePayloadEvents(c)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"success":false`) {
			t.Errorf("%s: status=%d body=%s, want 400 error envelope", target, w.Code, w.Body.String())
		}
	}
}

func TestPanelPayloadDownloadRecordsOnlyCompleted200(t *testing.T) {
	s := mustTenantServer(t)
	dataDir := t.TempDir()
	s.cfg.Server.DataDir = dataDir
	payloadDir := filepath.Join(dataDir, "payloads", "abc123")
	if err := os.MkdirAll(payloadDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payloadDir, "beacon.exe"), []byte("MZ-PAYLOAD"), 0o600); err != nil {
		t.Fatal(err)
	}

	get := func(id, filename string) *httptest.ResponseRecorder {
		c, w := payloadCtx(id, filename)
		c.Request.Header.Set("User-Agent", "panel-download-test")
		s.handleServePayload(c)
		return w
	}
	// Successful GET -> one panel download event with the caller IP and UA.
	if w := get("abc123", "beacon.exe"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "MZ-PAYLOAD") {
		t.Fatalf("legit download = %d", w.Code)
	}
	events, counts := s.payloadEvents.snapshot(100, "")
	if counts["download"] != 1 || len(events) != 1 {
		t.Fatalf("after panel download events=%+v counts=%v", events, counts)
	}
	ev := events[0]
	if ev.Kind != "download" || ev.Via != "panel" || ev.PayloadID != "abc123" || ev.Filename != "beacon.exe" || ev.UserAgent != "panel-download-test" || ev.RemoteIP == "" {
		t.Fatalf("panel event = %+v", ev)
	}

	// Missing file, traversal and HEAD never record.
	_ = get("abc123", "missing.exe")
	_ = get("..", "config.yaml")
	_ = get("abc123", "../../x")
	hc, hw := payloadCtx("abc123", "beacon.exe")
	hc.Request = httptest.NewRequest(http.MethodHead, "/payloads/abc123/beacon.exe", nil)
	s.handleServePayload(hc)
	_ = hw
	if _, counts = s.payloadEvents.snapshot(100, ""); counts["download"] != 1 {
		t.Fatalf("failed/HEAD requests were recorded: counts=%v", counts)
	}

	// The handler view exposes the panel event through the same envelope.
	c, w := genJSONCtx(http.MethodGet, "/api/payloads/events?kind=download", "")
	s.handlePayloadEvents(c)
	var resp payloadEventsResponse
	unmarshalData(t, w.Body.Bytes(), &resp)
	if len(resp.Events) != 1 || resp.Events[0].Via != "panel" || resp.Counts["download"] != 1 {
		var raw map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &raw)
		t.Fatalf("handler view = %s", w.Body.String())
	}
}
