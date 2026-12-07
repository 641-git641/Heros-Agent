// Package githubwebhook adapts the vendored go-githubapp event dispatcher to
// the control plane: it verifies GitHub signatures, filters issues.opened and
// starts a Temporal workflow before responding to GitHub.
//
// Business logic lives here, never in third_party/.
package githubwebhook

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/go-github/v90/github"

	"github.com/641-git641/Hero-Agent/internal/store"
	"github.com/641-git641/Hero-Agent/internal/task"
	githubapp "github.com/641-git641/Hero-Agent/third_party/go-githubapp/githubapp"
)

// IssueStarter starts the issues.opened workflow. Implemented by
// internal/temporal.IssueStarter.
type IssueStarter interface {
	StartIssueTask(ctx context.Context, in task.IssueOpened) (task.StartOutcome, error)
}

// IssuesHandler handles GitHub "issues" webhook events.
type IssuesHandler struct {
	Starter IssueStarter
	Logger  *slog.Logger
	// Deliveries is the optional Postgres ledger. When nil, dedupe falls back
	// to Temporal workflow IDs (P0 behavior).
	Deliveries store.DeliveryStore
	// StartTimeout bounds the wait for Temporal acknowledgement. Zero uses
	// defaultStartTimeout.
	StartTimeout time.Duration
	// DeliveryLease bounds how long one request owns a claimed delivery. It
	// must be longer than StartTimeout. Zero uses defaultDeliveryLease.
	DeliveryLease time.Duration
}

const (
	defaultStartTimeout  = 5 * time.Second
	defaultDeliveryLease = time.Minute
)

// Handles reports the GitHub event types this handler subscribes to.
func (h *IssuesHandler) Handles() []string { return []string{"issues"} }

// Handle processes one delivery.
//
// The dispatcher runs handlers synchronously (githubapp.DefaultScheduler), so
// returning nil means Temporal has acknowledged the workflow start and only
// then does GitHub receive a success status. When the starter fails the error
// is propagated to the dispatcher, which answers 5xx and makes GitHub retry;
// dedupe makes that retry safe.
func (h *IssuesHandler) Handle(ctx context.Context, eventType, deliveryID string, payload []byte) error {
	// Fail closed on a missing or unusable delivery ID: without it there is
	// no stable workflow ID and therefore no dedupe.
	if _, err := task.IssueWorkflowID(deliveryID); err != nil {
		return githubapp.ValidationError{EventType: eventType, DeliveryID: deliveryID, Cause: err}
	}

	event, err := github.ParseWebHook(eventType, payload)
	if err != nil {
		return githubapp.ValidationError{
			EventType:  eventType,
			DeliveryID: deliveryID,
			Cause:      fmt.Errorf("parse webhook payload: %w", err),
		}
	}

	issuesEvent, ok := event.(*github.IssuesEvent)
	if !ok {
		return githubapp.ValidationError{
			EventType:  eventType,
			DeliveryID: deliveryID,
			Cause:      fmt.Errorf("unexpected issues payload type %T", event),
		}
	}

	action := issuesEvent.GetAction()
	if action != "opened" {
		h.respond(ctx, http.StatusAccepted, response{
			Status:     "ignored",
			DeliveryID: deliveryID,
			Reason:     fmt.Sprintf("issues action %q is not handled", action),
		})
		return nil
	}

	in := task.IssueOpened{
		TaskID:      deliveryID,
		DeliveryID:  deliveryID,
		Action:      action,
		Repository:  issuesEvent.GetRepo().GetFullName(),
		IssueNumber: issuesEvent.GetIssue().GetNumber(),
		IssueTitle:  issuesEvent.GetIssue().GetTitle(),
		IssueURL:    issuesEvent.GetIssue().GetHTMLURL(),
		Sender:      issuesEvent.GetSender().GetLogin(),
	}

	if h.Deliveries != nil {
		claim, err := h.Deliveries.Claim(ctx, store.Claim{
			DeliveryID:  deliveryID,
			EventType:   eventType,
			Repository:  in.Repository,
			IssueNumber: in.IssueNumber,
			Lease:       h.deliveryLease(),
		})
		if err != nil {
			h.logger().Error("claim delivery failed", "deliveryId", deliveryID, "error", err)
			return fmt.Errorf("claim delivery %s: %w", deliveryID, err)
		}
		if claim.Duplicate {
			// A "received" row with an active lease means another request owns
			// this delivery. Returning 2xx would let GitHub stop retrying even
			// if that request crashes before starting Temporal, so ask GitHub
			// to retry after the lease instead.
			if claim.Delivery != nil && claim.Delivery.Status == store.DeliveryReceived {
				h.logger().Warn("delivery is in flight; asking GitHub to retry",
					"deliveryId", deliveryID,
					"leaseUntil", claim.Delivery.LeaseUntil,
				)
				h.respond(ctx, http.StatusServiceUnavailable, response{
					Status:     "in_flight",
					DeliveryID: deliveryID,
					Reason:     "delivery is already being processed; retry after the lease",
				})
				return nil
			}

			workflowID := ""
			if claim.Delivery != nil {
				workflowID = claim.Delivery.WorkflowID
			}
			if workflowID == "" {
				workflowID, _ = task.IssueWorkflowID(deliveryID)
			}
			h.logger().Info("duplicate delivery ignored by ledger",
				"deliveryId", deliveryID,
				"workflowId", workflowID,
			)
			h.respond(ctx, http.StatusOK, response{
				Status:     "duplicate",
				DeliveryID: deliveryID,
				WorkflowID: workflowID,
			})
			return nil
		}
	}

	startCtx, cancel := context.WithTimeout(ctx, h.startTimeout())
	defer cancel()

	outcome, err := h.Starter.StartIssueTask(startCtx, in)
	if err != nil {
		h.logger().Error("temporal did not accept issue workflow", "deliveryId", deliveryID, "error", err)
		h.markFailed(deliveryID, err)
		return fmt.Errorf("start Temporal workflow for delivery %s: %w", deliveryID, err)
	}

	if err := h.markStarted(deliveryID, outcome); err != nil {
		h.logger().Error("mark delivery started failed", "deliveryId", deliveryID, "error", err)
		return fmt.Errorf("mark delivery %s started: %w", deliveryID, err)
	}

	if outcome.Duplicate {
		// A retried delivery: already accepted once. Report success so GitHub
		// stops retrying; Temporal's history is the source of truth.
		h.logger().Info("duplicate delivery ignored",
			"deliveryId", deliveryID,
			"workflowId", outcome.WorkflowID,
		)
		h.respond(ctx, http.StatusOK, response{
			Status:     "duplicate",
			DeliveryID: deliveryID,
			WorkflowID: outcome.WorkflowID,
		})
		return nil
	}

	h.logger().Info("issue workflow started",
		"deliveryId", deliveryID,
		"workflowId", outcome.WorkflowID,
		"runId", outcome.RunID,
		"repository", in.Repository,
		"issueNumber", in.IssueNumber,
	)
	h.respond(ctx, http.StatusAccepted, response{
		Status:     "started",
		DeliveryID: deliveryID,
		WorkflowID: outcome.WorkflowID,
		RunID:      outcome.RunID,
	})
	return nil
}

