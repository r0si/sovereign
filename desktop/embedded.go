//go:build windows

package main

import (
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"time"

	"github.com/r0si/sovereign/internal/config"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/payload"
	"github.com/r0si/sovereign/internal/server"
	"github.com/r0si/sovereign/internal/server/middleware"
)

// startEmbeddedTeamserver boots the single-exe console: the teamserver runs
// in-process and the operator plane is bound to loopback only, so no account
// or password exists. Returns the console base URL for the desktop proxy and a
// shutdown hook.
func startEmbeddedTeamserver(cfgDir string) (string, func(), error) {
	cfgPath := filepath.Join(cfgDir, "config.yaml")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return "", nil, fmt.Errorf("load config: %w", err)
	}

	// All runtime state lives under the desktop config dir, never the CWD.
	dataDir := filepath.Join(cfgDir, "data")
	cfg.Server.DataDir = dataDir
	cfg.Database.Path = filepath.Join(dataDir, "db", "sovereign.db")
	cfg.Server.CertFile = filepath.Join(dataDir, "server.crt")
	cfg.Server.KeyFile = filepath.Join(dataDir, "server.key")
	cfg.Server.SSHHostKey = filepath.Join(dataDir, "ssh_host_key")
	cfg.Backup.RestoreCheckpoint = filepath.Join(dataDir, "backups", "restore-checkpoint.json")

	// The operator plane is always on loopback and served by its own engine:
	// the beacon listener may bind a public interface, but the console API
	// must never be reachable from the network without a session.
	cfg.Server.ConsoleEnabled = true
	probe, probeErr := net.Listen("tcp", "127.0.0.1:0")
	if probeErr != nil {
		return "", nil, fmt.Errorf("allocate console port: %w", probeErr)
	}
	consolePort := probe.Addr().(*net.TCPAddr).Port
	_ = probe.Close()
	cfg.Server.ConsoleListen = fmt.Sprintf("127.0.0.1:%d", consolePort)

	if err := cfg.EnsureStorageKeys(); err != nil {
		return "", nil, fmt.Errorf("storage keys: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return "", nil, fmt.Errorf("invalid configuration: %w", err)
	}
	if cfg.PasswordPolicy.BcryptCost > 0 {
		middleware.SetBcryptCost(cfg.PasswordPolicy.BcryptCost)
	}

	database, err := db.InitDBWithDriver(cfg.Database.Driver, "", cfg.Database.Path,
		server.LogLevelVar().Level(), db.SQLiteMaxOpenConns, db.SQLiteMaxIdleConns,
		db.SQLiteConnMaxLifetime, cfg.Auth.DefaultPasswd)
	if err != nil {
		return "", nil, fmt.Errorf("init database: %w", err)
	}

	payload.SetStagerKeyFile(filepath.Join(dataDir, "stager.key"))
	if err := payload.InitStagerKey(); err != nil {
		return "", nil, fmt.Errorf("init stager key: %w", err)
	}
	payload.SetUpdateSigningKeyFile(filepath.Join(dataDir, "update_signing.key"))

	srv := server.New(cfg, database)
	srv.EnableNoAccountAuth()
	srv.EnsureDefaultListener(cfg.Server.Host, cfg.Server.Port)
	srv.SetupRoutes()
	srv.InitOptimizations(cfgPath)

	go func() {
		if runErr := srv.Run(); runErr != nil && runErr != http.ErrServerClosed {
			slog.Error("embedded teamserver stopped", "err", runErr)
		}
	}()

	scheme := "http"
	if cfg.Server.TLSEnabled {
		scheme = "https"
	}
	consoleURL := fmt.Sprintf("%s://127.0.0.1:%d", scheme, consolePort)

	// Wait for the console engine to answer before handing the UI the proxy.
	client := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, //nolint:gosec // loopback self-signed console.
		}},
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		resp, reqErr := client.Get(consoleURL + "/api/me")
		if reqErr == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			srv.Shutdown()
			return "", nil, fmt.Errorf("embedded teamserver did not become ready: %v", reqErr)
		}
		time.Sleep(100 * time.Millisecond)
	}

	return consoleURL, func() { srv.Shutdown() }, nil
}
