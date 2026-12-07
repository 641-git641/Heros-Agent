// Command migrate applies the Hero-Agent database migrations.
//
// It is intentionally a separate binary so the control plane, worker and
// adapter never need DDL privileges at runtime.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"time"

	"github.com/641-git641/Hero-Agent/internal/store"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	databaseURL := flag.String("database-url", os.Getenv("HERO_DATABASE_URL"), "Postgres connection URL (default: HERO_DATABASE_URL)")
	flag.Parse()

	command := "up"
	if flag.NArg() > 0 {
		command = flag.Arg(0)
	}
	if *databaseURL == "" {
		logger.Error("HERO_DATABASE_URL or -database-url is required")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	var err error
	switch command {
	case "up":
		err = store.Migrate(ctx, *databaseURL)
	case "down":
		err = store.MigrateDown(ctx, *databaseURL)
	case "status":
		err = store.MigrateStatus(ctx, *databaseURL)
	default:
		logger.Error("unknown command; expected up, down or status", "command", command)
		os.Exit(2)
	}
	if err != nil {
		logger.Error("migration failed", "command", command, "error", err)
		os.Exit(1)
	}
	logger.Info("migration command completed", "command", command)
}
