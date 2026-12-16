//go:build windows

package main

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

func main() {
	hideAttachedConsole()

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

	// Single-exe architecture: the teamserver runs in this process and the
	// operator console is loopback-only with no account or password.
	consoleURL, stopTeamserver, err := startEmbeddedTeamserver(cfgDir)
	if err != nil {
		slog.Error("failed to start embedded teamserver", "err", err)
		os.Exit(1)
	}
	defer stopTeamserver()
	tlsCfg, err := BuildTLSConfig(TLSModeInsecure, "")
	if err != nil {
		slog.Error("failed to build loopback TLS config", "err", err)
		os.Exit(1)
	}
	if err := proxy.SetTarget(consoleURL, tlsCfg); err != nil {
		slog.Error("failed to point desktop proxy at embedded teamserver", "err", err)
		os.Exit(1)
	}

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

	assets := frontendAssets()

	err = wails.Run(&options.App{
		Title:     "Sovereign",
		Width:     1440,
		Height:    900,
		MinWidth:  1024,
		MinHeight: 680,
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: newAssetHandler(assets, proxy, proxy.Token()),
		},
		BackgroundColour: &options.RGBA{R: 243, G: 243, B: 243, A: 1},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		OnBeforeClose:    app.beforeClose,
		Bind:             []interface{}{app},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.SystemDefault,
		},
	})
	if err != nil {
		slog.Error("wails desktop exited with error", "err", err)
		stopTeamserver()
		os.Exit(1)
	}
	stopTeamserver()
}
