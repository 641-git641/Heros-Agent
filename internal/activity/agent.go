package activity

import (
	"context"
	"fmt"
	"time"

	"go.temporal.io/sdk/activity"

	"github.com/641-git641/Hero-Agent/internal/agentclient"
	"github.com/641-git641/Hero-Agent/internal/task"
)

// AgentActivities dispatches tasks to the data-plane adapter.
type AgentActivities struct {
	Client       *agentclient.Client
	PollInterval time.Duration
}

// RunAgentTask submits one task, polls until it reaches a terminal state and
// records heartbeats so Temporal can detect a dead worker. Infrastructure
// errors are returned as Go errors (retryable); business failures are returned
// as AgentResult{Status: failed} so they complete the workflow without retries.
func (a *AgentActivities) RunAgentTask(ctx context.Context, in task.IssueOpened) (task.AgentResult, error) {
	if a.Client == nil {
		return task.AgentResult{}, fmt.Errorf("agent adapter client is not configured")
	}

	envelope := task.NewIssueEnvelope(in)
	if info := activity.GetInfo(ctx); info.WorkflowExecution.ID != "" {
		envelope.Trace.WorkflowID = info.WorkflowExecution.ID
	}

	accepted, err := a.Client.Submit(ctx, envelope)
	if err != nil {
		return task.AgentResult{}, fmt.Errorf("submit agent task: %w", err)
	}
	taskID := accepted.TaskID
	if taskID == "" {
		taskID = envelope.TaskID
	}

	poll := a.PollInterval
	if poll <= 0 {
		poll = 5 * time.Second
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			cancelCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_, _ = a.Client.Cancel(cancelCtx, taskID)
			cancel()
			return task.AgentResult{Status: task.ResultCancelled, Summary: "cancelled"}, ctx.Err()
		case <-ticker.C:
			activity.RecordHeartbeat(ctx, taskID)
			job, err := a.Client.Get(ctx, taskID)
			if err != nil {
				return task.AgentResult{}, fmt.Errorf("poll agent task %s: %w", taskID, err)
			}
			switch job.Status {
			case task.JobSucceeded, task.JobFailed, task.JobCancelled:
				if job.Result != nil {
					return *job.Result, nil
				}
				status := task.ResultFailed
				summary := job.Error
				if job.Status == task.JobCancelled {
					status = task.ResultCancelled
					summary = "cancelled"
				}
				return task.AgentResult{Status: status, Summary: summary}, nil
			}
		}
	}
}
