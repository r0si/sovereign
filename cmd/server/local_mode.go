package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"

	"github.com/r0si/sovereign/internal/config"
)

// validateLoopbackConsoleListen enforces the local-noauth security invariant:
// passwordless operator access may only bind a loopback host (127.0.0.1, ::1, or
// localhost). Empty addresses, wildcards (0.0.0.0, ::), LAN/WAN IPs, and
// arbitrary hostnames are rejected.
func validateLoopbackConsoleListen(addr string) error {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return errors.New("console_listen must not be empty")
	}

	host, port, err := net.SplitHostPort(trimmed)
	if err != nil {
		return fmt.Errorf("invalid console_listen %q: %w", addr, err)
	}
	if port == "" {
		return fmt.Errorf("invalid console_listen %q: missing port", addr)
	}
	portNum, convErr := strconv.Atoi(port)
	if convErr != nil || portNum < 0 || portNum > 65535 {
		return fmt.Errorf("invalid console_listen %q: invalid port %q", addr, port)
	}
	if host == "" {
		return fmt.Errorf("invalid console_listen %q: empty host is not loopback", addr)
	}

	if strings.EqualFold(host, "localhost") {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}

	return fmt.Errorf("console_listen host %q is not loopback (only 127.0.0.1, ::1, or localhost allowed)", host)
}

// resolveConsoleListen binds and immediately closes an ephemeral probe socket
// when addr specifies port 0, returning a concrete host:port for config
// validation and readiness reporting. Non-zero ports are returned unchanged.
func resolveConsoleListen(addr string) (string, error) {
	trimmed := strings.TrimSpace(addr)
	_, port, err := net.SplitHostPort(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid console_listen %q: %w", addr, err)
	}
	if port != "0" {
		return trimmed, nil
	}

	ln, err := net.Listen("tcp", trimmed)
	if err != nil {
		return "", fmt.Errorf("probe console_listen %q: %w", trimmed, err)
	}
	resolved := ln.Addr().String()
	if closeErr := ln.Close(); closeErr != nil {
		return "", fmt.Errorf("close probe listener %q: %w", resolved, closeErr)
	}
	return resolved, nil
}

// formatConsoleListenURL builds the operator console base URL for stdout
// readiness reporting.
func formatConsoleListenURL(addr string, tlsEnabled bool) string {
	scheme := "http"
	if tlsEnabled {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s", scheme, strings.TrimSpace(addr))
}

// applyLocalModeConfig applies -console-listen and -local-loopback-noauth flag
// overrides and validates the loopback security invariant before cfg.Validate()
// and server startup.
func applyLocalModeConfig(cfg *config.Config, consoleListen string, localLoopbackNoAuth bool) error {
	if cfg == nil {
		return errors.New("config must not be nil")
	}

	if trimmed := strings.TrimSpace(consoleListen); trimmed != "" {
		cfg.Server.ConsoleEnabled = true
		cfg.Server.ConsoleListen = trimmed
	}

	if localLoopbackNoAuth {
		if !cfg.Server.ConsoleEnabled {
			return errors.New("-local-loopback-noauth requires server.console_enabled = true")
		}
		if err := validateLoopbackConsoleListen(cfg.Server.ConsoleListen); err != nil {
			return fmt.Errorf("-local-loopback-noauth: %w", err)
		}
	}

	if strings.TrimSpace(cfg.Server.ConsoleListen) != "" {
		resolved, err := resolveConsoleListen(cfg.Server.ConsoleListen)
		if err != nil {
			return err
		}
		cfg.Server.ConsoleListen = resolved
		if localLoopbackNoAuth {
			if err := validateLoopbackConsoleListen(cfg.Server.ConsoleListen); err != nil {
				return fmt.Errorf("-local-loopback-noauth: %w", err)
			}
		}
	}

	return nil
}

// watchStdinForShutdown drains r until EOF or read error and signals shutdownCh
// so local managed launches on Windows (where QProcess::terminate only posts
// WM_CLOSE to GUI windows) shut down cleanly when the parent closes stdin.
func watchStdinForShutdown(r io.Reader, shutdownCh chan<- struct{}) {
	if r == nil || shutdownCh == nil {
		return
	}
	if _, err := io.Copy(io.Discard, r); err != nil {
		slog.Debug("Local mode stdin reader ended", "err", err)
	}
	select {
	case shutdownCh <- struct{}{}:
	default:
	}
}
