package server

// Tests for the P4/P5 generation handlers:
//   POST /api/payloads/delivery-kit  (themed zip + manifest + embedded QR SVG)
//   GET  /api/payloads/qr            (landing URL QR as JSON or bare SVG)
//
// Notes:
//   - p2Ctx sets the admin role but no tenant, which is fine for these
//     handlers: neither touches tenant data; the audit row resolves the
//     caller through its seeded user. We set the user to "admin" so that
//     resolveTenant accepts it (seedMissingAPIAdmin seeds a tenant-1 admin).
//   - The single-quote vs JSON escaping trap: Go raw strings keep backslashes
//     verbatim; base64 payloads avoid that entirely.

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/zshell/internal/db"
)

// deliveryKitRequestCtx builds an authenticated admin JSON request to the
// given target with a raw body.
func genJSONCtx(method, target, body string) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, target, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("user", "admin")
	c.Set("user_role", db.RoleAdmin)
	c.Set("user_id", uint(1))
	c.Set("tenant_id", uint(1))
	return c, w
}

func deliveryKitBody(t *testing.T, payload []byte, landing string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{
		"title":         "Q3 发票确认通知",
		"theme":         "invoice",
		"payload_name":  "invoice-q3.pdf.exe",
		"payload_b64":   base64.StdEncoding.EncodeToString(payload),
		"landing_url":   landing,
		"shortcut_name": "Portal",
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

type deliveryKitResponse struct {
	Filename   string `json:"filename"`
	Data       string `json:"data"`
	Size       int    `json:"size"`
	Theme      string `json:"theme"`
	Title      string `json:"title"`
	LandingURL string `json:"landing_url"`
	QR         string `json:"qr_svg"`
	Members    []struct {
		Name   string `json:"name"`
		Size   int    `json:"size"`
		SHA256 string `json:"sha256"`
	} `json:"members"`
}

func TestGenerateDeliveryKitHandler(t *testing.T) {
	s := mustTenantServer(t)
	seedMissingAPIAdmin(t, s)

	payloadBytes := []byte("MZ-fake-payload-bytes-for-delivery-kit")
	c, w := genJSONCtx(http.MethodPost, "/api/payloads/delivery-kit", deliveryKitBody(t, payloadBytes, "https://example.com/landing"))
	s.handleGenerateDeliveryKit(c)
	if w.Code != http.StatusOK {
		t.Fatalf("delivery-kit status=%d body=%s", w.Code, w.Body.String())
	}
	var resp deliveryKitResponse
	unmarshalData(t, w.Body.Bytes(), &resp)
	if resp.Filename != "delivery-kit-invoice.zip" || resp.Theme != "invoice" || resp.LandingURL != "https://example.com/landing" {
		t.Fatalf("unexpected kit metadata: %+v", resp)
	}
	zipBytes, err := base64.StdEncoding.DecodeString(resp.Data)
	if err != nil || len(zipBytes) != resp.Size || len(zipBytes) == 0 {
		t.Fatalf("kit data size mismatch: decoded=%d declared=%d err=%v", len(zipBytes), resp.Size, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("returned kit is not a readable zip: %v", err)
	}
	names := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, oerr := f.Open()
		if oerr != nil {
			t.Fatalf("open zip member %s: %v", f.Name, oerr)
		}
		var buf bytes.Buffer
		if _, cerr := buf.ReadFrom(rc); cerr != nil {
			t.Fatalf("read zip member %s: %v", f.Name, cerr)
		}
		_ = rc.Close()
		names[f.Name] = buf.Bytes()
	}
	for _, want := range []string{
		"payload/invoice-q3.pdf.exe",
		"decoy/invoice-details.html",
		"link/Portal.url",
		"talk-script.md",
		"manifest.json",
	} {
		if _, ok := names[want]; !ok {
			t.Errorf("kit zip is missing member %q (have %v)", want, zipMemberNames(names))
		}
	}
	if got := names["payload/invoice-q3.pdf.exe"]; !bytes.Equal(got, payloadBytes) {
		t.Errorf("payload round-trip differs: %q", got)
	}
	if got := names["link/Portal.url"]; !strings.Contains(string(got), "https://example.com/landing") || !strings.Contains(string(got), "[InternetShortcut]") {
		t.Errorf("shortcut content unexpected: %q", got)
	}
	if got := names["decoy/invoice-details.html"]; !strings.Contains(string(got), "invoice-q3.pdf.exe") || !strings.Contains(string(got), "Q3 发票确认通知") {
		t.Errorf("decoy html does not name the payload/title: %q", got)
	}
	// Manifest rows describe every zip member including manifest.json itself,
	// which is why the returned list has one more row than written-member data
	// would suggest: the zip holds len(names) files: payload, decoy, link,
	// talk-script and manifest. Members == len(names).
	if len(resp.Members) != len(names) {
		t.Errorf("manifest member rows=%d, zip members=%d (rows should cover all zip members)", len(resp.Members), len(names))
	}
	seenManifest := false
	for _, m := range resp.Members {
		if len(m.SHA256) != 64 || m.Size <= 0 {
			t.Errorf("manifest row malformed: %+v", m)
		}
		if m.Name == "manifest.json" {
			seenManifest = true
			if m.Size != len(names["manifest.json"]) {
				t.Errorf("manifest.json row size=%d, actual=%d", m.Size, len(names["manifest.json"]))
			}
		}
	}
	if !seenManifest {
		t.Errorf("manifest.json row missing from returned members")
	}
	// The manifest inside the zip lists the 4 data members (not itself).
	var embedded struct {
		Title   string `json:"title"`
		Theme   string `json:"theme"`
		Members []struct {
			Name   string `json:"name"`
			Size   int    `json:"size"`
			SHA256 string `json:"sha256"`
		} `json:"members"`
	}
	if err := json.Unmarshal(names["manifest.json"], &embedded); err != nil {
		t.Fatalf("embedded manifest.json is invalid: %v", err)
	}
	if embedded.Theme != "invoice" || len(embedded.Members) != 4 {
		t.Errorf("embedded manifest unexpected: theme=%q members=%d", embedded.Theme, len(embedded.Members))
	}
	// Landing URL yields an embedded QR SVG with the same module size as the
	// standalone QR endpoint would produce for a 25-module code.
	if !strings.HasPrefix(resp.QR, "<svg ") || !strings.HasSuffix(resp.QR, "</svg>") {
		t.Fatalf("qr_svg missing/malformed: %q", resp.QR[:minIntGen(60, len(resp.QR))])
	}
	// Audit row written.
	var audited int64
	if err := s.db.Model(&db.AuditLog{}).Where("action = ?", "generate_delivery_kit").Count(&audited).Error; err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if audited != 1 {
		t.Fatalf("generate_delivery_kit audit rows = %d, want 1", audited)
	}
}

func zipMemberNames(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func minIntGen(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestGenerateDeliveryKitRejections(t *testing.T) {
	s := mustTenantServer(t)
	seedMissingAPIAdmin(t, s)

	goodPayload := base64.StdEncoding.EncodeToString([]byte("payload"))
	bad := []string{
		// missing payload
		`{"title":"x","payload_b64":""}`,
		// invalid base64
		`{"title":"x","payload_b64":"@@@"}`,
		// unknown theme
		`{"title":"x","theme":"nope","payload_b64":"` + goodPayload + `"}`,
		// invalid landing URL scheme / host / length / whitespace
		`{"title":"x","payload_b64":"` + goodPayload + `","landing_url":"ftp://example.com/x"}`,
		`{"title":"x","payload_b64":"` + goodPayload + `","landing_url":"https://"}`,
		`{"title":"x","payload_b64":"` + goodPayload + `","landing_url":"https://example.com/a b"}`,
		`{"title":"x","payload_b64":"` + goodPayload + `","landing_url":"https://example.com/` + strings.Repeat("a", 300) + `"}`,
		// multi-line title
		`{"title":"line1\nline2","payload_b64":"` + goodPayload + `"}`,
		// not JSON at all
		`not json`,
	}
	for _, body := range bad {
		c, w := genJSONCtx(http.MethodPost, "/api/payloads/delivery-kit", body)
		s.handleGenerateDeliveryKit(c)
		if w.Code != http.StatusBadRequest {
			t.Errorf("delivery-kit body %q: status=%d, want 400; resp=%s", body, w.Code, w.Body.String())
		}
	}
	var audited int64
	if err := s.db.Model(&db.AuditLog{}).Where("action = ?", "generate_delivery_kit").Count(&audited).Error; err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if audited != 0 {
		t.Fatalf("rejected delivery-kit requests wrote %d audit rows, want 0", audited)
	}
}

func TestGenerateDeliveryKitWithoutLandingURL(t *testing.T) {
	s := mustTenantServer(t)
	seedMissingAPIAdmin(t, s)
	c, w := genJSONCtx(http.MethodPost, "/api/payloads/delivery-kit", deliveryKitBody(t, []byte("payload"), ""))
	s.handleGenerateDeliveryKit(c)
	if w.Code != http.StatusOK {
		t.Fatalf("delivery-kit without landing status=%d body=%s", w.Code, w.Body.String())
	}
	var resp deliveryKitResponse
	unmarshalData(t, w.Body.Bytes(), &resp)
	if resp.QR != "" {
		t.Errorf("qr_svg should be absent without a landing URL")
	}
	zipBytes, _ := base64.StdEncoding.DecodeString(resp.Data)
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "link/") {
			t.Errorf("no landing URL, but kit still contains %s", f.Name)
		}
	}
}

func TestPayloadQRHandlerJSONAndSVG(t *testing.T) {
	s := mustTenantServer(t)
	seedMissingAPIAdmin(t, s)

	const landing = "https://example.com/landing"
	c, w := genJSONCtx(http.MethodGet, "/api/payloads/qr?url="+landing, "")
	s.handlePayloadQR(c)
	if w.Code != http.StatusOK {
		t.Fatalf("qr json status=%d body=%s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("qr json content-type=%q", ct)
	}
	var q struct {
		URL     string `json:"url"`
		Size    int    `json:"size"`
		Modules int    `json:"modules"`
		Scale   int    `json:"scale"`
		Quiet   int    `json:"quiet"`
		SVG     string `json:"svg"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &q); err != nil {
		t.Fatalf("decode qr json: %v (%s)", err, w.Body.String())
	}
	if q.URL != landing || q.Size != 25 || q.Modules != 25 || q.Scale != payloadQRDefaultScale || q.Quiet != 4 {
		t.Fatalf("unexpected qr metadata: %+v", q)
	}
	if !strings.Contains(q.SVG, `width="264" height="264"`) {
		t.Errorf("default SVG dimensions wrong: %s", q.SVG[:minIntGen(120, len(q.SVG))])
	}

	// Raw SVG mode and custom scale.
	c, w = genJSONCtx(http.MethodGet, "/api/payloads/qr?url="+landing+"&format=svg&scale=2", "")
	s.handlePayloadQR(c)
	if w.Code != http.StatusOK {
		t.Fatalf("qr svg status=%d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
		t.Errorf("qr svg content-type=%q", ct)
	}
	svg := w.Body.String()
	if !strings.HasPrefix(svg, "<svg ") || !strings.Contains(svg, `width="66" height="66"`) {
		t.Errorf("svg output wrong for scale 2: %s", svg[:minIntGen(160, len(svg))])
	}

	// The delivery-kit QR must be byte-identical to the standalone endpoint.
	kc, kw := genJSONCtx(http.MethodPost, "/api/payloads/delivery-kit", deliveryKitBody(t, []byte("payload"), landing))
	s.handleGenerateDeliveryKit(kc)
	var kit deliveryKitResponse
	unmarshalData(t, kw.Body.Bytes(), &kit)
	if kit.QR != q.SVG {
		t.Errorf("delivery-kit qr_svg differs from standalone /api/payloads/qr output")
	}
}

func TestPayloadQRHandlerRejections(t *testing.T) {
	s := mustTenantServer(t)
	seedMissingAPIAdmin(t, s)
	for _, target := range []string{
		"/api/payloads/qr",
		"/api/payloads/qr?url=",
		"/api/payloads/qr?url=example.com/no-scheme",
		"/api/payloads/qr?url=javascript:alert(1)",
		"/api/payloads/qr?url=https://",
		"/api/payloads/qr?url=https://example.com/" + strings.Repeat("a", 280),
		"/api/payloads/qr?url=https://example.com/landing&format=png",
		"/api/payloads/qr?url=https://example.com/landing&scale=0",
		"/api/payloads/qr?url=https://example.com/landing&scale=65",
		"/api/payloads/qr?url=https://example.com/landing&scale=abc",
	} {
		c, w := genJSONCtx(http.MethodGet, target, "")
		s.handlePayloadQR(c)
		if w.Code != http.StatusBadRequest {
			t.Errorf("target %q: status=%d, want 400; body=%s", target, w.Code, w.Body.String())
		}
	}
}
