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

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewWebhookRouter(RouterOptions{
		Secret:  testSecret,
		Starter: starter,
		Logger:  logger,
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
