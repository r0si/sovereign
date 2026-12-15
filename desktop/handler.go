package main

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// newAssetHandler handles requests that did not match a static file in the
// embedded frontend bundle: API/WebSocket/SSE requests are forwarded to the
// Teamserver proxy, while browser navigations fall back to index.html for SPA
// client-side routing (e.g. /connect?expired=1 or F5 reload on /agents/123).
func newAssetHandler(assets fs.FS, proxy http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isProxiedRequest(r) {
			proxy.ServeHTTP(w, r)
			return
		}
		if assets != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead) && !hasStaticAssetExt(r.URL.Path) {
			data, err := fs.ReadFile(assets, "index.html")
			if err == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				w.WriteHeader(http.StatusOK)
				if r.Method != http.MethodHead {
					_, _ = w.Write(data)
				}
				return
			}
		}
		http.NotFound(w, r)
	})
}

func isProxiedRequest(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return true
	}
	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "application/json") ||
		strings.Contains(accept, "text/event-stream") ||
		r.Header.Get("X-Requested-With") == "XMLHttpRequest" ||
		r.Header.Get("X-CSRF-Token") != "" {
		return true
	}
	p := r.URL.Path
	if strings.HasPrefix(p, "/api/") ||
		p == "/api" ||
		strings.HasPrefix(p, "/ws") ||
		p == "/health" ||
		p == "/ready" ||
		strings.HasPrefix(p, "/payloads/") ||
		strings.HasPrefix(p, "/screenshots/") {
		return true
	}
	// Dual-use paths serve SPA HTML on browser navigation (Accept: text/html)
	// and proxy to the Teamserver for programmatic/download requests.
	if strings.HasPrefix(p, "/agents/") ||
		strings.HasPrefix(p, "/tasks/") ||
		strings.HasPrefix(p, "/audit/") ||
		strings.HasPrefix(p, "/collab/") {
		return !strings.Contains(accept, "text/html")
	}
	return false
}

func hasStaticAssetExt(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".js", ".mjs", ".css", ".map",
		".png", ".jpg", ".jpeg", ".gif", ".svg", ".ico", ".webp",
		".woff", ".woff2", ".ttf", ".eot", ".wasm", ".json":
		return true
	default:
		return false
	}
}
