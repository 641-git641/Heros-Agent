// Command worker runs the Temporal worker for the Hero-Agent control plane
// task queue.
package main

import (
	"log/slog"
	"os"

	temporalactivity "go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/641-git641/Hero-Agent/internal/activity"
	"github.com/641-git641/Hero-Agent/internal/config"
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

	w := worker.New(tc, cfg.TemporalTaskQueue, worker.Options{})
	w.RegisterWorkflowWithOptions(issueflow.IssueOpened, workflow.RegisterOptions{Name: task.IssueOpenedWorkflowType})
	w.RegisterActivityWithOptions(activity.RecordIssue, temporalactivity.RegisterOptions{Name: task.RecordIssueActivityName})

	logger.Info("worker polling",
		"temporal", cfg.TemporalAddress,
		"namespace", cfg.TemporalNamespace,
		"taskQueue", cfg.TemporalTaskQueue,
	)

	if err := w.Run(worker.InterruptCh()); err != nil {
		logger.Error("worker stopped with error", "error", err)
		os.Exit(1)
	}
}
