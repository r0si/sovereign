package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestAssetHandler_ClientFallbackAndProxyRouting(t *testing.T) {
	assets := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><title>Sovereign</title>")},
	}
	proxy := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(proxyTokenHeader) != "test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("X-Proxied", "1")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("proxied:" + r.URL.Path))
	})

	h := newAssetHandler(assets, proxy, "test-token")

	cases := []struct {
		name        string
		method      string
		target      string
		accept      string
		wantCode    int
		wantProxied bool
		wantHTML    bool
	}{
		{
			name:     "connect redirect serves client index",
			method:   http.MethodGet,
			target:   "/connect?expired=1",
			accept:   "text/html,application/xhtml+xml",
			wantCode: http.StatusOK,
			wantHTML: true,
		},
		{
			name:     "browser navigation to /agents/123 serves client index",
			method:   http.MethodGet,
			target:   "/agents/123",
			accept:   "text/html,application/xhtml+xml",
			wantCode: http.StatusOK,
			wantHTML: true,
		},
		{
			name:        "API fetch to /agents/123 proxies to Teamserver",
			method:      http.MethodGet,
			target:      "/agents/123",
			accept:      "application/json",
			wantCode:    http.StatusOK,
			wantProxied: true,
		},
		{
			name:        "GET /api/agents proxies to Teamserver",
			method:      http.MethodGet,
			target:      "/api/agents",
			accept:      "*/*",
			wantCode:    http.StatusOK,
			wantProxied: true,
		},
		{
			name:        "POST /api/login proxies to Teamserver",
			method:      http.MethodPost,
			target:      "/api/login",
			wantCode:    http.StatusOK,
			wantProxied: true,
		},
		{
			name:     "missing JS asset returns 404 instead of index.html",
			method:   http.MethodGet,
			target:   "/assets/missing.js",
			accept:   "*/*",
			wantCode: http.StatusNotFound,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.target, nil)
			if tc.accept != "" {
				req.Header.Set("Accept", tc.accept)
			}
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)

			if rr.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body=%q)", rr.Code, tc.wantCode, rr.Body.String())
			}
			gotProxied := rr.Header().Get("X-Proxied") == "1"
			if gotProxied != tc.wantProxied {
				t.Fatalf("proxied = %v, want %v", gotProxied, tc.wantProxied)
			}
			if tc.wantHTML && !strings.Contains(rr.Body.String(), "<title>Sovereign</title>") {
				t.Fatalf("expected client index.html, got %q", rr.Body.String())
			}
			if tc.wantHTML && (!strings.Contains(rr.Body.String(), `src="/wails/runtime.js"`) ||
				!strings.Contains(rr.Body.String(), `src="/wails/ipc.js"`)) {
				t.Fatalf("client fallback lost the Wails runtime injection: %q", rr.Body.String())
			}
		})
	}
}

func TestAssetHandler_InjectsRuntimeOnlyOnce(t *testing.T) {
	assets := fstest.MapFS{
		"index.html": {Data: []byte(`<!doctype html><head><script src="/wails/runtime.js"></script></head><body></body>`)},
	}
	h := newAssetHandler(assets, http.NotFoundHandler(), "cap")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/connect", nil))
	if strings.Count(rr.Body.String(), "/wails/runtime.js") != 1 {
		t.Fatalf("runtime script injected twice: %q", rr.Body.String())
	}
}

func TestAssetHandler_PassesCapabilityToProxy(t *testing.T) {
	assets := fstest.MapFS{
		"index.html": {Data: []byte(`<!doctype html><head></head><body></body>`)},
	}
	var got string
	proxy := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get(proxyTokenHeader)
		w.WriteHeader(http.StatusOK)
	})
	h := newAssetHandler(assets, proxy, "capability")
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/login", nil))
	if got != "capability" {
		t.Fatalf("proxied request token = %q, want capability", got)
	}
}