func (h *IssuesHandler) startTimeout() time.Duration {
	if h.StartTimeout > 0 {
		return h.StartTimeout
	}
	return defaultStartTimeout
}

func (h *IssuesHandler) deliveryLease() time.Duration {
	if h.DeliveryLease > 0 {
		return h.DeliveryLease
	}
	return defaultDeliveryLease
}

func (h *IssuesHandler) markStarted(deliveryID string, outcome task.StartOutcome) error {
	if h.Deliveries == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return h.Deliveries.MarkStarted(ctx, deliveryID, outcome.WorkflowID, outcome.RunID)
}

func (h *IssuesHandler) markFailed(deliveryID string, cause error) {
	if h.Deliveries == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.Deliveries.MarkFailed(ctx, deliveryID, cause); err != nil {
		h.logger().Error("mark delivery failed", "deliveryId", deliveryID, "error", err)
	}
}

func (h *IssuesHandler) logger() *slog.Logger {
	if h.Logger != nil {
		return h.Logger
	}
	return slog.Default()
}

type response struct {
	Status     string `json:"status"`
	DeliveryID string `json:"deliveryId,omitempty"`
	WorkflowID string `json:"workflowId,omitempty"`
	RunID      string `json:"runId,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// respond registers the body the dispatcher sends once handling completes.
func (h *IssuesHandler) respond(ctx context.Context, status int, body response) {
	githubapp.SetResponder(ctx, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if err := json.NewEncoder(w).Encode(body); err != nil {
			h.logger().Warn("write webhook response failed", "error", err)
		}
	})
}

// RouterOptions configures the webhook HTTP entrypoint.
type RouterOptions struct {
	// Secret is the GitHub App webhook secret. Signature verification lives
	// in the dispatcher (github.ValidatePayload); an empty secret is a
	// configuration error enforced by the caller.
	Secret        string
	Starter       IssueStarter
	Logger        *slog.Logger
	StartTimeout  time.Duration
	Deliveries    store.DeliveryStore
	DeliveryLease time.Duration
}

// NewWebhookRouter returns the http.Handler to mount at /webhooks/github.
func NewWebhookRouter(opts RouterOptions) http.Handler {
	return githubapp.NewEventDispatcher(
		[]githubapp.EventHandler{&IssuesHandler{
			Starter:       opts.Starter,
			Logger:        opts.Logger,
			StartTimeout:  opts.StartTimeout,
			Deliveries:    opts.Deliveries,
			DeliveryLease: opts.DeliveryLease,
		}},
		opts.Secret,
	)
}
