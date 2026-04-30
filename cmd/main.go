package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"analytics/analytics"
	"analytics/ingestion"
	"analytics/server"
)

func main() {
	// ── Logger ──────────────────────────────────────
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))

	// ── Ingestion Pipeline ───────────────────────────
	pipeline := ingestion.NewPipeline(16) // 16 worker goroutines

	// ── Analytics Engine ─────────────────────────────
	engine := analytics.NewEngine()

	// Wire engine as the single fan-out handler
	pipeline.RegisterHandler(engine.EventHandler)

	// ── Error logger for bad events ──────────────────
	go func() {
		for ie := range pipeline.Errors() {
			slog.Error("ingestion error",
				"event_id", ie.EventID,
				"source", ie.Source,
				"type", ie.Type,
				"err", ie.Err,
			)
		}
	}()

	// ── Start pipeline workers ───────────────────────
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pipeline.Start(ctx)

	// ── HTTP Server ───────────────────────────────────
	addr := envOr("LISTEN_ADDR", ":8080")
	srv := &http.Server{
		Addr:         addr,
		Handler:      server.New(pipeline, engine),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		slog.Info("analytics service started", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	// ── Graceful Shutdown ─────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("shutting down...")
	cancel()
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutCancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		slog.Error("shutdown error", "err", err)
	}
	slog.Info("shutdown complete")
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
