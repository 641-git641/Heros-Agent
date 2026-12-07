package githubwebhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/641-git641/Hero-Agent/internal/store"
	"github.com/641-git641/Hero-Agent/internal/task"
)

const testSecret = "test-webhook-secret"

type fakeStarter struct {
	calls   []task.IssueOpened
	outcome task.StartOutcome
	err     error
}

func (f *fakeStarter) StartIssueTask(_ context.Context, in task.IssueOpened) (task.StartOutcome, error) {
	f.calls = append(f.calls, in)
	if f.err != nil {
		return task.StartOutcome{}, f.err
	}
	out := f.outcome
	if out.WorkflowID == "" {
		id, err := task.IssueWorkflowID(in.DeliveryID)
		if err != nil {
			return task.StartOutcome{}, err
		}
		out.WorkflowID = id
	}
	return out, nil
}

const openedIssuePayload = `{
  "action": "opened",
  "issue": {
    "number": 42,
    "title": "Add a control plane",
    "html_url": "https://github.com/acme/demo/issues/42"
  },
  "repository": {"full_name": "acme/demo"},
  "sender": {"login": "octocat"}
}`

func newSignedRequest(t *testing.T, secret, event, delivery, body string, signatureOverride string) *http.Request {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/webhooks/github", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if event != "" {
		req.Header.Set("X-GitHub-Event", event)
	}
	if delivery != "" {
		req.Header.Set("X-GitHub-Delivery", delivery)
	}

	sig := signatureOverride
	if sig == "" {
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(body))
		sig = "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}
	if sig != "-" {
		req.Header.Set("X-Hub-Signature-256", sig)
	}
	return req
}

func doRequest(t *testing.T, starter IssueStarter, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	return doRequestWithStore(t, starter, nil, req)
}

func doRequestWithStore(t *testing.T, starter IssueStarter, deliveries store.DeliveryStore, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewWebhookRouter(RouterOptions{
		Secret:     testSecret,
		Starter:    starter,
		Logger:     logger,
		Deliveries: deliveries,
	})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response body %q: %v", rec.Body.String(), err)
	}
	return body
}

func TestIssuesOpenedStartsWorkflow(t *testing.T) {
	t.Parallel()

	starter := &fakeStarter{}
	rec := doRequest(t, starter, newSignedRequest(t, testSecret, "issues", "delivery-1", openedIssuePayload, ""))

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	if len(starter.calls) != 1 {
		t.Fatalf("starter calls = %d, want 1", len(starter.calls))
	}

	got := starter.calls[0]
	if got.DeliveryID != "delivery-1" {
		t.Errorf("delivery id = %q, want delivery-1", got.DeliveryID)
	}
	if got.Repository != "acme/demo" {
		t.Errorf("repository = %q, want acme/demo", got.Repository)
	}
	if got.IssueNumber != 42 {
		t.Errorf("issue number = %d, want 42", got.IssueNumber)
	}
	if got.IssueTitle != "Add a control plane" {
		t.Errorf("issue title = %q", got.IssueTitle)
	}
	if got.IssueURL != "https://github.com/acme/demo/issues/42" {
		t.Errorf("issue url = %q", got.IssueURL)
	}
	if got.Sender != "octocat" {
		t.Errorf("sender = %q, want octocat", got.Sender)
	}

	body := decodeBody(t, rec)
	if body["status"] != "started" {
		t.Errorf("status body = %v, want started", body["status"])
	}
	if body["workflowId"] != "gh-issues-opened-delivery-1" {
		t.Errorf("workflowId = %v", body["workflowId"])
	}
}

func TestInvalidSignatureIsRejected(t *testing.T) {
	t.Parallel()

	starter := &fakeStarter{}
	rec := doRequest(t, starter, newSignedRequest(t, testSecret, "issues", "delivery-1", openedIssuePayload, "sha256=deadbeef"))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if len(starter.calls) != 0 {
		t.Fatalf("starter must not be called for an invalid signature, got %d calls", len(starter.calls))
	}
}

