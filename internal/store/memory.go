package store

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// MemoryStore is an in-process ledger for unit tests and for running the
// control plane without Postgres. It is NOT durable: a restart loses dedupe,
// so production must use PostgresStore.
type MemoryStore struct {
	mu         sync.Mutex
	deliveries map[string]*Delivery
	now        func() time.Time
}

// NewMemoryStore returns an empty in-memory ledger.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		deliveries: make(map[string]*Delivery),
		now:        time.Now,
	}
}

func (m *MemoryStore) Claim(_ context.Context, c Claim) (ClaimResult, error) {
	if c.DeliveryID == "" {
		return ClaimResult{}, fmt.Errorf("delivery id is required")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	existing, ok := m.deliveries[c.DeliveryID]
	if !ok {
		d := &Delivery{
			DeliveryID:  c.DeliveryID,
			EventType:   c.EventType,
			Repository:  c.Repository,
			IssueNumber: c.IssueNumber,
			Status:      DeliveryReceived,
			Attempts:    1,
			ReceivedAt:  now,
			UpdatedAt:   now,
		}
		if c.Lease > 0 {
			lease := now.Add(c.Lease)
			d.LeaseUntil = &lease
		}
		m.deliveries[c.DeliveryID] = d
		return ClaimResult{Delivery: cloneDelivery(d)}, nil
	}

	reclaimable := (existing.Status == DeliveryReceived || existing.Status == DeliveryFailed) &&
		(existing.LeaseUntil == nil || existing.LeaseUntil.Before(now))
	if reclaimable {
		existing.Status = DeliveryReceived
		existing.Attempts++
		existing.LastError = ""
		existing.UpdatedAt = now
		if c.Lease > 0 {
			lease := now.Add(c.Lease)
			existing.LeaseUntil = &lease
		} else {
			existing.LeaseUntil = nil
		}
		return ClaimResult{Delivery: cloneDelivery(existing)}, nil
	}

	return ClaimResult{Delivery: cloneDelivery(existing), Duplicate: true}, nil
}

func (m *MemoryStore) MarkStarted(_ context.Context, deliveryID, workflowID, runID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	d, ok := m.deliveries[deliveryID]
	if !ok {
		return ErrNotFound
	}
	if d.Status == DeliveryCompleted {
		return nil
	}
	d.Status = DeliveryStarted
	d.WorkflowID = workflowID
	d.RunID = runID
	d.LeaseUntil = nil
	d.LastError = ""
	d.UpdatedAt = m.now()
	return nil
}

func (m *MemoryStore) MarkFailed(_ context.Context, deliveryID string, cause error) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	d, ok := m.deliveries[deliveryID]
	if !ok {
		return ErrNotFound
	}
	if d.Status == DeliveryCompleted {
		return nil
	}
	d.Status = DeliveryFailed
	d.LeaseUntil = nil
	if cause != nil {
		d.LastError = cause.Error()
	}
	d.UpdatedAt = m.now()
	return nil
}

func (m *MemoryStore) MarkCompleted(_ context.Context, deliveryID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	d, ok := m.deliveries[deliveryID]
	if !ok {
		return ErrNotFound
	}
	now := m.now()
	d.Status = DeliveryCompleted
	d.LeaseUntil = nil
	d.UpdatedAt = now
	d.CompletedAt = &now
	return nil
}

func (m *MemoryStore) Get(_ context.Context, deliveryID string) (*Delivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	d, ok := m.deliveries[deliveryID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneDelivery(d), nil
}

func (m *MemoryStore) Ping(context.Context) error { return nil }

func cloneDelivery(d *Delivery) *Delivery {
	out := *d
	if d.LeaseUntil != nil {
		lease := *d.LeaseUntil
		out.LeaseUntil = &lease
	}
	if d.CompletedAt != nil {
		completed := *d.CompletedAt
		out.CompletedAt = &completed
	}
	return &out
}
