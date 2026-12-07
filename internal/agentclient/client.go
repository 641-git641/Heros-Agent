// Package agentclient is the worker-side HTTP client for the data-plane
// adapter. The adapter API is intentionally small: submit, poll, cancel.
package agentclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/641-git641/Hero-Agent/internal/task"
)

// Client calls the adapter's /v1/tasks API.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New returns a client. The timeout bounds one HTTP call, not the whole task;
// long-running work is polled by the Temporal activity.
func New(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: 30 * time.Second},
	}
}

// NewWithHTTPClient lets tests inject a client.
func NewWithHTTPClient(baseURL, token string, hc *http.Client) *Client {
	c := New(baseURL, token)
	if hc != nil {
		c.http = hc
	}
	return c
}

// Submit starts a task. It is idempotent by TaskID.
func (c *Client) Submit(ctx context.Context, in task.TaskEnvelope) (task.TaskAccepted, error) {
	var out task.TaskAccepted
	if err := c.doJSON(ctx, http.MethodPost, "/v1/tasks", in, &out); err != nil {
		return task.TaskAccepted{}, err
	}
	return out, nil
}

// Get reads the current job state.
func (c *Client) Get(ctx context.Context, taskID string) (task.Job, error) {
	var out task.Job
	path := "/v1/tasks/" + url.PathEscape(taskID)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return task.Job{}, err
	}
	return out, nil
}

// Cancel asks the adapter to stop a task and returns its current state.
func (c *Client) Cancel(ctx context.Context, taskID string) (task.Job, error) {
	var out task.Job
	path := "/v1/tasks/" + url.PathEscape(taskID)
	if err := c.doJSON(ctx, http.MethodDelete, path, nil, &out); err != nil {
		return task.Job{}, err
	}
	return out, nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		encoded, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "heros-worker/0.5")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("call adapter: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read adapter response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &HTTPError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(respBody))}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(respBody, out); err != nil {
		return fmt.Errorf("decode adapter response: %w", err)
	}
	return nil
}

// HTTPError reports a non-2xx adapter response.
type HTTPError struct {
	StatusCode int
	Body       string
}

func (e *HTTPError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("adapter returned HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("adapter returned HTTP %d: %s", e.StatusCode, e.Body)
}

// IsNotFound reports whether err is an adapter 404.
func IsNotFound(err error) bool {
	var httpErr *HTTPError
	return errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusNotFound
}
