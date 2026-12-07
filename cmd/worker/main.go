// Command worker runs the Temporal worker for the Hero-Agent control plane
// task queue.
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	temporalactivity "go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/641-git641/Hero-Agent/internal/activity"
	"github.com/641-git641/Hero-Agent/internal/agentclient"
	"github.com/641-git641/Hero-Agent/internal/config"
	"github.com/641-git641/Hero-Agent/internal/store"
	"github.com/641-git641/Hero-Agent/internal/task"
	"github.com/641-git641/Hero-Agent/internal/temporal"
	issueflow "github.com/641-git641/Hero-Agent/internal/workflow"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg := config.Load()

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
		logger.Warn("HERO_DATABASE_URL is empty; delivery ledger writes are disabled")
	}

	agentClient := agentclient.New(cfg.AgentAdapterURL, cfg.AgentAdapterToken)
	agentActivities := &activity.AgentActivities{
		Client:       agentClient,
		PollInterval: 2 * time.Second,
	}
	deliveryActivities := &activity.DeliveryActivities{Store: deliveries}

	w := worker.New(tc, cfg.TemporalTaskQueue, worker.Options{})
	w.RegisterWorkflowWithOptions(issueflow.IssueOpened, workflow.RegisterOptions{Name: task.IssueOpenedWorkflowType})
	w.RegisterActivityWithOptions(agentActivities.RunAgentTask, temporalactivity.RegisterOptions{Name: task.RunAgentTaskActivityName})
	w.RegisterActivityWithOptions(deliveryActivities.MarkDeliveryCompleted, temporalactivity.RegisterOptions{Name: task.MarkDeliveryCompletedActivityName})

	logger.Info("worker polling",
		"temporal", cfg.TemporalAddress,
		"namespace", cfg.TemporalNamespace,
		"taskQueue", cfg.TemporalTaskQueue,
		"agentAdapter", cfg.AgentAdapterURL,
		"databaseLedger", cfg.DatabaseURL != "",
	)

	if err := w.Run(worker.InterruptCh()); err != nil {
		logger.Error("worker stopped with error", "error", err)
		os.Exit(1)
	}
}
