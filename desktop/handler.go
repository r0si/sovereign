package main

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

const wailsRuntimeScripts = `<script src="/wails/runtime.js"></script>` +
	`<script src="/wails/ipc.js"></script>`

// newAssetHandler handles requests that did not match a static file in the
// embedded frontend bundle: API/WebSocket/SSE requests are forwarded to the
// Teamserver proxy, while navigation requests fall back to index.html for client-side
// client-side routing (e.g. /connect?expired=1 or F5 reload on /agents/123).
func newAssetHandler(assets fs.FS, proxy http.Handler, proxyToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isProxiedRequest(r) {
			if proxyToken != "" {
				r.Header.Set(proxyTokenHeader, proxyToken)
			}
			proxy.ServeHTTP(w, r)
			return
		}
		if assets != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead) && !hasStaticAssetExt(r.URL.Path) {
			data, err := fs.ReadFile(assets, "index.html")
			if err == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				// Wails only injects its runtime for paths ending in "/" or
				// "/index.html". A deep client route such as /connect is served
				// here, so add the runtime scripts explicitly or window.go
				// never exists after a page refresh. For Wails-matched paths,
				// leave injection to Wails to avoid duplicate script tags.
				if !wailsInjectsRuntime(r.URL.Path) {
					data = injectWailsRuntime(data)
				}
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

func injectWailsRuntime(html []byte) []byte {
	s := string(html)
	if strings.Contains(s, "/wails/runtime.js") {
		return html
	}
	if i := strings.Index(strings.ToLower(s), "</head>"); i >= 0 {
		return []byte(s[:i] + wailsRuntimeScripts + s[i:])
	}
	return []byte(wailsRuntimeScripts + s)
}

// wailsInjectsRuntime mirrors wails' AssetServer.isRuntimeInjectionMatch.
func wailsInjectsRuntime(p string) bool {
	return p == "" || strings.HasSuffix(p, "/") || strings.HasSuffix(p, "/index.html")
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
	// Console pages whose paths also serve API data stay in the embedded app;
	// programmatic/download requests are proxied to the Teamserver.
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
