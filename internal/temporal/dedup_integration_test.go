package temporal_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"
	"time"

	temporalactivity "go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/641-git641/Hero-Agent/internal/activity"
	"github.com/641-git641/Hero-Agent/internal/task"
	"github.com/641-git641/Hero-Agent/internal/temporal"
	issueflow "github.com/641-git641/Hero-Agent/internal/workflow"
)

// TestIssueStarterDedup is the executable form of the acceptance criteria:
//
//  1. a delivery starts exactly one workflow,
//  2. replaying the delivery while the workflow is running is rejected,
//  3. replaying the delivery after completion is rejected,
//  4. the workflow completes and exposes the fixed activity result.
//
// It runs against a real Temporal server and is skipped unless
// HERO_TEST_TEMPORAL_ADDRESS is set, e.g.
//
//	HERO_TEST_TEMPORAL_ADDRESS=127.0.0.1:7233 go test ./internal/temporal -run TestIssueStarterDedup -v
func TestIssueStarterDedup(t *testing.T) {
	address := os.Getenv("HERO_TEST_TEMPORAL_ADDRESS")
	if address == "" {
		t.Skip("HERO_TEST_TEMPORAL_ADDRESS is not set; start `temporal server start-dev` and set it to run this test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	tc, err := temporal.Dial(address, "default")
	if err != nil {
		t.Fatalf("dial Temporal: %v", err)
	}
	defer tc.Close()

	queue := uniqueTaskQueue(t)
	starter := temporal.NewIssueStarter(tc, queue)

	in := task.IssueOpened{
		DeliveryID:  randomDeliveryID(t),
		Action:      "opened",
		Repository:  "acme/demo",
		IssueNumber: 7,
		IssueTitle:  "dedupe me",
		IssueURL:    "https://github.com/acme/demo/issues/7",
		Sender:      "octocat",
	}

	// No worker is polling yet, so the first workflow stays open in the
	// running state. That makes the "already running" case deterministic.
	first, err := starter.StartIssueTask(ctx, in)
	if err != nil {
		t.Fatalf("first start: %v", err)
	}
	if first.Duplicate {
		t.Fatal("first start reported duplicate")
	}

	runningReplay, err := starter.StartIssueTask(ctx, in)
	if err != nil {
		t.Fatalf("replay while running: %v", err)
	}
	if !runningReplay.Duplicate {
		t.Fatal("replay while running was not rejected as a duplicate")
	}

	// Start a worker for this task queue and let the workflow finish.
	w := worker.New(tc, queue, worker.Options{})
	w.RegisterWorkflowWithOptions(issueflow.IssueOpened, workflow.RegisterOptions{Name: task.IssueOpenedWorkflowType})
	w.RegisterActivityWithOptions(activity.RecordIssue, temporalactivity.RegisterOptions{Name: task.RecordIssueActivityName})
	if err := w.Start(); err != nil {
		t.Fatalf("start worker: %v", err)
	}
	defer w.Stop()

	run := tc.GetWorkflow(ctx, first.WorkflowID, first.RunID)
	var result task.IssueResult
	if err := run.Get(ctx, &result); err != nil {
		t.Fatalf("wait for workflow completion: %v", err)
	}
	if result.Status != "recorded" {
		t.Fatalf("result status = %q, want recorded", result.Status)
	}
	if result.Repository != in.Repository || result.IssueNumber != in.IssueNumber {
		t.Fatalf("result = %+v, does not match the input", result)
	}

	completedReplay, err := starter.StartIssueTask(ctx, in)
	if err != nil {
		t.Fatalf("replay after completion: %v", err)
	}
	if !completedReplay.Duplicate {
		t.Fatal("replay after completion was not rejected as a duplicate")
	}
	if completedReplay.WorkflowID != first.WorkflowID {
		t.Fatalf("duplicate workflow ID = %q, want %q", completedReplay.WorkflowID, first.WorkflowID)
	}

	// A different delivery must start a different workflow and complete it.
	other := in
	other.DeliveryID = randomDeliveryID(t)
	otherStart, err := starter.StartIssueTask(ctx, other)
	if err != nil {
		t.Fatalf("start with a new delivery: %v", err)
	}
	if otherStart.Duplicate {
		t.Fatal("a new delivery ID must not be treated as a duplicate")
	}
	if otherStart.WorkflowID == first.WorkflowID {
		t.Fatal("different deliveries share a workflow ID")
	}

	var otherResult task.IssueResult
	if err := tc.GetWorkflow(ctx, otherStart.WorkflowID, otherStart.RunID).Get(ctx, &otherResult); err != nil {
		t.Fatalf("wait for the second workflow: %v", err)
	}
}

func uniqueTaskQueue(t *testing.T) string {
	t.Helper()
	return "heros-test-" + randomDeliveryID(t)
}

func randomDeliveryID(t *testing.T) string {
	t.Helper()

	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("generate delivery ID: %v", err)
	}
	return "test-" + hex.EncodeToString(b[:])
}
