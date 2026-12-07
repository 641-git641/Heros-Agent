// Package agentruntime is the data-plane adapter: it accepts a TaskEnvelope,
// runs it through a Runtime (echo now, OpenHands/OCR later) and exposes an
// asynchronous job API to the control plane.
package agentruntime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/641-git641/Hero-Agent/internal/task"
)

// ErrTaskNotFound is returned for an unknown task ID.
var ErrTaskNotFound = errors.New("task not found")

// ValidationError marks a bad request (HTTP 400) as opposed to an internal
// adapter failure (HTTP 500).
type ValidationError struct{ Err error }

func (e ValidationError) Error() string { return e.Err.Error() }
func (e ValidationError) Unwrap() error { return e.Err }

// Runtime executes one task. Implementations must respect ctx cancellation.
type Runtime interface {
	Run(ctx context.Context, in task.TaskEnvelope) (task.AgentResult, error)
	Cancel(ctx context.Context, taskID string) error
}

// Service owns the in-memory job table. P0.5 deliberately keeps it simple: the
// control plane's Temporal activity is the durable retry layer. P1 can add a
// durable job store if the adapter needs to survive restarts.
type Service struct {
	runtime Runtime
	timeout time.Duration

	mu   sync.Mutex
	jobs map[string]*job
	now  func() time.Time
}

type job struct {
	taskID    string
	status    task.JobStatus
	result    *task.AgentResult
	err       string
	createdAt time.Time
	updatedAt time.Time
	cancel    context.CancelFunc
}

// NewService returns a job service. A zero timeout means no adapter-side
// wall-clock limit (Temporal still bounds the activity).
func NewService(runtime Runtime, timeout time.Duration) *Service {
	return &Service{
		runtime: runtime,
		timeout: timeout,
		jobs:    make(map[string]*job),
		now:     time.Now,
	}
}

// Submit is idempotent by task ID: a retried POST returns the existing job
// instead of starting a second run.
func (s *Service) Submit(_ context.Context, in task.TaskEnvelope) (task.TaskAccepted, error) {
	if err := in.Validate(); err != nil {
		return task.TaskAccepted{}, ValidationError{Err: err}
	}

	s.mu.Lock()
	if existing, ok := s.jobs[in.TaskID]; ok {
		out := task.TaskAccepted{TaskID: existing.taskID, Status: existing.status}
		s.mu.Unlock()
		return out, nil
	}

	base := context.Background()
	var (
		ctx    context.Context
		cancel context.CancelFunc
	)
	if s.timeout > 0 {
		ctx, cancel = context.WithTimeout(base, s.timeout)
	} else {
		ctx, cancel = context.WithCancel(base)
	}

	now := s.now()
	j := &job{
		taskID:    in.TaskID,
		status:    task.JobQueued,
		createdAt: now,
		updatedAt: now,
		cancel:    cancel,
	}
	s.jobs[in.TaskID] = j
	s.mu.Unlock()

	go s.run(ctx, j, in)
	return task.TaskAccepted{TaskID: j.taskID, Status: task.JobQueued}, nil
}

func (s *Service) run(ctx context.Context, j *job, in task.TaskEnvelope) {
	defer func() {
		// The timeout/cancel context is always released after the run.
		if j.cancel != nil {
			j.cancel()
		}
	}()

	s.mu.Lock()
	if j.status == task.JobCancelled {
		s.mu.Unlock()
		return
	}
	j.status = task.JobRunning
	j.updatedAt = s.now()
	s.mu.Unlock()

	result, err := s.runtime.Run(ctx, in)

	s.mu.Lock()
	defer s.mu.Unlock()

	// Cancel() may have won the race; keep the terminal cancelled state.
	if j.status == task.JobCancelled {
		return
	}

	switch {
	case err != nil:
		j.err = err.Error()
		if errors.Is(err, context.Canceled) {
			j.status = task.JobCancelled
		} else {
			j.status = task.JobFailed
		}
	case result.Validate() != nil:
		j.err = result.Validate().Error()
		j.status = task.JobFailed
	default:
		j.result = &result
		switch result.Status {
		case task.ResultSucceeded:
			j.status = task.JobSucceeded
		case task.ResultFailed:
			j.status = task.JobFailed
		case task.ResultCancelled:
			j.status = task.JobCancelled
		}
	}
	j.updatedAt = s.now()
}

// Get returns a snapshot of one job.
func (s *Service) Get(taskID string) (task.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	j, ok := s.jobs[taskID]
	if !ok {
		return task.Job{}, ErrTaskNotFound
	}
	return snapshot(j), nil
}

// Cancel asks the runtime to stop a task and marks it cancelled immediately so
// a polling activity sees the terminal state without waiting for the runtime.
func (s *Service) Cancel(ctx context.Context, taskID string) (task.Job, error) {
	s.mu.Lock()
	j, ok := s.jobs[taskID]
	if !ok {
		s.mu.Unlock()
		return task.Job{}, ErrTaskNotFound
	}
	if j.status == task.JobSucceeded || j.status == task.JobFailed || j.status == task.JobCancelled {
		out := snapshot(j)
		s.mu.Unlock()
		return out, nil
	}
	if j.cancel != nil {
		j.cancel()
	}
	j.status = task.JobCancelled
	j.updatedAt = s.now()
	out := snapshot(j)
	s.mu.Unlock()

	if err := s.runtime.Cancel(ctx, taskID); err != nil {
		return out, fmt.Errorf("cancel task %s: %w", taskID, err)
	}
	return out, nil
}

// Close cancels every non-terminal job. It is called during shutdown.
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.status == task.JobQueued || j.status == task.JobRunning {
			if j.cancel != nil {
				j.cancel()
			}
			j.status = task.JobCancelled
			j.updatedAt = s.now()
		}
	}
}

func snapshot(j *job) task.Job {
	out := task.Job{
		TaskID:    j.taskID,
		Status:    j.status,
		Error:     j.err,
		CreatedAt: j.createdAt,
		UpdatedAt: j.updatedAt,
	}
	if j.result != nil {
		result := *j.result
		out.Result = &result
	}
	return out
}
