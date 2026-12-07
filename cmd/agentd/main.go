// Command agentd is the Go data-plane adapter for P0.5.
//
// It exposes the same asynchronous task API that a Python or TypeScript
// adapter would expose, so the Temporal worker does not depend on the
// adapter's implementation language. The current runtime is an echo stub;
// P1 replaces it with OpenHands/OCR drivers.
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

	"github.com/641-git641/Hero-Agent/internal/agentruntime"
	"github.com/641-git641/Hero-Agent/internal/config"
	"github.com/641-git641/Hero-Agent/internal/version"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := config.LoadAgentd()

	var runtime agentruntime.Runtime
	switch cfg.Runtime {
	case "", "echo":
		runtime = agentruntime.EchoRuntime{Version: version.Version}
	default:
		logger.Error("unsupported agent runtime", "runtime", cfg.Runtime)
		os.Exit(2)
	}

	svc := agentruntime.NewService(runtime, cfg.TaskTimeout)
	defer svc.Close()

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           agentruntime.NewHTTPHandler(svc, cfg.AuthToken, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("agent adapter listening",
			"addr", cfg.Addr,
			"runtime", cfg.Runtime,
			"version", version.Version,
			"commit", version.Commit,
			"auth", cfg.AuthToken != "",
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("agent adapter failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down agent adapter")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
}
