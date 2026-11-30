package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/r0si/sovereign/internal/config"
)

func TestRequireHotUpdateSnapshotFailsClosed(t *testing.T) {
	if err := (&Server{}).requireHotUpdateSnapshot(); err == nil {
		t.Fatal("a server without database rollback evidence allowed a hot update")
	}
	for _, driver := range []string{"postgres", "sqlite", ""} {
		cfg := &config.Config{}
		cfg.Database.Driver = driver
		if err := (&Server{cfg: cfg}).requireHotUpdateSnapshot(); err == nil {
			t.Fatalf("driver %q without a verified restore snapshot allowed a hot update", driver)
		}
	}
}

func TestUpdateReadyURLUsesLoopbackAndConfiguredScheme(t *testing.T) {
	for _, tc := range []struct {
		name string
		host string
		port int
		tls  bool
		want string
	}{
		{name: "wildcard tls", host: "0.0.0.0", port: 8000, tls: true, want: "https://127.0.0.1:8000/ready"},
		{name: "ipv6 wildcard", host: "::", port: 8443, tls: true, want: "https://127.0.0.1:8443/ready"},
		{name: "specific http", host: "127.0.0.2", port: 9000, want: "http://127.0.0.2:9000/ready"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Server.Host = tc.host
			cfg.Server.Port = tc.port
			cfg.Server.TLSEnabled = tc.tls
			if got := (&Server{cfg: cfg}).updateReadyURL(); got != tc.want {
				t.Fatalf("ready URL = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestDownloadUpdateFile covers the download step: a 200 writes the exact bytes
// and reaches 100% progress; a non-200 fails without leaving a file.
func TestDownloadUpdateFile(t *testing.T) {
	payload := []byte("fake-binary-content")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("Content-Length", "19")
			_, _ = w.Write(payload)
		default:
			http.Error(w, "nope", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	s := mustTenantServer(t)

	dest := filepath.Join(t.TempDir(), "beacon.new")
	if err := s.downloadUpdateFile(srv.URL+"/ok", dest, "9.9.9"); err != nil {
		t.Fatalf("download: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("downloaded %q, want %q", got, payload)
	}
	s.updateState.mu.RLock()
	stage, percent := s.updateState.Stage, s.updateState.Progress
	s.updateState.mu.RUnlock()
	if stage != updateStageDownloading || percent != 100 {
		t.Fatalf("progress = %s/%d, want downloading/100", stage, percent)
	}

	// A 404 fails and leaves nothing behind.
	missing := filepath.Join(t.TempDir(), "beacon.missing")
	if err := s.downloadUpdateFile(srv.URL+"/nope", missing, "9.9.9"); err == nil {
		t.Fatal("a 404 download succeeded")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("a failed download left a file behind: %v", err)
	}
}
