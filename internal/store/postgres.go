package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore is the durable delivery ledger.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgres connects to Postgres and verifies the connection.
func NewPostgres(ctx context.Context, databaseURL string) (*PostgresStore, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	cfg.MaxConns = 10
	cfg.MinConns = 1
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnIdleTime = 15 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}
	s := &PostgresStore{pool: pool}
	if err := s.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return s, nil
}

// NewPostgresWithPool lets tests share a pool.
func NewPostgresWithPool(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *PostgresStore) Close() {
	s.pool.Close()
}

const deliveryColumns = `
	delivery_id, event_type, repository, issue_number, status,
	workflow_id, run_id, attempts, last_error, lease_until,
	received_at, updated_at, completed_at`

func (s *PostgresStore) Claim(ctx context.Context, c Claim) (ClaimResult, error) {
	if c.DeliveryID == "" {
		return ClaimResult{}, fmt.Errorf("delivery id is required")
	}
	leaseUntil := time.Now().Add(c.Lease)

	const claimSQL = `
INSERT INTO github_deliveries
	(delivery_id, event_type, repository, issue_number, status, attempts, lease_until, received_at, updated_at)
VALUES ($1, $2, $3, $4, 'received', 1, $5, now(), now())
ON CONFLICT (delivery_id) DO UPDATE
SET attempts = github_deliveries.attempts + 1,
	status = 'received',
	lease_until = EXCLUDED.lease_until,
	last_error = '',
	updated_at = now()
WHERE github_deliveries.status IN ('received', 'failed')
  AND (github_deliveries.lease_until IS NULL OR github_deliveries.lease_until < now())
RETURNING ` + deliveryColumns

	d, err := scanDelivery(s.pool.QueryRow(ctx, claimSQL,
		c.DeliveryID, c.EventType, c.Repository, c.IssueNumber, leaseUntil,
	))
	if err == nil {
		return ClaimResult{Delivery: d}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ClaimResult{}, fmt.Errorf("claim delivery %s: %w", c.DeliveryID, err)
	}

	// The row exists but is not reclaimable: report it as a duplicate.
	existing, getErr := s.get(ctx, c.DeliveryID)
	if getErr != nil {
		return ClaimResult{}, getErr
	}
	return ClaimResult{Delivery: existing, Duplicate: true}, nil
}

func (s *PostgresStore) MarkStarted(ctx context.Context, deliveryID, workflowID, runID string) error {
	const q = `
UPDATE github_deliveries
SET status = 'started', workflow_id = $2, run_id = $3, lease_until = NULL,
	last_error = '', updated_at = now()
WHERE delivery_id = $1 AND status <> 'completed'`

	tag, err := s.pool.Exec(ctx, q, deliveryID, workflowID, runID)
	if err != nil {
		return fmt.Errorf("mark delivery %s started: %w", deliveryID, err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	return s.explainNoRows(ctx, deliveryID)
}

func (s *PostgresStore) MarkFailed(ctx context.Context, deliveryID string, cause error) error {
	message := ""
	if cause != nil {
		message = cause.Error()
	}
	const q = `
UPDATE github_deliveries
SET status = 'failed', lease_until = NULL, last_error = $2, updated_at = now()
WHERE delivery_id = $1 AND status <> 'completed'`

	tag, err := s.pool.Exec(ctx, q, deliveryID, message)
	if err != nil {
		return fmt.Errorf("mark delivery %s failed: %w", deliveryID, err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	return s.explainNoRows(ctx, deliveryID)
}

func (s *PostgresStore) MarkCompleted(ctx context.Context, deliveryID string) error {
	const q = `
UPDATE github_deliveries
SET status = 'completed', lease_until = NULL, updated_at = now(), completed_at = now()
WHERE delivery_id = $1`

	tag, err := s.pool.Exec(ctx, q, deliveryID)
	if err != nil {
		return fmt.Errorf("mark delivery %s completed: %w", deliveryID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) Get(ctx context.Context, deliveryID string) (*Delivery, error) {
	return s.get(ctx, deliveryID)
}

func (s *PostgresStore) get(ctx context.Context, deliveryID string) (*Delivery, error) {
	q := `SELECT ` + deliveryColumns + ` FROM github_deliveries WHERE delivery_id = $1`
	d, err := scanDelivery(s.pool.QueryRow(ctx, q, deliveryID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get delivery %s: %w", deliveryID, err)
	}
	return d, nil
}

// explainNoRows distinguishes "row is already completed" (a no-op) from a
// missing row. It keeps duplicate webhook retries idempotent.
func (s *PostgresStore) explainNoRows(ctx context.Context, deliveryID string) error {
	d, err := s.get(ctx, deliveryID)
	if err != nil {
		return err
	}
	if d.Status == DeliveryCompleted {
		return nil
	}
	return fmt.Errorf("delivery %s is in status %s, expected received/failed", deliveryID, d.Status)
}

func scanDelivery(row pgx.Row) (*Delivery, error) {
	var (
		d         Delivery
		status    string
		lease     pgtype.Timestamptz
		completed pgtype.Timestamptz
	)
	err := row.Scan(
		&d.DeliveryID, &d.EventType, &d.Repository, &d.IssueNumber, &status,
		&d.WorkflowID, &d.RunID, &d.Attempts, &d.LastError, &lease,
		&d.ReceivedAt, &d.UpdatedAt, &completed,
	)
	if err != nil {
		return nil, err
	}
	d.Status = DeliveryStatus(status)
	if lease.Valid {
		t := lease.Time
		d.LeaseUntil = &t
	}
	if completed.Valid {
		t := completed.Time
		d.CompletedAt = &t
	}
	return &d, nil
}
