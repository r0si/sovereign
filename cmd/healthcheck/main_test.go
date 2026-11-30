package main

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func probeHTTPClient() *http.Client {
	return &http.Client{Timeout: 2 * time.Second}
}

func configureProbe(t *testing.T, server *httptest.Server) {
	t.Helper()
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, port, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FORGEC2_HOST", parsed.Hostname())
	t.Setenv("FORGEC2_PORT", port)
}

func TestRunUsesReadyOverHTTPS(t *testing.T) {
	var paths []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	}))
	defer server.Close()
	configureProbe(t, server)

	httpsClient := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // httptest certificate
	}
	if got := run(httpsClient, probeHTTPClient()); got != 0 {
		t.Fatalf("run() = %d, want 0", got)
	}
	if len(paths) != 1 || paths[0] != "/ready" {
		t.Fatalf("probed paths = %v, want only /ready", paths)
	}
}

func TestRunRejectsHealthyLivenessWhenReadyFails(t *testing.T) {
	var paths []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/health":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		case "/ready":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"status":"not ready"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	configureProbe(t, server)

	httpsClient := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // httptest certificate
	}
	if got := run(httpsClient, probeHTTPClient()); got == 0 {
		t.Fatal("run() = 0 while /ready returned 503")
	}
	if len(paths) != 1 || paths[0] != "/ready" {
		t.Fatalf("probed paths = %v, want only /ready", paths)
	}
}

func TestRunFallsBackToHTTPOnlyAfterTLSConnectionFailure(t *testing.T) {
	var httpRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpRequests.Add(1)
		if r.URL.Path != "/ready" {
			t.Errorf("path = %q, want /ready", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	configureProbe(t, server)

	if got := run(probeHTTPClient(), probeHTTPClient()); got != 0 {
		t.Fatalf("run() = %d, want 0", got)
	}
	if got := httpRequests.Load(); got != 1 {
		t.Fatalf("HTTP requests = %d, want 1", got)
	}
}

func TestEndpointFormatsIPv6AndDefaults(t *testing.T) {
	t.Setenv("FORGEC2_HOST", "::")
	t.Setenv("FORGEC2_PORT", "")
	if got, want := endpoint("https"), "https://localhost:8000/ready"; got != want {
		t.Fatalf("endpoint() = %q, want %q", got, want)
	}
	t.Setenv("FORGEC2_HOST", "2001:db8::1")
	t.Setenv("FORGEC2_PORT", strconv.Itoa(8443))
	if got, want := endpoint("https"), "https://[2001:db8::1]:8443/ready"; got != want {
		t.Fatalf("endpoint() = %q, want %q", got, want)
	}
}
