package workflow

import (
	"context"
	"fmt"
	"testing"

	temporalactivity "go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"

	"github.com/641-git641/Hero-Agent/internal/task"
)

func TestIssueOpenedRunsAgentTask(t *testing.T) {
	t.Parallel()

	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(runAgentTaskStub, temporalactivity.RegisterOptions{Name: task.RunAgentTaskActivityName})
	env.RegisterActivityWithOptions(markCompletedStub, temporalactivity.RegisterOptions{Name: task.MarkDeliveryCompletedActivityName})

	in := task.IssueOpened{
		TaskID:      "task-1",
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

	var out task.AgentResult
	if err := env.GetWorkflowResult(&out); err != nil {
		t.Fatalf("get workflow result: %v", err)
	}
	if out.Status != task.ResultSucceeded {
		t.Errorf("status = %q, want %q", out.Status, task.ResultSucceeded)
	}
	if out.Summary == "" {
		t.Error("summary must not be empty")
	}
}

func TestIssueOpenedFailsOnInvalidInput(t *testing.T) {
	t.Parallel()

	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(runAgentTaskStub, temporalactivity.RegisterOptions{Name: task.RunAgentTaskActivityName})
	env.RegisterActivityWithOptions(markCompletedStub, temporalactivity.RegisterOptions{Name: task.MarkDeliveryCompletedActivityName})

	env.ExecuteWorkflow(IssueOpened, task.IssueOpened{DeliveryID: "delivery-2"})

	if err := env.GetWorkflowError(); err == nil {
		t.Fatal("workflow error = nil, want activity validation error")
	}
}

func runAgentTaskStub(_ context.Context, in task.IssueOpened) (task.AgentResult, error) {
	if in.Repository == "" || in.IssueNumber <= 0 {
		return task.AgentResult{}, fmt.Errorf("invalid issue task input")
	}
	return task.AgentResult{
		Status:  task.ResultSucceeded,
		Summary: "echo: " + in.IssueTitle,
	}, nil
}

func markCompletedStub(context.Context, string) error { return nil }
