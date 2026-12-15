//go:build windows

package main

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

func main() {
	cfgDir, err := DefaultConfigDir()
	if err != nil {
		slog.Error("failed to resolve config directory", "err", err)
		os.Exit(1)
	}

	profiles, err := NewProfileStore(filepath.Join(cfgDir, "profiles.json"), nil)
	if err != nil {
		slog.Error("failed to initialize profile store", "err", err)
		os.Exit(1)
	}

	proxy := NewProxy()

	// Dedicated loopback listener so WebSocket Upgrade (/ws) works natively
	// alongside Wails AssetServer (WebView2's virtual host intercepts HTTP
	// resources but does not upgrade WebSocket connections).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		slog.Error("failed to bind loopback proxy listener", "err", err)
		os.Exit(1)
	}
	proxyBaseURL := fmt.Sprintf("http://%s", ln.Addr().String())
	go func() {
		srv := &http.Server{Handler: proxy}
		if serveErr := srv.Serve(ln); serveErr != nil && serveErr != http.ErrServerClosed {
			slog.Warn("loopback proxy stopped", "err", serveErr)
		}
	}()

	app := NewApp(proxy, proxyBaseURL, profiles, filepath.Join(cfgDir, "prefs.json"))

	err = wails.Run(&options.App{
		Title:     "Sovereign",
		Width:     1440,
		Height:    900,
		MinWidth:  1024,
		MinHeight: 680,
		AssetServer: &assetserver.Options{
			Assets: frontendAssets(),
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if isProxiedRequest(r) {
					proxy.ServeHTTP(w, r)
					return
				}
				http.NotFound(w, r)
			}),
		},
		BackgroundColour: &options.RGBA{R: 15, G: 18, B: 24, A: 1},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		OnBeforeClose:    app.beforeClose,
		Bind:             []interface{}{app},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.Dark,
		},
	})
	if err != nil {
		slog.Error("wails desktop exited with error", "err", err)
		os.Exit(1)
	}
}

func isProxiedRequest(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return true
	}
	if strings.Contains(r.Header.Get("Accept"), "application/json") ||
		r.Header.Get("X-Requested-With") == "XMLHttpRequest" ||
		r.Header.Get("X-CSRF-Token") != "" {
		return true
	}
	p := r.URL.Path
	return strings.HasPrefix(p, "/api/") ||
		p == "/api" ||
		strings.HasPrefix(p, "/ws") ||
		p == "/health" ||
		p == "/ready" ||
		strings.HasPrefix(p, "/payloads/") ||
		strings.HasPrefix(p, "/screenshots/") ||
		strings.HasPrefix(p, "/agents/") ||
		strings.HasPrefix(p, "/tasks/") ||
		strings.HasPrefix(p, "/audit/") ||
		strings.HasPrefix(p, "/collab/")
}
