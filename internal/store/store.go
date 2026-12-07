// Package store persists the delivery ledger and other control-plane state.
//
// The ledger exists because Temporal only retains closed workflows for the
// namespace retention window. A delivery replayed after that window would be
// accepted again; the unique delivery_id here makes dedupe permanent.
package store

import (
	"context"
	"errors"
	"time"
)

// DeliveryStatus is the lifecycle of one GitHub delivery.
type DeliveryStatus string

const (
	DeliveryReceived  DeliveryStatus = "received"
	DeliveryStarted   DeliveryStatus = "started"
	DeliveryCompleted DeliveryStatus = "completed"
	DeliveryFailed    DeliveryStatus = "failed"
)

// ErrNotFound is returned when a delivery ID is not in the ledger.
var ErrNotFound = errors.New("delivery not found")

// Delivery is one row in github_deliveries.
type Delivery struct {
	DeliveryID  string
	EventType   string
	Repository  string
	IssueNumber int
	Status      DeliveryStatus
	WorkflowID  string
	RunID       string
	Attempts    int
	LastError   string
	LeaseUntil  *time.Time
	ReceivedAt  time.Time
	UpdatedAt   time.Time
	CompletedAt *time.Time
}

// Claim is a request to take ownership of a delivery. A handler claims before
// calling Temporal; if the process crashes, the lease expires and a retry can
// claim it again.
type Claim struct {
	DeliveryID  string
	EventType   string
	Repository  string
	IssueNumber int
	Lease       time.Duration
}

// ClaimResult reports whether the caller owns the delivery.
type ClaimResult struct {
	Delivery  *Delivery
	Duplicate bool
}

// DeliveryStore is the ledger port used by the webhook handler, the workflow
// completion activity and the readiness probe.
type DeliveryStore interface {
	Claim(ctx context.Context, c Claim) (ClaimResult, error)
	MarkStarted(ctx context.Context, deliveryID, workflowID, runID string) error
	MarkFailed(ctx context.Context, deliveryID string, cause error) error
	MarkCompleted(ctx context.Context, deliveryID string) error
	Get(ctx context.Context, deliveryID string) (*Delivery, error)
	Ping(ctx context.Context) error
}
