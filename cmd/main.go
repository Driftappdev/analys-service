package main

import (
	"analytics/internal/servicecore"
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"analytics/analytics"
	"analytics/ingestion"
	"analytics/server"
	"github.com/nats-io/nats.go"
)

func main() {
	_ = sc.NewEngineUnifiedBundle(sc.LoadEngineUnifiedConfigFromEnv("analys-service"))
	// â”€â”€ Logger â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))

	// â”€â”€ Ingestion Pipeline â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€
	pipeline := ingestion.NewPipeline(16) // 16 worker goroutines

	// â”€â”€ Analytics Engine â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€
	engine := analytics.NewEngine()

	// Wire engine as the single fan-out handler
	pipeline.RegisterHandler(engine.EventHandler)

	// â”€â”€ Error logger for bad events â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€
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

	// â”€â”€ Start pipeline workers â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pipeline.Start(ctx)
	if natsURL := strings.TrimSpace(os.Getenv("NATS_URL")); natsURL != "" {
		nc, err := nats.Connect(natsURL)
		if err != nil {
			slog.Warn("nats connect failed", "err", err)
		} else {
			subject := strings.TrimSpace(os.Getenv("ADMIN_CONTROL_SUBJECT"))
			if subject == "" {
				subject = "admin.control.analys-service.command"
			}
			if err := ingestion.SubscribeAdminCommands(ctx, nc, subject, pipeline); err != nil {
				slog.Warn("nats admin subscribe failed", "subject", subject, "err", err)
			} else {
				slog.Info("nats admin subscribed", "subject", subject)
			}
			defer nc.Close()
		}
	}

	// â”€â”€ HTTP Server â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€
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

	// â”€â”€ Graceful Shutdown â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€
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
