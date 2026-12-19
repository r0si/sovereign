package payload

// Delivery kit (P5 parity, §7.2): combine a payload, a themed decoy document,
// a shortcut, a talk-script template and a landing-page link into one zip.
// Everything is generated in memory; nothing is executed or persisted.
//
// Layout of the zip:
//
//	payload/<filename>          the payload bytes supplied by the operator
//	decoy/<decoy.html>          themed lure document (refers to the payload)
//	link/<name>.url             internet shortcut to the landing URL
//	talk-script.md              editable social-engineering talking points
//	manifest.json               SHA-256 + size per member (evidence)
//
// The kit does not invent campaign data: the theme/title/URL are the
// operator's inputs, and the talk script is a plain template with placeholders.

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DeliveryKitRequest is the validated input for BuildDeliveryKit.
type DeliveryKitRequest struct {
	Title        string `json:"title"`
	Theme        string `json:"theme"` // e.g. "invoice", "password-reset", "security-notice"
	PayloadName  string `json:"payload_name"`
	Payload      []byte `json:"-"`
	LandingURL   string `json:"landing_url"`
	ShortcutName string `json:"shortcut_name"`
	TalkScript   string `json:"talk_script"`
}

// DeliveryKitMember is one manifest row.
type DeliveryKitMember struct {
	Name   string `json:"name"`
	Size   int    `json:"size"`
	SHA256 string `json:"sha256"`
}

// DeliveryKit is the built kit.
type DeliveryKit struct {
	Zip        []byte              `json:"-"`
	Filename   string              `json:"filename"`
	Size       int                 `json:"size"`
	Members    []DeliveryKitMember `json:"members"`
	CreatedAt  string              `json:"created_at"`
	Theme      string              `json:"theme"`
	Title      string              `json:"title"`
	LandingURL string              `json:"landing_url"`
}

// deliveryKitThemes is the closed set of themed lure kinds. Unknown themes are
// refused instead of silently relabelled.
var deliveryKitThemes = map[string]bool{
	"invoice": true, "password-reset": true, "security-notice": true,
	"hr-notice": true, "it-maintenance": true, "shipping": true,
}

// sanitizeKitName reduces a name to a plain single-segment file name.
func sanitizeKitName(name, fallback string) string {
	n := strings.TrimSpace(name)
	if n == "" {
		return fallback
	}
	n = path.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"|?*`, r) {
			return -1
		}
		return r
	}, n)
	if n == "" || n == "." || n == ".." {
		return fallback
	}
	if len(n) > 96 {
		n = n[:96]
	}
	return n
}

// defaultTalkScript fills a plain talk-script template for the theme.
func defaultTalkScript(theme, title, landingURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 话术模板：%s\n\n", title)
	fmt.Fprintf(&b, "主题：%s\n沟通渠道：<填写 IM / 邮件 / 电话>\n\n", theme)
	b.WriteString("## 开场\n- “您好，这里是 IT 支持，关于")
	b.WriteString(title)
	b.WriteString(" 的通知需要您确认一下。”\n\n")
	b.WriteString("## 要点\n1. 说明通知来源与时限（<填写>）。\n2. 引导打开附件 / 落地页核对信息。\n3. 遇到疑问：请对方联系 <填写>。\n\n")
	if landingURL != "" {
		b.WriteString("## 落地页\n- " + landingURL + "\n")
	}
	return b.String()
}

