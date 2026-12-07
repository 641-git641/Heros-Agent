-- +goose Up
-- +goose StatementBegin
CREATE TABLE github_deliveries (
    delivery_id  TEXT PRIMARY KEY,
    event_type   TEXT NOT NULL,
    repository   TEXT NOT NULL DEFAULT '',
    issue_number INTEGER NOT NULL DEFAULT 0,
    status       TEXT NOT NULL CHECK (status IN ('received', 'started', 'completed', 'failed')),
    workflow_id  TEXT NOT NULL DEFAULT '',
    run_id       TEXT NOT NULL DEFAULT '',
    attempts     INTEGER NOT NULL DEFAULT 0,
    last_error   TEXT NOT NULL DEFAULT '',
    lease_until  TIMESTAMPTZ,
    received_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ
);

CREATE INDEX github_deliveries_status_lease_idx
    ON github_deliveries (status, lease_until);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE github_deliveries;
-- +goose StatementEnd
