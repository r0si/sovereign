package server

// P5 delivery instrumentation (§7.2): landing-page opens and payload downloads
// recorded by the dedicated payload host and the panel download route. The
// log is in-memory only: a bounded ring with a fixed retention window, evicted
// lazily on record and on read. Nothing is persisted, no request content
// beyond the payload id, offered file name, remote address and User-Agent is
// stored, and failed or probe requests are never recorded.

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

const (
	// payloadEventMax bounds the ring so a busy landing page cannot grow the
	// process without limit.
	payloadEventMax = 512
	// payloadEventTTL matches the default hosted-payload retention: an event
	// older than this is dropped lazily on the next record or read.
	payloadEventTTL = 24 * time.Hour
	// payloadEventDefaultLimit is how many events a read returns when the
	// caller does not pass ?limit=.
	payloadEventDefaultLimit = 100
)

// payloadDeliveryEvent is one recorded landing-page open or payload download.
type payloadDeliveryEvent struct {
	Kind      string    `json:"kind"` // "open" or "download"
	Via       string    `json:"via"`  // "payload_host" or "panel"
	PayloadID string    `json:"payload_id"`
	Filename  string    `json:"filename,omitempty"`
	RemoteIP  string    `json:"remote_ip"`
	UserAgent string    `json:"user_agent,omitempty"`
	At        time.Time `json:"at"`
}

// payloadEventLog is the bounded in-memory registry. The zero value is ready
// to use, so a Server built as a struct literal (tests) records without extra
// wiring.
type payloadEventLog struct {
	mu     sync.Mutex
	events []payloadDeliveryEvent
}

// sanitizeEventText strips control characters and bounds a recorded field so a
// hostile User-Agent or path can neither break the JSON view nor grow memory.
func sanitizeEventText(raw string, max int) string {
	var b strings.Builder
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			continue
		}
		width := utf8.RuneLen(r)
		if width < 0 {
			width = 3
		}
		if b.Len()+width > max {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// evictExpiredLocked drops entries older than the retention window and clears
// the tail of the reused backing array so evicted entries are not kept alive.
func (l *payloadEventLog) evictExpiredLocked(now time.Time) {
	cutoff := now.Add(-payloadEventTTL)
	kept := l.events[:0]
	for _, ev := range l.events {
		if ev.At.After(cutoff) {
			kept = append(kept, ev)
		}
	}
	for i := len(kept); i < len(l.events); i++ {
		l.events[i] = payloadDeliveryEvent{}
	}
	l.events = kept
}

// record appends one event, evicting expired entries and old surplus. At is
// set to now when the caller leaves it zero (tests inject old timestamps to
// exercise retention without sleeping).
func (l *payloadEventLog) record(ev payloadDeliveryEvent) {
	if l == nil {
		return
	}
	now := time.Now().UTC()
	if ev.At.IsZero() {
		ev.At = now
	} else {
		ev.At = ev.At.UTC()
	}
	ev.Kind = sanitizeEventText(ev.Kind, 16)
	ev.Via = sanitizeEventText(ev.Via, 32)
	ev.PayloadID = sanitizeEventText(ev.PayloadID, 64)
	ev.Filename = sanitizeEventText(ev.Filename, 128)
	ev.RemoteIP = sanitizeEventText(ev.RemoteIP, 64)
	ev.UserAgent = sanitizeEventText(ev.UserAgent, 200)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.evictExpiredLocked(now)
	l.events = append(l.events, ev)
	if len(l.events) > payloadEventMax {
		l.events = append([]payloadDeliveryEvent(nil), l.events[len(l.events)-payloadEventMax:]...)
	}
}

// snapshot returns up to limit matching events, newest first, plus retained
// counts per kind. Expired entries are evicted here as well, because a quiet
// payload host would otherwise keep stale rows until the next hit. Counts
// reflect every retained event and ignore the kind filter and limit.
func (l *payloadEventLog) snapshot(limit int, kind string) ([]payloadDeliveryEvent, map[string]int) {
	counts := map[string]int{"open": 0, "download": 0}
	out := make([]payloadDeliveryEvent, 0)
	if l == nil {
		return out, counts
	}
	if limit <= 0 || limit > payloadEventMax {
		limit = payloadEventMax
	}
	now := time.Now().UTC()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.evictExpiredLocked(now)
	for _, ev := range l.events {
		if _, ok := counts[ev.Kind]; ok {
			counts[ev.Kind]++
		}
	}
	for i := len(l.events) - 1; i >= 0; i-- {
		ev := l.events[i]
		if kind != "" && ev.Kind != kind {
			continue
		}
		if len(out) >= limit {
			break
		}
		out = append(out, ev)
	}
	return out, counts
}

// handlePayloadEvents lists recent landing-page opens and payload downloads
// recorded in memory by the payload host and the panel download route. It is
// a read-only view: no audit row and no state beyond lazy TTL eviction.
func (s *Server) handlePayloadEvents(c *gin.Context) {
	limit := payloadEventDefaultLimit
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > payloadEventMax {
			respondError(c, http.StatusBadRequest, "limit must be an integer between 1 and 512")
			return
		}
		limit = n
	}
	kind := strings.ToLower(strings.TrimSpace(c.Query("kind")))
	if kind != "" && kind != "open" && kind != "download" {
		respondError(c, http.StatusBadRequest, "kind must be open or download")
		return
	}
	events, counts := s.payloadEvents.snapshot(limit, kind)
	s.payloadHostMu.Lock()
	running := s.payloadHostSrv != nil && s.payloadHostSrv.ln != nil
	s.payloadHostMu.Unlock()
	respond(c, gin.H{
		"events":               events,
		"counts":               counts,
		"payload_host_running": running,
		"retention_hours":      int(payloadEventTTL / time.Hour),
		"max_events":           payloadEventMax,
	})
}

// recordPayloadHostEvent records an event seen by the dedicated payload host.
// Engines built without the wiring (unit tests that construct payloadHost
// directly) have a nil log and record nothing.
func (ph *payloadHost) recordPayloadHostEvent(kind, payloadID, filename string, r *http.Request) {
	if ph == nil || ph.events == nil || r == nil {
		return
	}
	ph.events.record(payloadDeliveryEvent{
		Kind: kind, Via: "payload_host", PayloadID: payloadID, Filename: filename,
		RemoteIP: remoteHostOnly(r.RemoteAddr), UserAgent: r.UserAgent(),
	})
}

// recordPanelPayloadDownload records a successful download through the panel
// route (/payloads/:id/:filename), which has no payloadHost instance. The
// caller only invokes it after the response completed with 200.
func (s *Server) recordPanelPayloadDownload(c *gin.Context, payloadID, filename string) {
	if s == nil || c == nil || c.Request == nil {
		return
	}
	s.payloadEvents.record(payloadDeliveryEvent{
		Kind: "download", Via: "panel", PayloadID: payloadID, Filename: filename,
		RemoteIP: c.ClientIP(), UserAgent: c.Request.UserAgent(),
	})
}
