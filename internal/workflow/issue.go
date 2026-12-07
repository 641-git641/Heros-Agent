// Package workflow contains the Temporal workflow definitions of the control
// plane.
//
// Workflows must be deterministic: no I/O, no clock, no random. All side
// effects belong to activities.
package workflow

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/641-git641/Hero-Agent/internal/task"
)

// IssueOpened is the P0.5 workflow for a GitHub issues.opened event.
//
// It dispatches one task to the data-plane adapter (echo in P0.5, OpenHands in
// P1), then finalizes the Postgres delivery ledger. The returned AgentResult
// contains only summaries and artifact URIs.
func IssueOpened(ctx workflow.Context, in task.IssueOpened) (task.AgentResult, error) {
	taskCtx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 6 * time.Minute,
		HeartbeatTimeout:    30 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    time.Second,
			BackoffCoefficient: 2.0,
			MaximumAttempts:    3,
		},
	})

	var result task.AgentResult
	if err := workflow.ExecuteActivity(taskCtx, task.RunAgentTaskActivityName, in).Get(taskCtx, &result); err != nil {
		return task.AgentResult{}, err
	}

	ledgerCtx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 30 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    time.Second,
			BackoffCoefficient: 2.0,
			MaximumAttempts:    5,
		},
	})
	if err := workflow.ExecuteActivity(ledgerCtx, task.MarkDeliveryCompletedActivityName, in.DeliveryID).Get(ledgerCtx, nil); err != nil {
		return result, err
	}
	return result, nil
}
