package workflow

import (
	"testing"

	temporalactivity "go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"

	"github.com/641-git641/Hero-Agent/internal/activity"
	"github.com/641-git641/Hero-Agent/internal/task"
)

func TestIssueOpenedRunsRecordIssue(t *testing.T) {
	t.Parallel()

	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(activity.RecordIssue, temporalactivity.RegisterOptions{Name: task.RecordIssueActivityName})

	in := task.IssueOpened{
		DeliveryID:  "delivery-1",
		Action:      "opened",
		Repository:  "acme/demo",
		IssueNumber: 42,
		IssueTitle:  "Add a control plane",
		IssueURL:    "https://github.com/acme/demo/issues/42",
		Sender:      "octocat",
	}

	env.ExecuteWorkflow(IssueOpened, in)

	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("workflow error = %v", err)
	}

	var out task.IssueResult
	if err := env.GetWorkflowResult(&out); err != nil {
		t.Fatalf("get workflow result: %v", err)
	}
	if out.Status != "recorded" {
		t.Errorf("status = %q, want recorded", out.Status)
	}
	if out.Repository != "acme/demo" {
		t.Errorf("repository = %q, want acme/demo", out.Repository)
	}
	if out.IssueNumber != 42 {
		t.Errorf("issue number = %d, want 42", out.IssueNumber)
	}
	if out.Summary == "" {
		t.Error("summary must not be empty")
	}
	if out.RecordedAt == "" {
		t.Error("recordedAt must not be empty")
	}
}

func TestIssueOpenedFailsOnInvalidInput(t *testing.T) {
	t.Parallel()

	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(activity.RecordIssue, temporalactivity.RegisterOptions{Name: task.RecordIssueActivityName})

	env.ExecuteWorkflow(IssueOpened, task.IssueOpened{DeliveryID: "delivery-2"})

	if err := env.GetWorkflowError(); err == nil {
		t.Fatal("workflow error = nil, want activity validation error")
	}
}