func TestMissingSignatureIsRejected(t *testing.T) {
	t.Parallel()

	starter := &fakeStarter{}
	rec := doRequest(t, starter, newSignedRequest(t, testSecret, "issues", "delivery-1", openedIssuePayload, "-"))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if len(starter.calls) != 0 {
		t.Fatalf("starter must not be called without a signature, got %d calls", len(starter.calls))
	}
}

func TestMissingDeliveryIDIsRejected(t *testing.T) {
	t.Parallel()

	starter := &fakeStarter{}
	rec := doRequest(t, starter, newSignedRequest(t, testSecret, "issues", "", openedIssuePayload, ""))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	if len(starter.calls) != 0 {
		t.Fatalf("starter must not be called without a delivery ID, got %d calls", len(starter.calls))
	}
}

func TestUnsupportedActionIsIgnored(t *testing.T) {
	t.Parallel()

	payload := strings.Replace(openedIssuePayload, `"action": "opened"`, `"action": "closed"`, 1)
	starter := &fakeStarter{}
	rec := doRequest(t, starter, newSignedRequest(t, testSecret, "issues", "delivery-2", payload, ""))

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusAccepted)
	}
	if len(starter.calls) != 0 {
		t.Fatalf("starter calls = %d, want 0", len(starter.calls))
	}
	if body := decodeBody(t, rec); body["status"] != "ignored" {
		t.Errorf("status body = %v, want ignored", body["status"])
	}
}

func TestUnsupportedEventIsAcceptedWithoutStart(t *testing.T) {
	t.Parallel()

	starter := &fakeStarter{}
	rec := doRequest(t, starter, newSignedRequest(t, testSecret, "push", "delivery-3", `{"ref":"refs/heads/main"}`, ""))

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusAccepted)
	}
	if len(starter.calls) != 0 {
		t.Fatalf("starter calls = %d, want 0", len(starter.calls))
	}
}

func TestDuplicateDeliveryReportsSuccess(t *testing.T) {
	t.Parallel()

	starter := &fakeStarter{outcome: task.StartOutcome{
		WorkflowID: "gh-issues-opened-delivery-4",
		Duplicate:  true,
	}}
	rec := doRequest(t, starter, newSignedRequest(t, testSecret, "issues", "delivery-4", openedIssuePayload, ""))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := decodeBody(t, rec)
	if body["status"] != "duplicate" {
		t.Errorf("status body = %v, want duplicate", body["status"])
	}
	if body["workflowId"] != "gh-issues-opened-delivery-4" {
		t.Errorf("workflowId = %v", body["workflowId"])
	}
}

func TestTemporalFailureReturnsServerError(t *testing.T) {
	t.Parallel()

	starter := &fakeStarter{err: errors.New("temporal unavailable")}
	rec := doRequest(t, starter, newSignedRequest(t, testSecret, "issues", "delivery-5", openedIssuePayload, ""))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d (GitHub must retry)", rec.Code, http.StatusInternalServerError)
	}
	if len(starter.calls) != 1 {
		t.Fatalf("starter calls = %d, want 1", len(starter.calls))
	}
}

func TestMalformedPayloadIsRejected(t *testing.T) {
	t.Parallel()

	starter := &fakeStarter{}
	rec := doRequest(t, starter, newSignedRequest(t, testSecret, "issues", "delivery-6", `{"action":`, ""))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if len(starter.calls) != 0 {
		t.Fatalf("starter calls = %d, want 0", len(starter.calls))
	}
}

type fakeStore struct {
	claim     store.ClaimResult
	claimErr  error
	claimed   []store.Claim
	started   []string
	failed    []string
	completed []string
}

func (f *fakeStore) Claim(_ context.Context, c store.Claim) (store.ClaimResult, error) {
	f.claimed = append(f.claimed, c)
	return f.claim, f.claimErr
}

func (f *fakeStore) MarkStarted(_ context.Context, deliveryID, workflowID, runID string) error {
	f.started = append(f.started, deliveryID+"|"+workflowID+"|"+runID)
	return nil
}

