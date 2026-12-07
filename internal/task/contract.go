package task

import (
	"fmt"
	"strings"
	"time"
)

// Kind identifies what an agent task is supposed to do. The values match the
// wire contract in docs/tech-selection.md §8.
type Kind string

const (
	KindIssueCoding         Kind = "issue.coding"
	KindPullRequestReview   Kind = "pr.review"
	KindIncidentInvestigate Kind = "incident.investigate"
)

// JobStatus is the lifecycle of a task inside the data-plane adapter.
type JobStatus string

const (
	JobQueued    JobStatus = "queued"
	JobRunning   JobStatus = "running"
	JobSucceeded JobStatus = "succeeded"
	JobFailed    JobStatus = "failed"
	JobCancelled JobStatus = "cancelled"
)

// ResultStatus is the final status reported by an agent runtime.
type ResultStatus string

const (
	ResultSucceeded ResultStatus = "succeeded"
	ResultFailed    ResultStatus = "failed"
	ResultCancelled ResultStatus = "cancelled"
)

// RepoRef identifies the repository and revision an agent should work on.
type RepoRef struct {
	FullName string `json:"fullName"`
	CloneURL string `json:"cloneUrl,omitempty"`
	BaseSHA  string `json:"baseSha,omitempty"`
	HeadSHA  string `json:"headSha,omitempty"`
}

// Budget caps one task. Zero values mean "use the server default".
type Budget struct {
	MaxTokens      int     `json:"maxTokens,omitempty"`
	MaxWallSeconds int     `json:"maxWallSeconds,omitempty"`
	MaxCostUSD     float64 `json:"maxCostUsd,omitempty"`
}

// TraceContext carries W3C and Hero-Agent correlation IDs. It never contains
// credentials.
type TraceContext struct {
	Traceparent string `json:"traceparent,omitempty"`
	WorkflowID  string `json:"workflowId,omitempty"`
}

// ArtifactUpload is a short-lived pre-signed upload slot. The control plane
// generates these at activity execution time; they are deliberately not stored
// in Temporal history.
type ArtifactUpload struct {
	Name    string            `json:"name"`
	URL     string            `json:"url"`
	Method  string            `json:"method,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// TaskEnvelope is the Go control plane -> Python/TS/Go adapter request. It is
// not the Temporal workflow input: Temporal receives a small TaskRef or
// IssueOpened value, and the activity assembles the envelope at execution time.
type TaskEnvelope struct {
	TaskID          string           `json:"taskId"`
	DeliveryID      string           `json:"deliveryId,omitempty"`
	Kind            Kind             `json:"kind"`
	Repo            RepoRef          `json:"repo"`
	Instruction     string           `json:"instruction"`
	AgentProfile    string           `json:"agentProfile,omitempty"`
	Budget          Budget           `json:"budget,omitempty"`
	ToolPolicy      string           `json:"toolPolicy,omitempty"`
	ArtifactPrefix  string           `json:"artifactPrefix,omitempty"`
	ArtifactUploads []ArtifactUpload `json:"artifactUploads,omitempty"`
	Trace           TraceContext     `json:"trace,omitempty"`
}

// ArtifactRef points at an immutable object in S3-compatible storage.
type ArtifactRef struct {
	URI         string `json:"uri"`
	SHA256      string `json:"sha256,omitempty"`
	Size        int64  `json:"size,omitempty"`
	ContentType string `json:"contentType,omitempty"`
}

// Usage reports model usage for one task.
type Usage struct {
	Model   string  `json:"model,omitempty"`
	Tokens  int     `json:"tokens,omitempty"`
	CostUSD float64 `json:"costUsd,omitempty"`
}

// AgentInfo identifies the runtime that produced a result.
type AgentInfo struct {
	Name        string `json:"name,omitempty"`
	Version     string `json:"version,omitempty"`
	ImageDigest string `json:"imageDigest,omitempty"`
}

// ResultError describes a business failure. Infrastructure failures are
// returned as Go errors so Temporal can retry them.
type ResultError struct {
	Code      string `json:"code,omitempty"`
	Message   string `json:"message,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
}

// AgentResult is the adapter -> control plane response. It only contains URIs
// and summaries, never patches or logs inline.
type AgentResult struct {
	Status    ResultStatus           `json:"status"`
	Summary   string                 `json:"summary,omitempty"`
	Artifacts map[string]ArtifactRef `json:"artifacts,omitempty"`
	Usage     Usage                  `json:"usage,omitempty"`
	Agent     AgentInfo              `json:"agent,omitempty"`
	Checksums map[string]string      `json:"checksums,omitempty"`
	Error     *ResultError           `json:"error,omitempty"`
}

// TaskAccepted is returned by POST /v1/tasks.
type TaskAccepted struct {
	TaskID string    `json:"taskId"`
	Status JobStatus `json:"status"`
}

// Job is the adapter's view of one asynchronous task.
type Job struct {
	TaskID    string       `json:"taskId"`
	Status    JobStatus    `json:"status"`
	Result    *AgentResult `json:"result,omitempty"`
	Error     string       `json:"error,omitempty"`
	CreatedAt time.Time    `json:"createdAt"`
	UpdatedAt time.Time    `json:"updatedAt"`
}

// Validate checks the minimum fields needed to route a task. Business-specific
// validation lives in the runtime adapter.
func (e TaskEnvelope) Validate() error {
	if strings.TrimSpace(e.TaskID) == "" {
		return fmt.Errorf("taskId is required")
	}
	switch e.Kind {
	case KindIssueCoding, KindPullRequestReview, KindIncidentInvestigate:
	default:
		return fmt.Errorf("unsupported task kind %q", e.Kind)
	}
	if strings.TrimSpace(e.Repo.FullName) == "" && e.Kind != KindIncidentInvestigate {
		return fmt.Errorf("repo.fullName is required for kind %s", e.Kind)
	}
	if e.Budget.MaxWallSeconds < 0 || e.Budget.MaxTokens < 0 || e.Budget.MaxCostUSD < 0 {
		return fmt.Errorf("budget values must not be negative")
	}
	return nil
}

// Validate checks that a result uses a known terminal status.
func (r AgentResult) Validate() error {
	switch r.Status {
	case ResultSucceeded, ResultFailed, ResultCancelled:
		return nil
	default:
		return fmt.Errorf("invalid agent result status %q", r.Status)
	}
}

// NewIssueEnvelope builds the P0.5 coding-task envelope from the webhook input.
// Defaults mirror docs/tech-selection.md §8; later phases can load per-repo
// profiles from Postgres.
func NewIssueEnvelope(in IssueOpened) TaskEnvelope {
	taskID := in.TaskID
	if taskID == "" {
		taskID = in.DeliveryID
	}
	return TaskEnvelope{
		TaskID:       taskID,
		DeliveryID:   in.DeliveryID,
		Kind:         KindIssueCoding,
		Repo:         RepoRef{FullName: in.Repository},
		Instruction:  in.IssueTitle,
		AgentProfile: "coding/default@2026-12",
		Budget: Budget{
			MaxTokens:      200000,
			MaxWallSeconds: 2700,
			MaxCostUSD:     3.0,
		},
		ToolPolicy:     "patch-only",
		ArtifactPrefix: "tasks/" + taskID + "/",
	}
}
