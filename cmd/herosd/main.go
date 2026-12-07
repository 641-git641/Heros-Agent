// Command herosd is the Hero-Agent control plane HTTP server.
//
// It only receives GitHub webhooks, verifies their signature and starts
// Temporal workflows. Everything slow happens in cmd/worker.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.temporal.io/sdk/client"

	"github.com/641-git641/Hero-Agent/internal/config"
	"github.com/641-git641/Hero-Agent/internal/githubwebhook"
	"github.com/641-git641/Hero-Agent/internal/store"
	"github.com/641-git641/Hero-Agent/internal/temporal"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg := config.Load()
	if err := cfg.ValidateWebhook(); err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	if cfg.DatabaseURL != "" && cfg.DeliveryLease <= cfg.WebhookStartTimeout {
		logger.Error("HERO_DELIVERY_LEASE must be greater than HERO_WEBHOOK_START_TIMEOUT",
			"lease", cfg.DeliveryLease,
			"webhookStartTimeout", cfg.WebhookStartTimeout,
		)
		os.Exit(1)
	}

	tc, err := temporal.Dial(cfg.TemporalAddress, cfg.TemporalNamespace)
	if err != nil {
		logger.Error("create Temporal client failed", "error", err)
		os.Exit(1)
	}
	defer tc.Close()

	var deliveries store.DeliveryStore
	if cfg.DatabaseURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		pg, err := store.NewPostgres(ctx, cfg.DatabaseURL)
		cancel()
		if err != nil {
			logger.Error("connect to Postgres ledger failed", "error", err)
			os.Exit(1)
		}
		defer pg.Close()
		deliveries = pg
	} else {
		logger.Warn("HERO_DATABASE_URL is empty; delivery ledger is disabled (Temporal-only dedupe)")
	}

	starter := temporal.NewIssueStarter(tc, cfg.TemporalTaskQueue)

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})

	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		if _, err := tc.CheckHealth(ctx, &client.CheckHealthRequest{}); err != nil {
			logger.Warn("readiness check failed", "error", err)
			http.Error(w, "temporal unavailable", http.StatusServiceUnavailable)
			return
		}
		if deliveries != nil {
			if err := deliveries.Ping(ctx); err != nil {
				logger.Warn("ledger readiness check failed", "error", err)
				http.Error(w, "database unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})

	r.Mount("/webhooks/github", githubwebhook.NewWebhookRouter(githubwebhook.RouterOptions{
		Secret:        cfg.GitHubWebhookSecret,
		Starter:       starter,
		Logger:        logger,
		StartTimeout:  cfg.WebhookStartTimeout,
		Deliveries:    deliveries,
		DeliveryLease: cfg.DeliveryLease,
	}))

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("control plane listening",
			"addr", cfg.HTTPAddr,
			"temporal", cfg.TemporalAddress,
			"namespace", cfg.TemporalNamespace,
			"taskQueue", cfg.TemporalTaskQueue,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down control plane")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
}
