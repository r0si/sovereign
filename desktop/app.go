//go:build windows

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// DesktopPrefs stores user-configurable desktop behavior in %AppData%\Sovereign\prefs.json.
type DesktopPrefs struct {
	MinimizeToTray    bool `json:"minimizeToTray"`
	NotifyOnNewBeacon bool `json:"notifyOnNewBeacon"`
}

// ProfileView is the frontend-safe projection of a saved Teamserver profile (never exposes ciphertext).
type ProfileView struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	URL              string  `json:"url"`
	TLSMode          TLSMode `json:"tlsMode"`
	CertFingerprint  string  `json:"certFingerprint"`
	RememberPassword bool    `json:"rememberPassword"`
	HasSavedPassword bool    `json:"hasSavedPassword"`
	LastConnectedAt  string  `json:"lastConnectedAt"`
}

// ProfileInput is sent by the frontend when creating or updating a profile.
type ProfileInput struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	URL              string  `json:"url"`
	TLSMode          TLSMode `json:"tlsMode"`
	CertFingerprint  string  `json:"certFingerprint"`
	RememberPassword bool    `json:"rememberPassword"`
	Password         string  `json:"password"`
}

// ProbeResult describes reachability and TLS certificate info for a candidate Teamserver URL.
type ProbeResult struct {
	Reachable bool      `json:"reachable"`
	Status    int       `json:"status"`
	Cert      *CertInfo `json:"cert,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// ConnectionState describes the currently active Teamserver connection and local WS proxy URL.
type ConnectionState struct {
	Connected    bool   `json:"connected"`
	ProfileID    string `json:"profileId"`
	ProfileName  string `json:"profileName"`
	ServerURL    string `json:"serverUrl"`
	TLSMode      string `json:"tlsMode"`
	ProxyBaseURL string `json:"proxyBaseUrl"`
	ProxyToken   string `json:"proxyToken,omitempty"`
}

// ConnectStatus is returned by ConnectProfile so the frontend can immediately call /api/login.
type ConnectStatus struct {
	State                ConnectionState `json:"state"`
	SavedPassword        string          `json:"savedPassword,omitempty"`
	PasswordDecryptError bool            `json:"passwordDecryptError,omitempty"`
}

// App exposes Go Bindings to the React frontend via Wails v2.
type App struct {
	ctx          context.Context
	proxy        *Proxy
	proxyBaseURL string
	profiles     *ProfileStore
	prefsPath    string
	tray         *WindowsTray

	mu          sync.RWMutex
	active      ConnectionState
	prefs       DesktopPrefs
	quitting    bool
	windowShown bool
}

func NewApp(proxy *Proxy, proxyBaseURL string, store *ProfileStore, prefsPath string) *App {
	app := &App{
		proxy:        proxy,
		proxyBaseURL: proxyBaseURL,
		profiles:     store,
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

func toProfileView(p ServerProfile) ProfileView {
	return ProfileView{
		ID:               p.ID,
		Name:             p.Name,
		URL:              p.URL,
		TLSMode:          p.TLSMode,
		CertFingerprint:  p.CertFingerprint,
		RememberPassword: p.RememberPassword,
		HasSavedPassword: p.RememberPassword && p.EncryptedPassword != "",
		LastConnectedAt:  p.LastConnectedAt,
	}
}

// ListProfiles returns all saved Teamserver profiles.
func (a *App) ListProfiles() ([]ProfileView, error) {
	items := a.profiles.List()
	out := make([]ProfileView, 0, len(items))
	for _, p := range items {
		out = append(out, toProfileView(p))
	}
	return out, nil
}

// SaveProfile creates or updates a Teamserver profile.
func (a *App) SaveProfile(input ProfileInput) (ProfileView, error) {
	saved, err := a.profiles.Upsert(ServerProfile{
		ID:               input.ID,
		Name:             input.Name,
		URL:              input.URL,
		TLSMode:          input.TLSMode,
		CertFingerprint:  input.CertFingerprint,
		RememberPassword: input.RememberPassword,
	}, input.Password)
	if err != nil {
		return ProfileView{}, err
	}
	return toProfileView(saved), nil
}

// DeleteProfile removes a saved Teamserver profile by ID.
func (a *App) DeleteProfile(id string) error {
	return a.profiles.Delete(id)
}

// ProbeServer inspects a Teamserver URL: fetches its TLS leaf certificate (for https://)
// and probes /health for reachability.
func (a *App) ProbeServer(rawURL string) (*ProbeResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cleanURL := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	res := &ProbeResult{}
	cert, certErr := ProbeServerCert(ctx, cleanURL)
	if certErr != nil {
		res.Error = certErr.Error()
		return res, nil
	}
	res.Cert = cert

	tlsCfg, err := BuildTLSConfig(TLSModeInsecure, "")
	if err != nil {
		res.Error = err.Error()
		return res, nil
	}
	client := &http.Client{
		Timeout:   8 * time.Second,
		Transport: &http.Transport{TLSClientConfig: tlsCfg},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cleanURL+"/health", nil)
	if err != nil {
		res.Error = err.Error()
		return res, nil
	}
	resp, err := client.Do(req)
	if err != nil {
		res.Error = err.Error()
		return res, nil
	}
	defer resp.Body.Close()
	res.Status = resp.StatusCode
	res.Reachable = resp.StatusCode >= 200 && resp.StatusCode < 500
	return res, nil
}

// ConnectProfile verifies the target Teamserver's TLS policy + /health and points
// the local reverse proxy at it.
func (a *App) ConnectProfile(id string, passwordOverride string) (ConnectStatus, error) {
	prof, ok := a.profiles.Get(id)
	if !ok {
		return ConnectStatus{}, fmt.Errorf("profile %q not found", id)
	}
	tlsCfg, err := BuildTLSConfig(prof.TLSMode, prof.CertFingerprint)
	if err != nil {
		return ConnectStatus{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := &http.Client{
		Timeout:   8 * time.Second,
		Transport: &http.Transport{TLSClientConfig: tlsCfg},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, prof.URL+"/health", nil)
	if err != nil {
		return ConnectStatus{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return ConnectStatus{}, fmt.Errorf("connect failed: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 500 {
		return ConnectStatus{}, fmt.Errorf("teamserver unhealthy (HTTP %d)", resp.StatusCode)
	}

	if err := a.proxy.SetTarget(prof.URL, tlsCfg); err != nil {
		return ConnectStatus{}, err
	}
	_ = a.profiles.TouchLastConnected(prof.ID)

	pw := passwordOverride
	var decErr bool
	if pw == "" {
		pw, decErr, _ = a.profiles.ResolvePassword(prof.ID)
	}

	state := ConnectionState{
		Connected:    true,
		ProfileID:    prof.ID,
		ProfileName:  prof.Name,
		ServerURL:    prof.URL,
		TLSMode:      string(prof.TLSMode),
		ProxyBaseURL: a.proxyBaseURL,
		ProxyToken:   a.proxy.Token(),
	}
	a.mu.Lock()
	a.active = state
	a.mu.Unlock()

	return ConnectStatus{
		State:                state,
		SavedPassword:        pw,
		PasswordDecryptError: decErr,
	}, nil
}

// Disconnect clears the active Teamserver target and closes active WebSockets.
func (a *App) Disconnect() error {
	a.proxy.ClearTarget()
	a.mu.Lock()
	a.active = ConnectionState{}
	a.mu.Unlock()
	return nil
}

// GetConnectionState returns the active Teamserver connection metadata.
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
