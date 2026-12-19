package payload

// Tests for the themed delivery kit (P5 §7.2): the zip layout, manifest
// SHA-256 rows, shortcut content, decoy HTML escaping, talk-script template
// and the rejection paths. CI runs these; the local workstation only vets them.

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func readKitZip(t *testing.T, raw []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("kit zip unreadable: %v", err)
	}
	out := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, oerr := f.Open()
		if oerr != nil {
			t.Fatalf("open %s: %v", f.Name, oerr)
		}
		var buf bytes.Buffer
		if _, cerr := buf.ReadFrom(rc); cerr != nil {
			t.Fatalf("read %s: %v", f.Name, cerr)
		}
		_ = rc.Close()
		out[f.Name] = buf.Bytes()
	}
	return out
}

func TestBuildDeliveryKitDefaultInvoiceTheme(t *testing.T) {
	payloadBytes := []byte("MZ-synthetic-payload")
	kit, err := BuildDeliveryKit(DeliveryKitRequest{
		Title:       "Q3 发票确认",
		Theme:       "invoice",
		PayloadName: "invoice-q3.pdf.exe",
		Payload:     payloadBytes,
		LandingURL:  "https://example.com/landing",
	})
	if err != nil {
		t.Fatalf("BuildDeliveryKit: %v", err)
	}
	if kit.Filename != "delivery-kit-invoice.zip" || kit.Theme != "invoice" || kit.Title != "Q3 发票确认" {
		t.Fatalf("kit metadata = %+v", kit)
	}
	if kit.Size != len(kit.Zip) || kit.Size == 0 {
		t.Fatalf("kit size = %d, zip = %d", kit.Size, len(kit.Zip))
	}
	files := readKitZip(t, kit.Zip)
	wantNames := []string{
		"payload/invoice-q3.pdf.exe", "decoy/invoice-details.html",
		"link/Portal.url", "talk-script.md", "manifest.json",
	}
	for _, n := range wantNames {
		if _, ok := files[n]; !ok {
			t.Errorf("kit zip missing %q (has %v)", n, kitMemberNames(files))
		}
	}
	if len(files) != len(wantNames) {
		t.Errorf("kit zip has %d members, want %d", len(files), len(wantNames))
	}
	if !bytes.Equal(files["payload/invoice-q3.pdf.exe"], payloadBytes) {
		t.Errorf("payload member altered")
	}
	shortcut := string(files["link/Portal.url"])
	if !strings.Contains(shortcut, "[InternetShortcut]") || !strings.Contains(shortcut, "URL=https://example.com/landing") {
		t.Errorf("shortcut unexpected: %q", shortcut)
	}
	decoy := string(files["decoy/invoice-details.html"])
	if !strings.Contains(decoy, "<title>Q3 发票确认</title>") || !strings.Contains(decoy, "invoice-q3.pdf.exe") {
		t.Errorf("decoy html unexpected: %q", decoy)
	}
	talk := string(files["talk-script.md"])
	if !strings.Contains(talk, "话术模板") || !strings.Contains(talk, "https://example.com/landing") || !strings.Contains(talk, "invoice") {
		t.Errorf("default talk script incomplete: %q", talk)
	}
	// Manifest inside the zip lists the four data members with matching SHA-256.
	var manifest struct {
		Title     string              `json:"title"`
		Theme     string              `json:"theme"`
		Landing   string              `json:"landing_url"`
		CreatedAt string              `json:"created_at"`
		Members   []DeliveryKitMember `json:"members"`
	}
	if err := json.Unmarshal(files["manifest.json"], &manifest); err != nil {
		t.Fatalf("manifest.json invalid: %v", err)
	}
	if manifest.Theme != "invoice" || manifest.Landing != "https://example.com/landing" || manifest.Title != "Q3 发票确认" {
		t.Errorf("manifest header = %+v", manifest)
	}
	if len(manifest.Members) != 4 {
		t.Fatalf("manifest lists %d members, want 4 data members", len(manifest.Members))
	}
	for _, m := range manifest.Members {
		data, ok := files[m.Name]
		if !ok {
			t.Errorf("manifest names %q which is not in the zip", m.Name)
			continue
		}
		sum := sha256.Sum256(data)
		if m.SHA256 != hex.EncodeToString(sum[:]) {
			t.Errorf("manifest sha mismatch for %s", m.Name)
		}
		if m.Size != len(data) {
			t.Errorf("manifest size mismatch for %s: %d vs %d", m.Name, m.Size, len(data))
		}
	}
	// The returned Members include manifest.json itself.
	if len(kit.Members) != 5 {
		t.Fatalf("kit.Members = %d rows, want 5 (4 data + manifest.json)", len(kit.Members))
	}
	foundManifest := false
	for _, m := range kit.Members {
		if m.Name == "manifest.json" {
			foundManifest = true
			sum := sha256.Sum256(files["manifest.json"])
			if m.SHA256 != hex.EncodeToString(sum[:]) || m.Size != len(files["manifest.json"]) {
				t.Errorf("manifest.json row does not describe the embedded manifest: %+v", m)
			}
		}
	}
	if !foundManifest {
		t.Error("kit.Members missing the manifest.json row")
	}
}

