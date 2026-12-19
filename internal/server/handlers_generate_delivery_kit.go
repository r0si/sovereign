package server

// P4/P5 delivery generation: the themed delivery-kit zip (payload + decoy HTML
// + .url shortcut + talk script + manifest + landing QR SVG) and the landing
// URL QR code endpoint. Both are pure in-memory builders: nothing is written to
// disk or queued to an agent.

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/r0si/zshell/internal/payload"
)

// payloadQRDefaultScale is the px/module scale used when the caller does not
// pass ?scale=. The encoder accepts 1..64.
const payloadQRDefaultScale = 8

// deliveryKitBodyLimit bounds the JSON request for the delivery kit: the
// payload is base64 inside JSON, so allow generous headroom over the 64 MiB
// raw payload cap.
const deliveryKitBodyLimit = 100 << 20

// handleGenerateDeliveryKit builds a themed delivery kit zip from operator-
// supplied payload bytes and returns it base64-encoded together with the
// manifest rows and an embedded QR SVG of the landing URL. It is mounted in
// the agents:write group and emits an audit record.
func (s *Server) handleGenerateDeliveryKit(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, deliveryKitBodyLimit)
	var req struct {
		Title        string `json:"title"`
		Theme        string `json:"theme"`
		PayloadName  string `json:"payload_name"`
		PayloadB64   string `json:"payload_b64"`
		LandingURL   string `json:"landing_url"`
		ShortcutName string `json:"shortcut_name"`
		TalkScript   string `json:"talk_script"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		if strings.Contains(err.Error(), "request body too large") {
			respondError(c, http.StatusRequestEntityTooLarge, "delivery kit request exceeds the 100 MiB limit")
			return
		}
		respondError(c, http.StatusBadRequest, "invalid request")
		return
	}
	raw, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(req.PayloadB64))
	if derr != nil || len(raw) == 0 {
		respondError(c, http.StatusBadRequest, "payload_b64 must be base64 of the payload bytes")
		return
	}
	if len(raw) > 64<<20 {
		respondError(c, http.StatusRequestEntityTooLarge, "payload exceeds the 64 MiB limit")
		return
	}
	// The landing URL is echoed to the operator and embedded in a QR code; a
	// relative or non-http(s) string would produce a code that cannot be
	// scanned. Validate before the builder runs so the refusal is precise.
	landing := strings.TrimSpace(req.LandingURL)
	if landing != "" {
		if qrURLErr := validateLandingURL(landing); qrURLErr != nil {
			respondError(c, http.StatusBadRequest, qrURLErr.Error())
			return
		}
	}
	kit, kerr := payload.BuildDeliveryKit(payload.DeliveryKitRequest{
		Title:        req.Title,
		Theme:        req.Theme,
		PayloadName:  req.PayloadName,
		Payload:      raw,
		LandingURL:   landing,
		ShortcutName: req.ShortcutName,
		TalkScript:   req.TalkScript,
	})
	if kerr != nil {
		respondError(c, http.StatusBadRequest, kerr.Error())
		return
	}
	qrSVG := ""
	if kit.LandingURL != "" && len(kit.LandingURL) <= 271 {
		if svg, qerr := payload.QRForURL(kit.LandingURL); qerr == nil {
			qrSVG = svg
		}
	}
	s.LogAuditRecord(c, "generate_delivery_kit", "generate", "", "delivery-kit "+kit.Filename+" theme="+kit.Theme+" members="+strconv.Itoa(len(kit.Members)), true, nil)
	respond(c, gin.H{
		"filename":    kit.Filename,
		"data":        base64.StdEncoding.EncodeToString(kit.Zip),
		"size":        kit.Size,
		"theme":       kit.Theme,
		"title":       kit.Title,
		"landing_url": kit.LandingURL,
		"members":     kit.Members,
		"created_at":  kit.CreatedAt,
		"qr_svg":      qrSVG,
	})
}

// handlePayloadQR returns a QR code for an operator landing URL. Default is a
// JSON envelope {url,size,modules,scale,quiet,svg}; ?format=svg returns the
// bare SVG document (image/svg+xml) for direct embedding in <img> tags.
func (s *Server) handlePayloadQR(c *gin.Context) {
	raw := strings.TrimSpace(c.Query("url"))
	if raw == "" {
		respondError(c, http.StatusBadRequest, "url is required")
		return
	}
	if err := validateLandingURL(raw); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	scale := payloadQRDefaultScale
	if text := strings.TrimSpace(c.Query("scale")); text != "" {
		n, perr := strconv.Atoi(text)
		if perr != nil || n < 1 || n > 64 {
			respondError(c, http.StatusBadRequest, "scale must be an integer between 1 and 64")
			return
		}
		scale = n
	}
	matrix, err := payload.EncodeQRMatrix(raw)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	svg := payload.RenderQRSVG(matrix, scale, 4)
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "json")))
	if format == "svg" {
		c.Data(http.StatusOK, "image/svg+xml; charset=utf-8", []byte(svg))
		return
	}
	if format != "" && format != "json" {
		respondError(c, http.StatusBadRequest, "format must be json or svg")
		return
	}
	body, merr := json.Marshal(gin.H{
		"url":     raw,
		"size":    len(matrix),
		"modules": len(matrix),
		"scale":   scale,
		"quiet":   4,
		"svg":     svg,
	})
	if merr != nil {
		respondError(c, http.StatusInternalServerError, "qr serialization failed")
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
}

// validateLandingURL accepts an absolute http(s) URL that fits the QR
// encoder's byte-mode limit (271 bytes at EC level L, versions 1..10) and has
// no whitespace or control characters. The URL is neither shortened nor
// rewritten.
func validateLandingURL(raw string) error {
	if len(raw) > 271 {
		return errLandingURLTooLong
	}
	if strings.ContainsAny(raw, "\x00\r\n\t ") {
		return errLandingURLWhitespace
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errLandingURLInvalid
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errLandingURLScheme
	}
	if u.Host == "" {
		return errLandingURLHost
	}
	return nil
}

type landingURLError string

func (e landingURLError) Error() string { return string(e) }

const (
	errLandingURLTooLong    = landingURLError("url exceeds the 271-byte QR limit")
	errLandingURLWhitespace = landingURLError("url must be a single line without whitespace")
	errLandingURLInvalid    = landingURLError("url is not a valid absolute URL")
	errLandingURLScheme     = landingURLError("url scheme must be http or https")
	errLandingURLHost       = landingURLError("url host is required")
)
