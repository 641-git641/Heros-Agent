package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMemoryClaimAndDuplicate(t *testing.T) {
	t.Parallel()

	s := NewMemoryStore()
	ctx := context.Background()
	c := Claim{DeliveryID: "d1", EventType: "issues", Repository: "acme/demo", IssueNumber: 1, Lease: time.Minute}

	first, err := s.Claim(ctx, c)
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if first.Duplicate {
		t.Fatal("first claim must not be a duplicate")
	}
	if first.Delivery.Status != DeliveryReceived || first.Delivery.Attempts != 1 {
		t.Fatalf("first delivery = %+v", first.Delivery)
	}

	second, err := s.Claim(ctx, c)
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if !second.Duplicate {
		t.Fatal("second claim must be a duplicate while the lease is active")
	}

	if err := s.MarkStarted(ctx, "d1", "wf-1", "run-1"); err != nil {
		t.Fatalf("mark started: %v", err)
	}
	third, err := s.Claim(ctx, c)
	if err != nil {
		t.Fatalf("third claim: %v", err)
	}
	if !third.Duplicate {
		t.Fatal("started delivery must be a duplicate")
	}

	if err := s.MarkCompleted(ctx, "d1"); err != nil {
		t.Fatalf("mark completed: %v", err)
	}
	fourth, err := s.Claim(ctx, c)
	if err != nil {
		t.Fatalf("fourth claim: %v", err)
	}
	if !fourth.Duplicate {
		t.Fatal("completed delivery must be a duplicate")
	}
	if fourth.Delivery.Status != DeliveryCompleted {
		t.Fatalf("status = %s, want completed", fourth.Delivery.Status)
	}
}

func TestMemoryReclaimAfterLeaseExpiry(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	s := NewMemoryStore()
	s.now = func() time.Time { return now }
	ctx := context.Background()
	c := Claim{DeliveryID: "d2", EventType: "issues", Lease: time.Minute}

	if _, err := s.Claim(ctx, c); err != nil {
		t.Fatalf("claim: %v", err)
	}

	now = now.Add(2 * time.Minute)
	again, err := s.Claim(ctx, c)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if again.Duplicate {
		t.Fatal("expired lease must be reclaimable")
	}
	if again.Delivery.Attempts != 2 {
		t.Fatalf("attempts = %d, want 2", again.Delivery.Attempts)
	}
}

func TestMemoryFailedDeliveryCanRetry(t *testing.T) {
	t.Parallel()

	s := NewMemoryStore()
	ctx := context.Background()
	c := Claim{DeliveryID: "d3", EventType: "issues", Lease: time.Minute}

	if _, err := s.Claim(ctx, c); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := s.MarkFailed(ctx, "d3", errors.New("temporal down")); err != nil {
		t.Fatalf("mark failed: %v", err)
	}

	retry, err := s.Claim(ctx, c)
	if err != nil {
		t.Fatalf("retry claim: %v", err)
	}
	if retry.Duplicate {
		t.Fatal("failed delivery must be reclaimable")
	}
	if retry.Delivery.LastError != "" {
		t.Fatalf("last error = %q, want empty after reclaim", retry.Delivery.LastError)
	}
}

func TestMemoryCompletedCannotBeDowngraded(t *testing.T) {
	t.Parallel()

	s := NewMemoryStore()
	ctx := context.Background()
	if _, err := s.Claim(ctx, Claim{DeliveryID: "d4", EventType: "issues", Lease: time.Minute}); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := s.MarkCompleted(ctx, "d4"); err != nil {
		t.Fatalf("mark completed: %v", err)
	}
	if err := s.MarkStarted(ctx, "d4", "wf", "run"); err != nil {
		t.Fatalf("mark started after completed: %v", err)
	}
	got, err := s.Get(ctx, "d4")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status != DeliveryCompleted {
		t.Fatalf("status = %s, want completed", got.Status)
	}
}

func TestMemoryUnknownDelivery(t *testing.T) {
	t.Parallel()

	s := NewMemoryStore()
	if _, err := s.Get(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get error = %v, want ErrNotFound", err)
	}
	if err := s.MarkCompleted(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkCompleted error = %v, want ErrNotFound", err)
	}
}