func kitMemberNames(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestBuildDeliveryKitThemes(t *testing.T) {
	themes := map[string]string{
		"invoice":         "decoy/invoice-details.html",
		"password-reset":  "decoy/password-reset.html",
		"security-notice": "decoy/index.html",
		"hr-notice":       "decoy/hr-notice.html",
		"it-maintenance":  "decoy/maintenance-window.html",
		"shipping":        "decoy/shipping-status.html",
	}
	for theme, decoy := range themes {
		kit, err := BuildDeliveryKit(DeliveryKitRequest{Title: "T", Theme: theme, Payload: []byte("x"), LandingURL: "https://example.com/"})
		if err != nil {
			t.Fatalf("theme %q: %v", theme, err)
		}
		files := readKitZip(t, kit.Zip)
		if _, ok := files[decoy]; !ok {
			t.Errorf("theme %q: missing decoy %q", theme, decoy)
		}
		if kit.Filename != "delivery-kit-"+theme+".zip" {
			t.Errorf("theme %q: filename = %q", theme, kit.Filename)
		}
	}
	// Empty theme defaults to security-notice; casing is normalised.
	kit, err := BuildDeliveryKit(DeliveryKitRequest{Title: "T", Theme: "  INVOICE ", Payload: []byte("x")})
	if err != nil || kit.Theme != "invoice" {
		t.Fatalf("normalised theme = %q, err=%v", kit.Theme, err)
	}
	kit, err = BuildDeliveryKit(DeliveryKitRequest{Title: "T", Payload: []byte("x")})
	if err != nil || kit.Theme != "security-notice" {
		t.Fatalf("default theme = %q, err=%v", kit.Theme, err)
	}
}

func TestBuildDeliveryKitSanitizesNames(t *testing.T) {
	kit, err := BuildDeliveryKit(DeliveryKitRequest{
		Title:        "T",
		Theme:        "shipping",
		PayloadName:  `..\..\evil/q4:report*?.exe`,
		ShortcutName: `my link`,
		Payload:      []byte("x"),
		LandingURL:   "https://example.com/x",
	})
	if err != nil {
		t.Fatalf("BuildDeliveryKit: %v", err)
	}
	for name := range readKitZip(t, kit.Zip) {
		if strings.Contains(name, "..") || strings.ContainsAny(name, `\:*?"<>|`) {
			t.Errorf("unsafe zip member name %q", name)
		}
	}
	files := readKitZip(t, kit.Zip)
	if _, ok := files["payload/q4report.exe"]; !ok {
		t.Errorf("sanitized payload name not as expected; members=%v", kitMemberNames(files))
	}
	if _, ok := files["link/my link.url"]; !ok {
		t.Errorf("shortcut should gain .url suffix; members=%v", kitMemberNames(files))
	}
}

func TestBuildDeliveryKitWithoutLandingURL(t *testing.T) {
	kit, err := BuildDeliveryKit(DeliveryKitRequest{Title: "T", Theme: "invoice", Payload: []byte("x")})
	if err != nil {
		t.Fatalf("BuildDeliveryKit: %v", err)
	}
	files := readKitZip(t, kit.Zip)
	for n := range files {
		if strings.HasPrefix(n, "link/") {
			t.Errorf("no landing URL, yet zip has %q", n)
		}
	}
}

func TestBuildDeliveryKitCustomTalkScript(t *testing.T) {
	script := "# custom script\n- step 1\n"
	kit, err := BuildDeliveryKit(DeliveryKitRequest{Title: "T", Theme: "invoice", Payload: []byte("x"), TalkScript: script})
	if err != nil {
		t.Fatalf("BuildDeliveryKit: %v", err)
	}
	if got := string(readKitZip(t, kit.Zip)["talk-script.md"]); got != script {
		t.Errorf("custom talk script was not preserved: %q", got)
	}
}

func TestBuildDeliveryKitRejections(t *testing.T) {
	valid := DeliveryKitRequest{Title: "T", Theme: "invoice", Payload: []byte("x"), LandingURL: "https://example.com/x"}
	cases := []struct {
		name string
		mod  func(*DeliveryKitRequest)
	}{
		{"unknown theme", func(r *DeliveryKitRequest) { r.Theme = "free-money" }},
		{"empty payload", func(r *DeliveryKitRequest) { r.Payload = nil }},
		{"multi-line title", func(r *DeliveryKitRequest) { r.Title = "line1\nline2" }},
		{"overlong title", func(r *DeliveryKitRequest) { r.Title = strings.Repeat("标", 60) }},
		{"relative landing URL", func(r *DeliveryKitRequest) { r.LandingURL = "example.com/x" }},
		{"space in landing URL", func(r *DeliveryKitRequest) { r.LandingURL = "https://example.com/a b" }},
		{"newline in landing URL", func(r *DeliveryKitRequest) { r.LandingURL = "https://example.com/a\r\nIconFile=x" }},
		{"overlong talk script", func(r *DeliveryKitRequest) { r.TalkScript = strings.Repeat("x", 64<<10+1) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := valid
			req.Payload = []byte("x")
			tc.mod(&req)
			if _, err := BuildDeliveryKit(req); err == nil {
				t.Fatalf("BuildDeliveryKit accepted %s", tc.name)
			}
		})
	}
}

func TestDeliveryKitPayloadName(t *testing.T) {
	if got := DeliveryKitPayloadName(DeliveryKitRequest{PayloadName: `C:\tmp\a\report.pdf.exe`}); got != "report.pdf.exe" {
		t.Errorf("DeliveryKitPayloadName = %q", got)
	}
	if got := DeliveryKitPayloadName(DeliveryKitRequest{}); got != "document.pdf.exe" {
		t.Errorf("default DeliveryKitPayloadName = %q", got)
	}
}
