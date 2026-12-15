package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// TLSMode controls how the desktop proxy verifies a remote Teamserver's TLS certificate.
type TLSMode string

const (
	TLSModeSystem   TLSMode = "system"
	TLSModePin      TLSMode = "pin"
	TLSModeInsecure TLSMode = "insecure"
)

// CertInfo describes a remote Teamserver's leaf TLS certificate for TOFU display.
type CertInfo struct {
	Fingerprint string `json:"fingerprint"`
	Subject     string `json:"subject"`
	Issuer      string `json:"issuer"`
	NotBefore   string `json:"notBefore"`
	NotAfter    string `json:"notAfter"`
}

// CertSHA256Fingerprint formats the certificate's SHA-256 digest as colon-separated uppercase hex.
func CertSHA256Fingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	raw := strings.ToUpper(hex.EncodeToString(sum[:]))
	parts := make([]string, 0, len(sum))
	for i := 0; i < len(raw); i += 2 {
		parts = append(parts, raw[i:i+2])
	}
	return strings.Join(parts, ":")
}

// NormalizeFingerprint canonicalizes hex fingerprints (with or without colons/spaces).
func NormalizeFingerprint(fp string) string {
	cleaned := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(fp), ":", ""), " ", ""))
	if len(cleaned) != 64 {
		return strings.ToUpper(strings.TrimSpace(fp))
	}
	if _, err := hex.DecodeString(cleaned); err != nil {
		return strings.ToUpper(strings.TrimSpace(fp))
	}
	parts := make([]string, 0, 32)
	for i := 0; i < len(cleaned); i += 2 {
		parts = append(parts, cleaned[i:i+2])
	}
	return strings.Join(parts, ":")
}

// BuildTLSConfig constructs a tls.Config enforcing the requested verification mode.
func BuildTLSConfig(mode TLSMode, pinnedSHA256 string) (*tls.Config, error) {
	switch mode {
	case "", TLSModeSystem:
		return &tls.Config{
			MinVersion: tls.VersionTLS12,
		}, nil
	case TLSModeInsecure:
		return &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, //nolint:gosec // Explicit operator opt-in for lab environments.
		}, nil
	case TLSModePin:
		expected := NormalizeFingerprint(pinnedSHA256)
		if expected == "" {
			return nil, errors.New("tls pin mode requires a SHA-256 certificate fingerprint")
		}
		return &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, //nolint:gosec // Verified explicitly against pinned leaf SHA-256 below.
			VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
				if len(rawCerts) == 0 {
					return errors.New("tls server presented no certificate")
				}
				leaf, err := x509.ParseCertificate(rawCerts[0])
				if err != nil {
					return fmt.Errorf("parse server certificate: %w", err)
				}
				actual := CertSHA256Fingerprint(leaf)
				if actual != expected {
					return fmt.Errorf("tls certificate fingerprint mismatch: expected %s, got %s", expected, actual)
				}
				return nil
			},
		}, nil
	default:
		return nil, fmt.Errorf("unsupported tls mode: %q", mode)
	}
}

// ProbeServerCert connects to an https:// Teamserver and returns its leaf certificate metadata.
// For plain http:// URLs it returns (nil, nil).
func ProbeServerCert(ctx context.Context, rawURL string) (*CertInfo, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid server url: %w", err)
	}
	if u.Scheme == "http" {
		return nil, nil
	}
	if u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported url scheme %q (use http or https)", u.Scheme)
	}
	host := u.Host
	if _, _, splitErr := net.SplitHostPort(host); splitErr != nil {
		host = net.JoinHostPort(host, "443")
	}

	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 8 * time.Second},
		Config: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, //nolint:gosec // Intentional TOFU probe to inspect leaf certificate.
			ServerName:         u.Hostname(),
		},
	}
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, fmt.Errorf("tls probe failed: %w", err)
	}
	defer conn.Close()

	tlsConn, ok := conn.(*tls.Conn)
	if !ok {
		return nil, errors.New("unexpected non-TLS connection during probe")
	}
	state := tlsConn.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return nil, errors.New("server returned no peer certificates")
	}
	leaf := state.PeerCertificates[0]
	return &CertInfo{
		Fingerprint: CertSHA256Fingerprint(leaf),
		Subject:     leaf.Subject.String(),
		Issuer:      leaf.Issuer.String(),
		NotBefore:   leaf.NotBefore.UTC().Format(time.RFC3339),
		NotAfter:    leaf.NotAfter.UTC().Format(time.RFC3339),
	}, nil
}
