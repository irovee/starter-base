CREATE TABLE IF NOT EXISTS event_outbox (
    id text PRIMARY KEY,
    module_name text NOT NULL,
    tenant_id uuid,
    event_type text NOT NULL,
    event_version integer NOT NULL CHECK (event_version > 0),
    aggregate_id text NOT NULL DEFAULT '',
    payload_json jsonb NOT NULL CHECK (jsonb_typeof(payload_json) = 'object'),
    metadata_json jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(metadata_json) = 'object'),
    status text NOT NULL CHECK (status IN ('pending', 'publishing', 'published', 'failed', 'dead_lettered')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    locked_by text NOT NULL DEFAULT '',
    locked_at timestamptz,
    lease_until timestamptz,
    last_error text NOT NULL DEFAULT '',
    available_at timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
-- base:not-null-backfill existing outbox rows receive deterministic defaults before constraint enforcement.
ALTER TABLE event_outbox
    ADD COLUMN IF NOT EXISTS module_name text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS tenant_id uuid,
    ADD COLUMN IF NOT EXISTS event_type text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS event_version integer NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS aggregate_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS payload_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS metadata_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS status text NOT NULL DEFAULT 'pending',
    ADD COLUMN IF NOT EXISTS attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS locked_by text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS locked_at timestamptz,
    ADD COLUMN IF NOT EXISTS lease_until timestamptz,
    ADD COLUMN IF NOT EXISTS last_error text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS available_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS published_at timestamptz,
    ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE event_outbox ALTER COLUMN tenant_id DROP NOT NULL;
ALTER TABLE event_outbox ALTER COLUMN tenant_id DROP NOT NULL;
CREATE INDEX IF NOT EXISTS idx_event_outbox_dispatch ON event_outbox (status, available_at, lease_until);
CREATE INDEX IF NOT EXISTS idx_event_outbox_tenant_id ON event_outbox (tenant_id);
CREATE INDEX IF NOT EXISTS idx_event_outbox_created_at ON event_outbox (created_at);
CREATE INDEX IF NOT EXISTS idx_event_outbox_updated_at ON event_outbox (updated_at);
