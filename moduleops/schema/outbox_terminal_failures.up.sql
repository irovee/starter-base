CREATE TABLE IF NOT EXISTS outbox_terminal_failures (
    id uuid PRIMARY KEY,
    module_name text NOT NULL,
    tenant_id uuid NOT NULL,
    outbox_id text NOT NULL,
    event_id text NOT NULL,
    event_type text NOT NULL,
    event_version integer NOT NULL CHECK (event_version > 0),
    aggregate_id text NOT NULL DEFAULT '',
    attempt integer NOT NULL CHECK (attempt > 0),
    error_digest char(64) NOT NULL CHECK (error_digest ~ '^[0-9a-f]{64}$'),
    failed_at timestamptz NOT NULL,
    reconciliation_event_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (module_name, outbox_id)
);
CREATE INDEX IF NOT EXISTS idx_outbox_terminal_failures_tenant ON outbox_terminal_failures (tenant_id, failed_at, id);
CREATE INDEX IF NOT EXISTS idx_outbox_terminal_failures_failed_at ON outbox_terminal_failures (failed_at, id);
CREATE INDEX IF NOT EXISTS idx_outbox_terminal_failures_created_at ON outbox_terminal_failures (created_at, id);
