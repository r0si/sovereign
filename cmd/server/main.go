package main

import (
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/r0si/sovereign/internal/config"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/payload"
	"github.com/r0si/sovereign/internal/server"
	"github.com/r0si/sovereign/internal/server/middleware"
)

func main() {
	configPath := flag.String("config", "config.yaml", "Path to configuration file")
	logFormat := flag.String("log-format", "text", "Log format: text or json")
	logFile := flag.String("log-file", "", "Path to log file (empty = stdout)")
	showVersion := flag.Bool("version", false, "Print version and exit")
	localLoopbackNoAuth := flag.Bool("local-loopback-noauth", false, "Run operator console in passwordless mode; requires loopback -console-listen (127.0.0.1/::1/localhost)")
	consoleListen := flag.String("console-listen", "", "Override server.console_listen address (e.g. 127.0.0.1:0)")
	flag.Parse()

	if *showVersion {
		fmt.Println(server.ServerVersion)
		return
	}

	// Initialize structured logger with log rotation
	logDir := "logs"
	if *logFile != "" {
		logDir = filepath.Dir(*logFile)
	} else if dataDir := os.Getenv("FORGEC2_DATA_DIR"); dataDir != "" {
		// Container deployments: keep logs beside the rest of the state in the
		// persistent volume instead of the (often tmpfs) working directory.
		logDir = filepath.Join(dataDir, "logs")
	}
	logWriter := server.SetupLogRotation(logDir)

	var logHandler slog.Handler
	// Level gate is a shared var so config hot-reload can change verbosity
	// without rebuilding the handler (see server.SetLogLevel).
	handlerOpts := &slog.HandlerOptions{Level: server.LogLevelVar()}
	switch strings.ToLower(*logFormat) {
	case "json":
		logHandler = slog.NewJSONHandler(logWriter, handlerOpts)
	default:
		logHandler = slog.NewTextHandler(logWriter, handlerOpts)
	}
	logger := slog.New(logHandler)
	slog.SetDefault(logger)

	slog.Info("Starting Sovereign Professional C2 Framework")

	// Load configuration
	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("Failed to load config", "err", err)
		os.Exit(1)
	}

	if err := applyLocalModeConfig(cfg, *consoleListen, *localLoopbackNoAuth); err != nil {
		slog.Error("Invalid local mode configuration", "err", err)
		os.Exit(1)
	}

	// Fill any missing independent storage key before validation: operators
	// routinely start from config.example.yaml, which ships them empty.
	if err := cfg.EnsureStorageKeys(); err != nil {
		slog.Error("Failed to generate storage keys", "err", err)
		os.Exit(1)
	}

	if err := cfg.Validate(); err != nil {
		slog.Error("Invalid configuration", "err", err)
		os.Exit(1)
	}

	// Apply log level from config (also re-applied on every hot-reload).
	if !server.SetLogLevel(cfg.Logging.Level) {
		slog.Warn("Unknown logging.level, keeping info", "level", cfg.Logging.Level)
	}

	switch strings.ToLower(*logFormat) {
	case "json":
		logHandler = slog.NewJSONHandler(logWriter, handlerOpts)
	default:
		logHandler = slog.NewTextHandler(logWriter, handlerOpts)
	}
	slog.SetDefault(slog.New(logHandler))

	// Set bcrypt cost before DB init (admin password hashing)
	if cfg.PasswordPolicy.BcryptCost > 0 {
		middleware.SetBcryptCost(cfg.PasswordPolicy.BcryptCost)
	}

	// Initialize database
	db.SetLogGeneratedPassword(cfg.ShouldLogGeneratedPassword())
	database, err := db.InitDBWithDriver(cfg.Database.Driver, "", cfg.Database.Path, server.LogLevelVar().Level(), db.SQLiteMaxOpenConns, db.SQLiteMaxIdleConns, db.SQLiteConnMaxLifetime, cfg.Auth.DefaultPasswd)
	if err != nil {
		slog.Error("Failed to initialize database", "err", err)
		os.Exit(1)
	}

	dataDir := cfg.Server.DataDir
	if dataDir == "" {
		dataDir = "data"
	}
	// Persist the stager key under the configured data directory so stage
	// tokens survive restarts regardless of the process working directory.
	payload.SetStagerKeyFile(filepath.Join(dataDir, "stager.key"))
	if err := payload.InitStagerKey(); err != nil {
		slog.Error("Stager key initialization failed", "err", err)
		os.Exit(1)
	}
	// OTA self_update signing key lives with the data dir so pins survive
	// restarts regardless of the process working directory.
	payload.SetUpdateSigningKeyFile(filepath.Join(dataDir, "update_signing.key"))

	// Create and start server
	srv := server.New(cfg, database)
	if *localLoopbackNoAuth {
		srv.EnableNoAccountAuth()
	}

	// Fresh databases have no listeners, which makes every generate flow
	// fail with "Invalid listener configuration" — seed a loopback default.
	srv.EnsureDefaultListener(cfg.Server.Host, cfg.Server.Port)

	// Set up routes for headless operator API + beacon planes
	srv.SetupRoutes()

	// Initialize optimizations
	srv.InitOptimizations(*configPath)

	// Generate deployment manifest
	server.GenerateDeployManifest(*configPath)

	slog.Info("Sovereign headless teamserver ready", "api_addr", fmt.Sprintf("http://%s:%d", cfg.Server.Host, cfg.Server.Port))

	// Signal handling for graceful shutdown
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	shutdownCh := make(chan struct{}, 1)

	if *localLoopbackNoAuth {
		go watchStdinForShutdown(os.Stdin, shutdownCh)
	}

	go func() {
		select {
		case sig := <-sigCh:
			slog.Info("Received signal, shutting down...", "signal", sig)
			srv.Shutdown()
		case <-shutdownCh:
			slog.Info("Local mode stdin closed, shutting down...")
			srv.Shutdown()
		}
		// Second signal forces hard exit
		<-sigCh
		slog.Warn("Received second signal, forcing exit")
		os.Exit(1)
	}()

	if *localLoopbackNoAuth || strings.TrimSpace(*consoleListen) != "" {
		fmt.Println("CONSOLE_LISTEN=" + formatConsoleListenURL(cfg.Server.ConsoleListen, cfg.Server.TLSEnabled))
	}

	if err := srv.Run(); err != nil {
		if err != http.ErrServerClosed {
			slog.Error("Server failed", "err", err)
			srv.Shutdown()
			os.Exit(1)
		}
	}
}