// BuildDeliveryKit validates the request and builds the zip + manifest.
func BuildDeliveryKit(req DeliveryKitRequest) (DeliveryKit, error) {
	var kit DeliveryKit
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "通知"
	}
	if len(title) > 128 || strings.ContainsAny(title, "\x00\r\n") {
		return kit, fmt.Errorf("title must be single-line, at most 128 bytes")
	}
	theme := strings.ToLower(strings.TrimSpace(req.Theme))
	if theme == "" {
		theme = "security-notice"
	}
	if !deliveryKitThemes[theme] {
		return kit, fmt.Errorf("theme must be one of invoice, password-reset, security-notice, hr-notice, it-maintenance, shipping")
	}
	if len(req.Payload) == 0 {
		return kit, fmt.Errorf("payload bytes are required")
	}
	if len(req.Payload) > 64<<20 {
		return kit, fmt.Errorf("payload exceeds the 64 MiB limit")
	}
	payloadName := sanitizeKitName(req.PayloadName, "document.pdf.exe")
	landing := strings.TrimSpace(req.LandingURL)
	if landing != "" {
		if len(landing) > 2048 || strings.ContainsAny(landing, "\x00\r\n ") || !strings.Contains(landing, "://") {
			return kit, fmt.Errorf("landing_url must be a single-line absolute URL")
		}
	}
	shortcut := sanitizeKitName(req.ShortcutName, "Portal.url")
	if !strings.HasSuffix(strings.ToLower(shortcut), ".url") {
		shortcut += ".url"
	}
	decoy := "index.html"
	switch theme {
	case "invoice":
		decoy = "invoice-details.html"
	case "password-reset":
		decoy = "password-reset.html"
	case "hr-notice":
		decoy = "hr-notice.html"
	case "shipping":
		decoy = "shipping-status.html"
	case "it-maintenance":
		decoy = "maintenance-window.html"
	}
	talk := req.TalkScript
	if strings.TrimSpace(talk) == "" {
		talk = defaultTalkScript(theme, title, landing)
	}
	if len(talk) > 64<<10 {
		return kit, fmt.Errorf("talk_script exceeds 64 KiB")
	}

	esc := chmEscapeHTML
	var decoyHTML strings.Builder
	decoyHTML.WriteString("<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>")
	decoyHTML.WriteString(esc(title))
	decoyHTML.WriteString("</title></head><body><h1>")
	decoyHTML.WriteString(esc(title))
	decoyHTML.WriteString("</h1><p>请打开 ")
	decoyHTML.WriteString(esc(payloadName))
	decoyHTML.WriteString(" 查看详情。</p></body></html>")

	var urlShortcut []byte
	if landing != "" {
		built, err := BuildURLShortcut(landing)
		if err != nil {
			return kit, err
		}
		urlShortcut = built
	}

	// Assemble members (sorted by name for a deterministic archive).
	type member struct {
		name string
		data []byte
	}
	members := []member{
		{"payload/" + payloadName, req.Payload},
		{"decoy/" + decoy, []byte(decoyHTML.String())},
		{"talk-script.md", []byte(talk)},
	}
	if len(urlShortcut) > 0 {
		members = append(members, member{"link/" + shortcut, urlShortcut})
	}
	sort.Slice(members, func(i, j int) bool { return members[i].name < members[j].name })

	created := time.Now().UTC().Format(time.RFC3339)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	manifestMembers := make([]DeliveryKitMember, 0, len(members)+1)
	for _, m := range members {
		w, werr := zw.Create(m.name)
		if werr != nil {
			return kit, fmt.Errorf("zip member %s: %v", m.name, werr)
		}
		if _, werr = w.Write(m.data); werr != nil {
			return kit, fmt.Errorf("zip member %s: %v", m.name, werr)
		}
		sum := sha256.Sum256(m.data)
		manifestMembers = append(manifestMembers, DeliveryKitMember{Name: m.name, Size: len(m.data), SHA256: hex.EncodeToString(sum[:])})
	}
	manifest := struct {
		Title     string              `json:"title"`
		Theme     string              `json:"theme"`
		Landing   string              `json:"landing_url,omitempty"`
		CreatedAt string              `json:"created_at"`
		Members   []DeliveryKitMember `json:"members"`
	}{title, theme, landing, created, manifestMembers}
	manifestBytes, merr := json.MarshalIndent(manifest, "", "  ")
	if merr != nil {
		return kit, fmt.Errorf("manifest: %v", merr)
	}
	mw, werr := zw.Create("manifest.json")
	if werr != nil {
		return kit, werr
	}
	if _, werr = mw.Write(manifestBytes); werr != nil {
		return kit, werr
	}
	if werr = zw.Close(); werr != nil {
		return kit, fmt.Errorf("finalize zip: %v", werr)
	}
	manifestMembers = append(manifestMembers, DeliveryKitMember{Name: "manifest.json", Size: len(manifestBytes), SHA256: sha256Hex(manifestBytes)})
	kit = DeliveryKit{
		Zip: buf.Bytes(), Size: buf.Len(), Members: manifestMembers,
		CreatedAt: created, Theme: theme, Title: title, LandingURL: landing,
		Filename: "delivery-kit-" + sanitizeKitName(strings.ToLower(theme), "kit") + ".zip",
	}
	return kit, nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// DeliveryKitPayloadName returns the base name advertised for the payload.
func DeliveryKitPayloadName(req DeliveryKitRequest) string {
	return filepath.Base(sanitizeKitName(req.PayloadName, "document.pdf.exe"))
}
