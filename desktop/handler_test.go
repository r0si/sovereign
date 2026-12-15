package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestAssetHandler_SPAFallbackAndProxyRouting(t *testing.T) {
	assets := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><title>Sovereign</title>")},
	}
	proxy := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Proxied", "1")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("proxied:" + r.URL.Path))
	})

	h := newAssetHandler(assets, proxy)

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
			name:     "connect redirect serves SPA index",
			method:   http.MethodGet,
			target:   "/connect?expired=1",
			accept:   "text/html,application/xhtml+xml",
			wantCode: http.StatusOK,
			wantHTML: true,
		},
		{
			name:     "browser navigation to dual-use /agents/123 serves SPA index",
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
			name:        "POST /login proxies to Teamserver",
			method:      http.MethodPost,
			target:      "/login",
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
				t.Fatalf("expected SPA index.html, got %q", rr.Body.String())
			}
		})
	}
}
