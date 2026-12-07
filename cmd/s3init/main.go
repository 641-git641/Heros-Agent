// Command s3init ensures the artifact bucket exists. It is a one-shot
// bootstrap binary so the worker and adapter never need bucket-admin rights.
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/641-git641/Hero-Agent/internal/artifact"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg := artifact.LoadConfig()
	if !cfg.Enabled() {
		logger.Info("S3 is not configured; skipping bucket initialization")
		return
	}
	if err := cfg.Validate(); err != nil {
		logger.Error("invalid S3 configuration", "error", err)
		os.Exit(1)
	}

	store, err := artifact.NewS3Store(cfg)
	if err != nil {
		logger.Error("create S3 store failed", "error", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := store.EnsureBucket(ctx); err != nil {
		logger.Error("ensure artifact bucket failed", "bucket", cfg.Bucket, "error", err)
		os.Exit(1)
	}
	logger.Info("artifact bucket ready", "bucket", cfg.Bucket, "endpoint", cfg.Endpoint)
}
