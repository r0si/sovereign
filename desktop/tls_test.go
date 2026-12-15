package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProbeServerCertAndBuildTLSConfig_PinMatch(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	info, err := ProbeServerCert(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("ProbeServerCert failed: %v", err)
	}
	if info == nil || info.Fingerprint == "" {
		t.Fatalf("expected non-empty CertInfo, got %#v", info)
	}

	tlsCfg, err := BuildTLSConfig(TLSModePin, info.Fingerprint)
	if err != nil {
		t.Fatalf("BuildTLSConfig failed: %v", err)
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: tlsCfg}}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("GET with matching pin failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestBuildTLSConfig_PinMismatchRejected(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	wrongPin := strings.Repeat("00:", 31) + "00"
	tlsCfg, err := BuildTLSConfig(TLSModePin, wrongPin)
	if err != nil {
		t.Fatalf("BuildTLSConfig failed: %v", err)
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: tlsCfg}}
	resp, err := client.Get(srv.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("expected TLS handshake failure on fingerprint mismatch, got nil error")
	}
	if !strings.Contains(err.Error(), "fingerprint mismatch") {
		t.Fatalf("expected fingerprint mismatch error, got: %v", err)
	}
}

func TestProbeServerCert_PlainHTTP(t *testing.T) {
	info, err := ProbeServerCert(context.Background(), "http://127.0.0.1:8000")
	if err != nil {
		t.Fatalf("unexpected error for http://: %v", err)
	}
	if info != nil {
		t.Fatalf("expected nil CertInfo for plain http, got %#v", info)
	}
}
