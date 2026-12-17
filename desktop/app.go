//go:build windows

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// DefaultConfigDir returns %AppData%\Sovereign on Windows.
func DefaultConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Sovereign"), nil
}

// DesktopPrefs stores user-configurable desktop behavior in %AppData%\Sovereign\prefs.json.
type DesktopPrefs struct {
	MinimizeToTray    bool `json:"minimizeToTray"`
	NotifyOnNewBeacon bool `json:"notifyOnNewBeacon"`
}

// ConnectionState describes the local embedded Teamserver connection and WS proxy URL.
type ConnectionState struct {
	Connected    bool   `json:"connected"`
	ProfileID    string `json:"profileId"`
	ProfileName  string `json:"profileName"`
	ServerURL    string `json:"serverUrl"`
	TLSMode      string `json:"tlsMode"`
	ProxyBaseURL string `json:"proxyBaseUrl"`
	ProxyToken   string `json:"proxyToken,omitempty"`
}

// App exposes Go Bindings to the React frontend via Wails v2.
type App struct {
	ctx          context.Context
	proxy        *Proxy
	proxyBaseURL string
	prefsPath    string
	tray         *WindowsTray

	mu          sync.RWMutex
	active      ConnectionState
	prefs       DesktopPrefs
	quitting    bool
	windowShown bool
}

func NewApp(proxy *Proxy, proxyBaseURL string, prefsPath string) *App {
	app := &App{
		proxy:        proxy,
		proxyBaseURL: proxyBaseURL,
		prefsPath:    prefsPath,
		windowShown:  true,
		prefs: DesktopPrefs{
			MinimizeToTray:    false,
			NotifyOnNewBeacon: true,
		},
		active: ConnectionState{
			Connected:    true,
			ProfileName:  "Local Teamserver",
			ProxyBaseURL: proxyBaseURL,
			ProxyToken:   proxy.Token(),
		},
	}
	app.loadPrefs()
	return app
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.tray = StartWindowsTray(
		"Sovereign Desktop",
		func() { a.toggleWindow() },
		func() { a.requestQuit() },
	)
}

func (a *App) shutdown(_ context.Context) {
	a.proxy.ClearTarget()
	if a.tray != nil {
		a.tray.Close()
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	a.mu.RLock()
	quitting := a.quitting
	minToTray := a.prefs.MinimizeToTray
	a.mu.RUnlock()

	if !quitting && minToTray {
		a.mu.Lock()
		a.windowShown = false
		a.mu.Unlock()
		wailsRuntime.WindowHide(ctx)
		return true
	}
	return false
}

func (a *App) toggleWindow() {
	if a.ctx == nil {
		return
	}
	a.mu.Lock()
	shown := a.windowShown
	a.windowShown = !shown
	a.mu.Unlock()
	if shown {
		wailsRuntime.WindowHide(a.ctx)
	} else {
		wailsRuntime.WindowShow(a.ctx)
		wailsRuntime.WindowUnminimise(a.ctx)
	}
}

func (a *App) requestQuit() {
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
}

func (a *App) loadPrefs() {
	if a.prefsPath == "" {
		return
	}
	raw, err := os.ReadFile(a.prefsPath)
	if err != nil {
		return
	}
	var p DesktopPrefs
	if json.Unmarshal(raw, &p) == nil {
		a.mu.Lock()
		a.prefs = p
		a.mu.Unlock()
	}
}

func (a *App) savePrefsLocked() error {
	if a.prefsPath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(a.prefsPath), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(a.prefs, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(a.prefsPath, raw, 0o600)
}

// GetConnectionState returns the active local Teamserver connection metadata.
func (a *App) GetConnectionState() ConnectionState {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.active
}

// SaveFile opens a native Windows Save File dialog and writes the base64 payload to disk.
func (a *App) SaveFile(defaultName string, dataBase64 string) (string, error) {
	if a.ctx == nil {
		return "", errors.New("desktop runtime not initialized")
	}
	target, err := wailsRuntime.SaveFileDialog(a.ctx, wailsRuntime.SaveDialogOptions{
		DefaultFilename: defaultName,
		Title:           "Save File",
	})
	if err != nil {
		return "", err
	}
	if target == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(dataBase64)
	if err != nil {
		return "", fmt.Errorf("decode file data: %w", err)
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return target, nil
}

// Notify displays a Windows native notification when enabled by desktop preferences.
func (a *App) Notify(title string, body string) error {
	a.mu.RLock()
	enabled := a.prefs.NotifyOnNewBeacon
	a.mu.RUnlock()
	if !enabled || a.tray == nil {
		return nil
	}
	a.tray.ShowBalloon(title, body)
	return nil
}

// GetDesktopPrefs returns current desktop preferences.
func (a *App) GetDesktopPrefs() DesktopPrefs {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.prefs
}

// SetDesktopPrefs updates and persists desktop preferences.
func (a *App) SetDesktopPrefs(p DesktopPrefs) error {
	a.mu.Lock()
	a.prefs = p
	err := a.savePrefsLocked()
	a.mu.Unlock()
	return err
}
