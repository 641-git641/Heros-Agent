package agentruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/641-git641/Hero-Agent/internal/task"
)

func testEnvelope(id string) task.TaskEnvelope {
	return task.TaskEnvelope{
		TaskID:      id,
		Kind:        task.KindIssueCoding,
		Repo:        task.RepoRef{FullName: "acme/demo"},
		Instruction: "hello",
	}
}

func waitForStatus(t *testing.T, svc *Service, id string, want task.JobStatus) task.Job {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := svc.Get(id)
		if err != nil {
			t.Fatalf("Get(%s): %v", id, err)
		}
		if job.Status == want {
			return job
		}
		time.Sleep(5 * time.Millisecond)
	}
	job, _ := svc.Get(id)
	t.Fatalf("status = %s, want %s", job.Status, want)
	return task.Job{}
}

func TestServiceEchoSucceeds(t *testing.T) {
	t.Parallel()

	svc := NewService(EchoRuntime{}, time.Second)
	defer svc.Close()

	accepted, err := svc.Submit(context.Background(), testEnvelope("t1"))
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if accepted.TaskID != "t1" {
		t.Fatalf("task id = %q", accepted.TaskID)
	}

	job := waitForStatus(t, svc, "t1", task.JobSucceeded)
	if job.Result == nil || job.Result.Status != task.ResultSucceeded {
		t.Fatalf("result = %+v", job.Result)
	}
	if job.Result.Summary != "echo: hello" {
		t.Fatalf("summary = %q", job.Result.Summary)
	}
}

type countingRuntime struct {
	mu    sync.Mutex
	calls int
}

func (r *countingRuntime) Run(context.Context, task.TaskEnvelope) (task.AgentResult, error) {
	r.mu.Lock()
	r.calls++
	r.mu.Unlock()
	return task.AgentResult{Status: task.ResultSucceeded, Summary: "ok"}, nil
}

func (r *countingRuntime) Cancel(context.Context, string) error { return nil }

func (r *countingRuntime) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func TestServiceSubmitIsIdempotent(t *testing.T) {
	t.Parallel()

	rt := &countingRuntime{}
	svc := NewService(rt, time.Second)
	defer svc.Close()

	if _, err := svc.Submit(context.Background(), testEnvelope("t2")); err != nil {
		t.Fatalf("first submit: %v", err)
	}
	if _, err := svc.Submit(context.Background(), testEnvelope("t2")); err != nil {
		t.Fatalf("second submit: %v", err)
	}
	waitForStatus(t, svc, "t2", task.JobSucceeded)
	if got := rt.count(); got != 1 {
		t.Fatalf("runtime calls = %d, want 1", got)
	}
}

type blockingRuntime struct {
	started chan struct{}
}

func (r *blockingRuntime) Run(ctx context.Context, _ task.TaskEnvelope) (task.AgentResult, error) {
	close(r.started)
	<-ctx.Done()
	return task.AgentResult{Status: task.ResultCancelled, Summary: "cancelled"}, ctx.Err()
}

func (r *blockingRuntime) Cancel(context.Context, string) error { return nil }

func TestServiceCancel(t *testing.T) {
	t.Parallel()

	rt := &blockingRuntime{started: make(chan struct{})}
	svc := NewService(rt, 5*time.Second)
	defer svc.Close()

	if _, err := svc.Submit(context.Background(), testEnvelope("t3")); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	select {
	case <-rt.started:
	case <-time.After(time.Second):
		t.Fatal("runtime did not start")
	}

	job, err := svc.Cancel(context.Background(), "t3")
	if err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if job.Status != task.JobCancelled {
		t.Fatalf("status = %s, want cancelled", job.Status)
	}
	waitForStatus(t, svc, "t3", task.JobCancelled)
}

func TestServiceValidation(t *testing.T) {
	t.Parallel()

	svc := NewService(EchoRuntime{}, time.Second)
	defer svc.Close()

	_, err := svc.Submit(context.Background(), task.TaskEnvelope{})
	var validation ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("Submit error = %v, want ValidationError", err)
	}
}

func TestHTTPAPI(t *testing.T) {
	t.Parallel()

	svc := NewService(EchoRuntime{}, time.Second)
	defer svc.Close()
	srv := httptest.NewServer(NewHTTPHandler(svc, "secret", nil))
	defer srv.Close()

	// Health is intentionally unauthenticated.
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d", resp.StatusCode)
	}

	body, _ := json.Marshal(testEnvelope("http-1"))
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/tasks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	var accepted task.TaskAccepted
	if err := json.NewDecoder(resp.Body).Decode(&accepted); err != nil {
		t.Fatalf("decode accepted: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || accepted.TaskID != "http-1" {
		t.Fatalf("submit status=%d accepted=%+v", resp.StatusCode, accepted)
	}

	waitForStatus(t, svc, "http-1", task.JobSucceeded)

	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/v1/tasks/http-1", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	var job task.Job
	if err := json.NewDecoder(resp.Body).Decode(&job); err != nil {
		t.Fatalf("decode job: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || job.Status != task.JobSucceeded {
		t.Fatalf("get status=%d job=%+v", resp.StatusCode, job)
	}

	req, _ = http.NewRequest(http.MethodDelete, srv.URL+"/v1/tasks/http-1", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("cancel status = %d", resp.StatusCode)
	}
}

func TestHTTPAPIAuth(t *testing.T) {
	t.Parallel()

	svc := NewService(EchoRuntime{}, time.Second)
	defer svc.Close()
	srv := httptest.NewServer(NewHTTPHandler(svc, "secret", nil))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/v1/tasks", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestHTTPAPIValidation(t *testing.T) {
	t.Parallel()

	svc := NewService(EchoRuntime{}, time.Second)
	defer svc.Close()
	srv := httptest.NewServer(NewHTTPHandler(svc, "", nil))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/v1/tasks", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestHTTPAPIUnknownTask(t *testing.T) {
	t.Parallel()

	svc := NewService(EchoRuntime{}, time.Second)
	defer svc.Close()
	srv := httptest.NewServer(NewHTTPHandler(svc, "", nil))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/tasks/missing")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}