func (f *fakeStore) MarkFailed(_ context.Context, deliveryID string, _ error) error {
	f.failed = append(f.failed, deliveryID)
	return nil
}

func (f *fakeStore) MarkCompleted(_ context.Context, deliveryID string) error {
	f.completed = append(f.completed, deliveryID)
	return nil
}

func (f *fakeStore) Get(context.Context, string) (*store.Delivery, error) {
	return nil, store.ErrNotFound
}

func (f *fakeStore) Ping(context.Context) error { return nil }

func TestLedgerDuplicateSkipsTemporal(t *testing.T) {
	t.Parallel()

	fs := &fakeStore{claim: store.ClaimResult{
		Duplicate: true,
		Delivery:  &store.Delivery{WorkflowID: "gh-issues-opened-delivery-7"},
	}}
	starter := &fakeStarter{}
	rec := doRequestWithStore(t, starter, fs, newSignedRequest(t, testSecret, "issues", "delivery-7", openedIssuePayload, ""))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	if len(starter.calls) != 0 {
		t.Fatalf("starter calls = %d, want 0 for a ledger duplicate", len(starter.calls))
	}
	body := decodeBody(t, rec)
	if body["status"] != "duplicate" {
		t.Errorf("status body = %v, want duplicate", body["status"])
	}
	if body["workflowId"] != "gh-issues-opened-delivery-7" {
		t.Errorf("workflowId = %v", body["workflowId"])
	}
}

func TestLedgerInFlightReturnsRetry(t *testing.T) {
	t.Parallel()

	fs := &fakeStore{claim: store.ClaimResult{
		Duplicate: true,
		Delivery:  &store.Delivery{Status: store.DeliveryReceived},
	}}
	starter := &fakeStarter{}
	rec := doRequestWithStore(t, starter, fs, newSignedRequest(t, testSecret, "issues", "delivery-7b", openedIssuePayload, ""))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
	if len(starter.calls) != 0 {
		t.Fatalf("starter calls = %d, want 0 for an in-flight delivery", len(starter.calls))
	}
	if body := decodeBody(t, rec); body["status"] != "in_flight" {
		t.Errorf("status body = %v, want in_flight", body["status"])
	}
}

func TestLedgerClaimFailureReturnsServerError(t *testing.T) {
	t.Parallel()

	fs := &fakeStore{claimErr: errors.New("database unavailable")}
	starter := &fakeStarter{}
	rec := doRequestWithStore(t, starter, fs, newSignedRequest(t, testSecret, "issues", "delivery-8", openedIssuePayload, ""))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if len(starter.calls) != 0 {
		t.Fatalf("starter calls = %d, want 0 when the ledger cannot be claimed", len(starter.calls))
	}
}

func TestLedgerMarksStartedAfterTemporalAccept(t *testing.T) {
	t.Parallel()

	fs := &fakeStore{claim: store.ClaimResult{Delivery: &store.Delivery{Status: store.DeliveryReceived}}}
	starter := &fakeStarter{}
	rec := doRequestWithStore(t, starter, fs, newSignedRequest(t, testSecret, "issues", "delivery-9", openedIssuePayload, ""))

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	if len(fs.started) != 1 {
		t.Fatalf("MarkStarted calls = %d, want 1", len(fs.started))
	}
	if !strings.Contains(fs.started[0], "delivery-9|gh-issues-opened-delivery-9") {
		t.Errorf("MarkStarted arg = %q", fs.started[0])
	}
}

func TestLedgerMarksFailedWhenTemporalRejects(t *testing.T) {
	t.Parallel()

	fs := &fakeStore{claim: store.ClaimResult{Delivery: &store.Delivery{Status: store.DeliveryReceived}}}
	starter := &fakeStarter{err: errors.New("temporal unavailable")}
	rec := doRequestWithStore(t, starter, fs, newSignedRequest(t, testSecret, "issues", "delivery-10", openedIssuePayload, ""))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if len(fs.failed) != 1 || fs.failed[0] != "delivery-10" {
		t.Fatalf("MarkFailed calls = %v, want [delivery-10]", fs.failed)
	}
}
