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

// IssueOpened is the P0 workflow for a GitHub issues.opened event.
//
// It runs a single "record the task" activity that returns a fixed result.
// The point of the exercise is the wiring: webhook -> control plane ->
// Temporal -> worker -> result visible in the Temporal UI. Coding agents,
// sandboxes and artifact storage are attached in later phases.
func IssueOpened(ctx workflow.Context, in task.IssueOpened) (task.IssueResult, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    time.Second,
			BackoffCoefficient: 2.0,
			MaximumAttempts:    5,
		},
	})

	var out task.IssueResult
	err := workflow.ExecuteActivity(ctx, task.RecordIssueActivityName, in).Get(ctx, &out)
	return out, err
}
