// Package temporal adapts the Temporal Go SDK to the ports used by the
// control plane. Business code depends on the IssueStarter interface declared
// by internal/githubwebhook, not on the SDK client.
package temporal

import (
	"context"
	"errors"
	"fmt"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"

	"github.com/641-git641/Hero-Agent/internal/task"
)

// DefaultWorkflowRunTimeout bounds a single P0 workflow run. Later phases
// raise it when the coding agent runs inside the workflow.
const DefaultWorkflowRunTimeout = 10 * time.Minute

// Dial creates a Temporal client. The connection is lazy, so a running
// control plane automatically recovers when Temporal comes back.
func Dial(address, namespace string) (client.Client, error) {
	c, err := client.Dial(client.Options{
		HostPort:  address,
		Namespace: namespace,
	})
	if err != nil {
		return nil, fmt.Errorf("connect to Temporal at %s: %w", address, err)
	}
	return c, nil
}

// IssueStarter starts the issues.opened workflow with delivery-level dedupe.
type IssueStarter struct {
	client    client.Client
	taskQueue string
}

// NewIssueStarter returns a starter bound to the given task queue.
func NewIssueStarter(c client.Client, taskQueue string) *IssueStarter {
	if taskQueue == "" {
		taskQueue = task.TaskQueue
	}
	return &IssueStarter{client: c, taskQueue: taskQueue}
}

// StartIssueTask starts the workflow and waits until Temporal has accepted it.
//
// Dedupe is enforced by Temporal, not by an in-memory map:
//   - REJECT_DUPLICATE rejects a start when a workflow with the same ID is
//     already closed (replay after completion, within the namespace retention
//     window).
//   - FAIL (conflict policy) rejects a start when a workflow with the same ID
//     is still running (replay while in flight).
//
// Both cases map onto StartOutcome{Duplicate: true}, which the HTTP layer
// reports as success: a retried delivery must not make GitHub retry forever.
func (s *IssueStarter) StartIssueTask(ctx context.Context, in task.IssueOpened) (task.StartOutcome, error) {
	workflowID, err := task.IssueWorkflowID(in.DeliveryID)
	if err != nil {
		return task.StartOutcome{}, err
	}

	run, err := s.client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:                       workflowID,
		TaskQueue:                s.taskQueue,
		WorkflowIDReusePolicy:    enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
		WorkflowIDConflictPolicy: enumspb.WORKFLOW_ID_CONFLICT_POLICY_FAIL,
		// The Go SDK attaches to the existing run when the server answers
		// WorkflowExecutionAlreadyStarted, unless this flag is set. Without
		// it a replayed delivery would be reported as a fresh start with the
		// old run ID instead of as a duplicate.
		WorkflowExecutionErrorWhenAlreadyStarted: true,
		WorkflowRunTimeout:                       DefaultWorkflowRunTimeout,
	}, task.IssueOpenedWorkflowType, in)
	if err != nil {
		if IsAlreadyStarted(err) {
			return task.StartOutcome{WorkflowID: workflowID, Duplicate: true}, nil
		}
		return task.StartOutcome{}, fmt.Errorf("start workflow %s: %w", workflowID, err)
	}

	return task.StartOutcome{
		WorkflowID: run.GetID(),
		RunID:      run.GetRunID(),
	}, nil
}

// IsAlreadyStarted reports whether err means "a workflow with this ID already
// exists" (running or closed within the retention window).
func IsAlreadyStarted(err error) bool {
	var alreadyStarted *serviceerror.WorkflowExecutionAlreadyStarted
	return errors.As(err, &alreadyStarted)
}
