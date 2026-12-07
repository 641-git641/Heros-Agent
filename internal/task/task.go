// Package task defines the data contracts shared by the control plane HTTP
// entrypoint, the Temporal workflows and the worker.
//
// The types here are plain data: they must stay serialisable by Temporal's
// default data converter and free of business logic.
package task

import (
	"fmt"
	"regexp"
)

const (
	// TaskQueue is the Temporal task queue polled by cmd/worker.
	TaskQueue = "heros-control"

	// IssueOpenedWorkflowType is the workflow type registered for the
	// issues.opened loop.
	IssueOpenedWorkflowType = "IssueOpenedWorkflow"

	// RecordIssueActivityName is the P0 placeholder activity. It is kept for
	// the historical smoke test and is not used by the P0.5 workflow.
	RecordIssueActivityName = "RecordIssue"

	// RunAgentTaskActivityName dispatches one TaskEnvelope to the data-plane
	// adapter and waits for its terminal result.
	RunAgentTaskActivityName = "RunAgentTask"

	// MarkDeliveryCompletedActivityName finalizes the Postgres ledger entry.
	MarkDeliveryCompletedActivityName = "MarkDeliveryCompleted"

	// issueWorkflowIDPrefix namespaces issue workflows inside the Temporal
	// namespace. Different event types must use different prefixes so that
	// two unrelated events can never share a workflow ID.
	issueWorkflowIDPrefix = "gh-issues-opened-"
)

// Delivery IDs are GitHub's X-GitHub-Delivery header values (UUIDs in
// practice). Restrict them to characters that are safe in a Temporal workflow
// ID and reject everything else instead of silently rewriting the ID.
var deliveryIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// IssueOpened is the Temporal workflow input for a GitHub issues.opened event.
type IssueOpened struct {
	// TaskID is the stable adapter task ID. The handler sets it to the
	// delivery ID for P0.5; later phases may replace it with a UUID.
	TaskID      string `json:"taskId,omitempty"`
	DeliveryID  string `json:"deliveryId"`
	Action      string `json:"action"`
	Repository  string `json:"repository"`
	IssueNumber int    `json:"issueNumber"`
	IssueTitle  string `json:"issueTitle"`
	IssueURL    string `json:"issueUrl"`
	Sender      string `json:"sender"`
}

// IssueResult is the fixed result returned by the P0 activity. Later phases
// replace the activity with sandbox execution and reference artifacts in
// MinIO; the envelope stays the same.
type IssueResult struct {
	Status      string `json:"status"`
	Repository  string `json:"repository"`
	IssueNumber int    `json:"issueNumber"`
	Summary     string `json:"summary"`
	RecordedAt  string `json:"recordedAt"`
}

// StartOutcome reports how a webhook delivery was mapped onto a Temporal
// workflow. Duplicate is true when Temporal rejected the start because the
// delivery had already been processed, which is a success (idempotent replay).
type StartOutcome struct {
	WorkflowID string
	RunID      string
	Duplicate  bool
}

// IssueWorkflowID derives the stable Temporal workflow ID for a delivery.
//
// The ID is a pure function of X-GitHub-Delivery, so a retried delivery maps
// onto the same workflow and Temporal's dedupe policies can reject the replay.
// An empty or malformed delivery ID is an error: the caller must fail closed
// instead of inventing an ID.
func IssueWorkflowID(deliveryID string) (string, error) {
	if !deliveryIDPattern.MatchString(deliveryID) {
		return "", fmt.Errorf("invalid X-GitHub-Delivery %q: must match %s", deliveryID, deliveryIDPattern)
	}
	return issueWorkflowIDPrefix + deliveryID, nil
}
