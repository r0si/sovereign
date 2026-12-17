package main

import (
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/r0si/sovereign/internal/config"
)

func TestValidateLoopbackConsoleListenAcceptsLoopback(t *testing.T) {
	accepted := []string{
		"127.0.0.1:0",
		"127.0.0.1:8443",
		"[::1]:0",
		"[::1]:8443",
		"localhost:9000",
		"LOCALHOST:9000",
	}
	for _, addr := range accepted {
		if err := validateLoopbackConsoleListen(addr); err != nil {
			t.Errorf("validateLoopbackConsoleListen(%q) returned unexpected error: %v", addr, err)
		}
	}
}

func TestValidateLoopbackConsoleListenRejectsNonLoopback(t *testing.T) {
	rejected := []string{
		"",
		"   ",
		"0.0.0.0:8000",
		"[::]:8000",
		"10.0.0.5:8000",
		"example.com:8000",
		":8000",
		"127.0.0.1",
		"127.0.0.1:",
		"127.0.0.1:99999",
		"127.0.0.1:http",
	}
	for _, addr := range rejected {
		if err := validateLoopbackConsoleListen(addr); err == nil {
			t.Errorf("validateLoopbackConsoleListen(%q) succeeded, expected error", addr)
		}
	}
}

func TestResolveConsoleListenEphemeral(t *testing.T) {
	resolved, err := resolveConsoleListen("127.0.0.1:0")
	if err != nil {
		t.Fatalf("resolveConsoleListen(127.0.0.1:0) failed: %v", err)
	}

	host, portStr, err := net.SplitHostPort(resolved)
	if err != nil {
		t.Fatalf("SplitHostPort(%q) failed: %v", resolved, err)
	}
	if host != "127.0.0.1" {
		t.Fatalf("host = %q, want 127.0.0.1", host)
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum <= 0 || portNum > 65535 {
		t.Fatalf("port = %q, want concrete port in 1..65535", portStr)
	}
}

func TestResolveConsoleListenFixedPortUnchanged(t *testing.T) {
	resolved, err := resolveConsoleListen("127.0.0.1:8443")
	if err != nil {
		t.Fatalf("resolveConsoleListen(127.0.0.1:8443) failed: %v", err)
	}
	if resolved != "127.0.0.1:8443" {
		t.Fatalf("resolved = %q, want 127.0.0.1:8443", resolved)
	}
}

func TestFormatConsoleListenURL(t *testing.T) {
	cases := []struct {
		addr string
		tls  bool
		want string
	}{
		{"127.0.0.1:8443", false, "http://127.0.0.1:8443"},
		{"127.0.0.1:8443", true, "https://127.0.0.1:8443"},
		{"[::1]:9000", false, "http://[::1]:9000"},
		{"[::1]:9000", true, "https://[::1]:9000"},
	}
	for _, tc := range cases {
		got := formatConsoleListenURL(tc.addr, tc.tls)
		if got != tc.want {
			t.Errorf("formatConsoleListenURL(%q, %v) = %q, want %q", tc.addr, tc.tls, got, tc.want)
		}
	}
}

func TestApplyLocalModeConfig(t *testing.T) {
	t.Run("console-listen enables plane and resolves ephemeral port", func(t *testing.T) {
		cfg := config.DefaultConfig()
		cfg.Server.ConsoleEnabled = false
		cfg.Server.ConsoleListen = ""

		if err := applyLocalModeConfig(cfg, "127.0.0.1:0", true); err != nil {
			t.Fatalf("applyLocalModeConfig failed: %v", err)
		}
		if !cfg.Server.ConsoleEnabled {
			t.Fatal("expected Server.ConsoleEnabled to be true")
		}
		if err := validateLoopbackConsoleListen(cfg.Server.ConsoleListen); err != nil {
			t.Fatalf("resolved ConsoleListen %q failed loopback check: %v", cfg.Server.ConsoleListen, err)
		}
		_, portStr, err := net.SplitHostPort(cfg.Server.ConsoleListen)
		if err != nil {
			t.Fatalf("SplitHostPort failed: %v", err)
		}
		if portStr == "0" {
			t.Fatal("expected port 0 to be resolved to concrete port")
		}
	})

	t.Run("local-loopback-noauth rejects disabled console without override", func(t *testing.T) {
		cfg := config.DefaultConfig()
		cfg.Server.ConsoleEnabled = false
		cfg.Server.ConsoleListen = "127.0.0.1:8001"

		if err := applyLocalModeConfig(cfg, "", true); err == nil {
			t.Fatal("expected error when ConsoleEnabled is false")
		}
	})

	t.Run("local-loopback-noauth rejects non-loopback console-listen", func(t *testing.T) {
		cfg := config.DefaultConfig()
		if err := applyLocalModeConfig(cfg, "0.0.0.0:8001", true); err == nil {
			t.Fatal("expected error for non-loopback 0.0.0.0:8001 with -local-loopback-noauth")
		}
	})

	t.Run("console-listen allows non-loopback when auth remains enabled", func(t *testing.T) {
		cfg := config.DefaultConfig()
		if err := applyLocalModeConfig(cfg, "0.0.0.0:8001", false); err != nil {
			t.Fatalf("expected non-loopback -console-listen without -local-loopback-noauth to succeed, got: %v", err)
		}
		if cfg.Server.ConsoleListen != "0.0.0.0:8001" {
			t.Fatalf("ConsoleListen = %q, want 0.0.0.0:8001", cfg.Server.ConsoleListen)
		}
	})
}

func TestWatchStdinForShutdownSignalsOnEOF(t *testing.T) {
	pr, pw := io.Pipe()
	shutdownCh := make(chan struct{}, 1)
	go watchStdinForShutdown(pr, shutdownCh)

	if _, err := pw.Write([]byte("ping")); err != nil {
		t.Fatalf("pipe write failed: %v", err)
	}
	select {
	case <-shutdownCh:
		t.Fatal("shutdownCh signaled before stdin EOF")
	case <-time.After(25 * time.Millisecond):
	}

	if err := pw.Close(); err != nil {
		t.Fatalf("pipe close failed: %v", err)
	}
	select {
	case <-shutdownCh:
	case <-time.After(time.Second):
		t.Fatal("shutdownCh was not signaled on stdin EOF")
	}
}
