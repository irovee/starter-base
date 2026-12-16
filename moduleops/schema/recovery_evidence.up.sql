CREATE TABLE IF NOT EXISTS transport_delivery_attempts (
    module_name text NOT NULL, tenant_id uuid NOT NULL, consumer_group text NOT NULL, queue_family text NOT NULL,
    event_id text NOT NULL, envelope_digest char(64) NOT NULL CHECK (envelope_digest ~ '^[0-9a-f]{64}$'),
    payload_digest char(64) NOT NULL CHECK (payload_digest ~ '^[0-9a-f]{64}$'), attempt integer NOT NULL CHECK (attempt BETWEEN 1 AND 5),
    status text NOT NULL CHECK (status IN ('FAILED','DELIVERED','DEAD_LETTERED','SUPERSEDED')),
    error_digest char(64) NOT NULL CHECK (error_digest ~ '^[0-9a-f]{64}$'), recorded_at timestamptz NOT NULL, next_attempt_at timestamptz,
    PRIMARY KEY (module_name, tenant_id, consumer_group, queue_family, event_id, attempt, status)
);
CREATE INDEX IF NOT EXISTS idx_transport_delivery_attempts_tenant_cursor ON transport_delivery_attempts (tenant_id, consumer_group, queue_family, recorded_at, event_id);
CREATE INDEX IF NOT EXISTS idx_transport_delivery_attempts_next_attempt ON transport_delivery_attempts (tenant_id, next_attempt_at, event_id) WHERE next_attempt_at IS NOT NULL;
CREATE TABLE IF NOT EXISTS transport_delivery_checkpoints (
    module_name text NOT NULL, tenant_id uuid NOT NULL, consumer_group text NOT NULL, queue_family text NOT NULL,
    event_id text NOT NULL, envelope_digest char(64) NOT NULL CHECK (envelope_digest ~ '^[0-9a-f]{64}$'),
    payload_digest char(64) NOT NULL CHECK (payload_digest ~ '^[0-9a-f]{64}$'), attempt integer NOT NULL CHECK (attempt BETWEEN 1 AND 5),
    status text NOT NULL CHECK (status IN ('FAILED','DELIVERED','DEAD_LETTERED','SUPERSEDED')),
    error_digest char(64) NOT NULL CHECK (error_digest ~ '^[0-9a-f]{64}$'), next_attempt_at timestamptz, updated_at timestamptz NOT NULL,
    PRIMARY KEY (module_name, tenant_id, consumer_group, queue_family, event_id)
);
CREATE INDEX IF NOT EXISTS idx_transport_delivery_checkpoints_tenant_cursor ON transport_delivery_checkpoints (tenant_id, consumer_group, queue_family, updated_at, event_id);
CREATE INDEX IF NOT EXISTS idx_transport_delivery_checkpoints_updated_at ON transport_delivery_checkpoints (updated_at, event_id);
CREATE INDEX IF NOT EXISTS idx_transport_delivery_checkpoints_next_attempt ON transport_delivery_checkpoints (tenant_id, next_attempt_at, event_id) WHERE next_attempt_at IS NOT NULL;
