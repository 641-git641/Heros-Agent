package agentruntime

import (
	"context"
	"fmt"

	"github.com/641-git641/Hero-Agent/internal/task"
)

// EchoRuntime is the P0.5 placeholder. It proves the control-plane <-> adapter
// contract without invoking a real agent or Docker.
type EchoRuntime struct {
	Version string
}

// Run returns a successful result that mirrors the instruction.
func (r EchoRuntime) Run(ctx context.Context, in task.TaskEnvelope) (task.AgentResult, error) {
	select {
	case <-ctx.Done():
		return task.AgentResult{Status: task.ResultCancelled, Summary: "cancelled"}, ctx.Err()
	default:
	}

	version := r.Version
	if version == "" {
		version = "p0.5"
	}
	return task.AgentResult{
		Status:  task.ResultSucceeded,
		Summary: fmt.Sprintf("echo: %s", in.Instruction),
		Agent: task.AgentInfo{
			Name:    "echo",
			Version: version,
		},
	}, nil
}

// Cancel is a no-op because EchoRuntime returns immediately.
func (EchoRuntime) Cancel(context.Context, string) error { return nil }
