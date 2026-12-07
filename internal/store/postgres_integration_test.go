package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPostgresLedgerIntegration(t *testing.T) {
	databaseURL := os.Getenv("HERO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set HERO_TEST_DATABASE_URL to run the Postgres ledger integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if err := Migrate(ctx, databaseURL); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	s, err := NewPostgres(ctx, databaseURL)
	if err != nil {
		t.Fatalf("NewPostgres: %v", err)
	}
	defer s.Close()

	deliveryID := "test-" + uuid.NewString()
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = s.pool.Exec(cleanupCtx, `DELETE FROM github_deliveries WHERE delivery_id = $1`, deliveryID)
	})

	claim := Claim{
		DeliveryID:  deliveryID,
		EventType:   "issues",
		Repository:  "acme/demo",
		IssueNumber: 1,
		Lease:       time.Minute,
	}
	first, err := s.Claim(ctx, claim)
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if first.Duplicate || first.Delivery.Status != DeliveryReceived {
		t.Fatalf("first claim = %+v", first)
	}

	second, err := s.Claim(ctx, claim)
	if err != nil {
		t.Fatalf("second Claim: %v", err)
	}
	if !second.Duplicate {
		t.Fatal("active lease must be reported as a duplicate")
	}

	if err := s.MarkStarted(ctx, deliveryID, "wf-1", "run-1"); err != nil {
		t.Fatalf("MarkStarted: %v", err)
	}
	got, err := s.Get(ctx, deliveryID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != DeliveryStarted || got.WorkflowID != "wf-1" || got.RunID != "run-1" {
		t.Fatalf("started delivery = %+v", got)
	}

	if err := s.MarkCompleted(ctx, deliveryID); err != nil {
		t.Fatalf("MarkCompleted: %v", err)
	}
	after, err := s.Claim(ctx, claim)
	if err != nil {
		t.Fatalf("claim after completion: %v", err)
	}
	if !after.Duplicate || after.Delivery.Status != DeliveryCompleted {
		t.Fatalf("completed claim = %+v", after)
	}
}
