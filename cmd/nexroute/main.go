package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"nexroute/internal/auth"
	"nexroute/internal/config"
	"nexroute/internal/httpapi"
	"nexroute/internal/router"
	"nexroute/internal/storage"
	"nexroute/internal/telemetry"
	"nexroute/internal/web"
)

func main() {
	// Tune GC aggressiveness for lean single-binary memory footprint.
	debug.SetGCPercent(50)

	var (
		flagPort    = flag.String("port", "", "HTTP listen port (overrides PORT)")
		flagHost    = flag.String("host", "", "HTTP listen host (overrides HOST)")
		flagDataDir = flag.String("data-dir", "", "Data directory for SQLite DB and secrets (overrides DATA_DIR)")
	)
	flag.Parse()

	if strings.TrimSpace(*flagDataDir) != "" {
		_ = os.Setenv("DATA_DIR", strings.TrimSpace(*flagDataDir))
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("nexroute: failed to load configuration: %v", err)
	}
	if strings.TrimSpace(*flagPort) != "" {
		cfg.Port = strings.TrimSpace(*flagPort)
	}
	if strings.TrimSpace(*flagHost) != "" {
		cfg.Host = strings.TrimSpace(*flagHost)
	}
	if strings.TrimSpace(*flagDataDir) != "" {
		cfg.DataDir = strings.TrimSpace(*flagDataDir)
		cfg.DBPath = filepath.Join(cfg.DataDir, "db", "data.sqlite")
		cfg.BackupsDir = filepath.Join(cfg.DataDir, "db", "backups")
		cfg.RevokedSessionsPath = filepath.Join(cfg.DataDir, "revoked-sessions.json")
	}

	db, err := storage.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("nexroute: failed to open SQLite database at %s: %v", cfg.DBPath, err)
	}
	defer db.Close()

	// Sync REQUIRE_API_KEY env override into settings on startup if explicitly set.
	if cfg.RequireAPIKeySet {
		if st, err := db.GetSettings(); err == nil && st.RequireAPIKey != cfg.RequireAPIKey {
			_, _ = db.PatchSettings(map[string]any{"requireApiKey": cfg.RequireAPIKey}, "env", "startup.require_api_key")
		}
	}

	sessionMgr := auth.NewSessionManager(cfg, db)
	keyMgr := auth.NewKeyManager(cfg, db)
	secGate := auth.NewSecurityGate(db)
	logBuf := telemetry.NewLogBuffer(telemetry.DefaultLogBufferCap)
	usageHub := telemetry.NewUsageHub(db)
	engine := router.NewEngine(cfg, db, keyMgr, usageHub, logBuf)
	workerCtx, workerCancel := context.WithCancel(context.Background())
	defer workerCancel()
	engine.StartOAuthRefresher(workerCtx)
	defer engine.StopOAuthRefresher()

	webFS, err := web.FS()
	if err != nil {
		log.Printf("nexroute: warning: embedded web UI unavailable: %v", err)
	}

	srv := httpapi.NewServer(cfg, db, sessionMgr, keyMgr, secGate, engine, usageHub, logBuf, webFS)

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr(),
		Handler:           srv,
		ReadHeaderTimeout: 15 * time.Second,
		WriteTimeout:      0, // Disabled for long-lived SSE streams (/v1/*, /api/usage/stream, /api/translator/console-logs/stream)
		IdleTimeout:       65 * time.Second,
	}

	displayHost := cfg.Host
	if displayHost == "0.0.0.0" || displayHost == "" {
		displayHost = "127.0.0.1"
	}
	logBuf.Infof("SYSTEM", "Nexroute v%s listening on http://%s:%s (db=%s)", cfg.Version, displayHost, cfg.Port, cfg.DBPath)
	fmt.Printf("Nexroute v%s listening on http://%s:%s\n", cfg.Version, displayHost, cfg.Port)
	fmt.Printf("  Data directory: %s\n", cfg.DataDir)
	fmt.Printf("  SQLite database: %s\n", cfg.DBPath)

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("nexroute: server failed: %v", err)
		}
	case sig := <-sigCh:
		logBuf.Infof("SYSTEM", "received %s, shutting down gracefully", sig)
		workerCancel()
		engine.StopOAuthRefresher()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(ctx); err != nil {
			log.Printf("nexroute: graceful shutdown error: %v", err)
		}
	}
}
