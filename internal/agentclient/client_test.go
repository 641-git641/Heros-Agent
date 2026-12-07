package agentclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/641-git641/Hero-Agent/internal/task"
)

func TestSubmitGetCancel(t *testing.T) {
	t.Parallel()

	var sawAuth bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		sawAuth = true
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/tasks":
			var in task.TaskEnvelope
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(task.TaskAccepted{TaskID: in.TaskID, Status: task.JobQueued})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/tasks/t1":
			_ = json.NewEncoder(w).Encode(task.Job{
				TaskID: "t1",
				Status: task.JobSucceeded,
				Result: &task.AgentResult{Status: task.ResultSucceeded, Summary: "ok"},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/tasks/t1":
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(task.Job{TaskID: "t1", Status: task.JobCancelled})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New(srv.URL, "secret")
	accepted, err := c.Submit(context.Background(), task.TaskEnvelope{
		TaskID:      "t1",
		Kind:        task.KindIssueCoding,
		Repo:        task.RepoRef{FullName: "acme/demo"},
		Instruction: "hello",
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if accepted.TaskID != "t1" || accepted.Status != task.JobQueued {
		t.Fatalf("accepted = %+v", accepted)
	}

	job, err := c.Get(context.Background(), "t1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if job.Status != task.JobSucceeded || job.Result == nil {
		t.Fatalf("job = %+v", job)
	}

	cancelled, err := c.Cancel(context.Background(), "t1")
	if err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if cancelled.Status != task.JobCancelled {
		t.Fatalf("cancelled = %+v", cancelled)
	}
	if !sawAuth {
		t.Fatal("server did not receive the bearer token")
	}
}

func TestHTTPError(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := New(srv.URL, "")
	_, err := c.Get(context.Background(), "t1")
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) {
		t.Fatalf("error = %v, want HTTPError", err)
	}
	if httpErr.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d", httpErr.StatusCode)
	}
	if IsNotFound(err) {
		t.Fatal("500 must not be reported as 404")
	}
}

func TestIsNotFound(t *testing.T) {
	t.Parallel()

	err := &HTTPError{StatusCode: http.StatusNotFound}
	if !IsNotFound(err) {
		t.Fatal("expected 404 to be recognized")
	}
}
