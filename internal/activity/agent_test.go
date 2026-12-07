package activity

import (
	"net/http/httptest"
	"testing"
	"time"

	"go.temporal.io/sdk/testsuite"

	"github.com/641-git641/Hero-Agent/internal/agentclient"
	"github.com/641-git641/Hero-Agent/internal/agentruntime"
	"github.com/641-git641/Hero-Agent/internal/task"
)

func TestRunAgentTaskAgainstEchoAdapter(t *testing.T) {
	t.Parallel()

	svc := agentruntime.NewService(agentruntime.EchoRuntime{}, 5*time.Second)
	defer svc.Close()
	adapter := httptest.NewServer(agentruntime.NewHTTPHandler(svc, "", nil))
	defer adapter.Close()

	activities := &AgentActivities{
		Client:       agentclient.New(adapter.URL, ""),
		PollInterval: time.Millisecond,
	}

	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestActivityEnvironment()
	env.RegisterActivity(activities.RunAgentTask)

	in := task.IssueOpened{
		TaskID:      "activity-task-1",
		DeliveryID:  "activity-delivery-1",
		Repository:  "acme/demo",
		IssueNumber: 7,
		IssueTitle:  "Add the ledger",
	}
	val, err := env.ExecuteActivity(activities.RunAgentTask, in)
	if err != nil {
		t.Fatalf("ExecuteActivity: %v", err)
	}
	var out task.AgentResult
	if err := val.Get(&out); err != nil {
		t.Fatalf("decode activity result: %v", err)
	}
	if out.Status != task.ResultSucceeded {
		t.Fatalf("status = %q, want succeeded", out.Status)
	}
	if out.Summary != "echo: Add the ledger" {
		t.Fatalf("summary = %q", out.Summary)
	}
}
