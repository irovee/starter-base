-- base:allow-missing-policy-index -- Module operations uses queue/lease workload indexes instead of standalone audit-column indexes.

CREATE TABLE IF NOT EXISTS module_settings (
    id uuid PRIMARY KEY,
    module_name text NOT NULL,
    setting_key text NOT NULL,
    scope_type text NOT NULL CHECK (scope_type IN ('app', 'tenant', 'user')),
    scope_id text NOT NULL,
    value_json jsonb,
    secret_ref text,
    version bigint NOT NULL DEFAULT 1,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by text NOT NULL DEFAULT '',
    updated_by text NOT NULL DEFAULT '',
    UNIQUE (module_name, setting_key, scope_type, scope_id),
    CHECK ((value_json IS NULL) <> (secret_ref IS NULL))
);

CREATE TABLE IF NOT EXISTS module_setting_versions (
    id text PRIMARY KEY,
    setting_id uuid NOT NULL REFERENCES module_settings(id) ON DELETE CASCADE,
    version bigint NOT NULL,
    value_json jsonb,
    secret_ref text,
    active boolean NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by text NOT NULL DEFAULT '',
    UNIQUE (setting_id, version),
    CHECK ((value_json IS NULL) <> (secret_ref IS NULL))
);
CREATE INDEX IF NOT EXISTS idx_module_setting_versions_setting_id ON module_setting_versions (setting_id);

CREATE TABLE IF NOT EXISTS scheduled_jobs (
    id uuid PRIMARY KEY,
    module_name text NOT NULL,
    job_key text NOT NULL,
    tenant_id uuid,
    job_kind text NOT NULL DEFAULT 'recurring' CHECK (job_kind IN ('recurring', 'one_off')),
    operation_id uuid,
    idempotency_key text,
    payload_digest text NOT NULL DEFAULT '',
    scope_type text NOT NULL DEFAULT 'global' CHECK (scope_type IN ('global', 'tenant', 'partitioned')),
    scope_key text NOT NULL DEFAULT '',
    schedule text NOT NULL,
    timezone text NOT NULL DEFAULT 'UTC',
    misfire_policy text NOT NULL DEFAULT 'run_once' CHECK (misfire_policy IN ('skip', 'run_once', 'catch_up')),
    concurrency_policy text NOT NULL DEFAULT 'forbid' CHECK (concurrency_policy IN ('forbid', 'replace', 'allow')),
    jitter_seconds integer NOT NULL DEFAULT 0 CHECK (jitter_seconds >= 0),
    payload_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    status text NOT NULL,
    next_run_at timestamptz NOT NULL,
    locked_by text NOT NULL DEFAULT '',
    locked_at timestamptz,
    lease_until timestamptz,
    attempts integer NOT NULL DEFAULT 0,
    max_attempts integer NOT NULL DEFAULT 1,
    timeout_seconds integer NOT NULL DEFAULT 300 CHECK (timeout_seconds > 0),
    retry_backoff_seconds integer NOT NULL DEFAULT 0 CHECK (retry_backoff_seconds >= 0),
    max_backoff_seconds integer NOT NULL DEFAULT 0 CHECK (max_backoff_seconds >= retry_backoff_seconds),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by text NOT NULL DEFAULT '',
    updated_by text NOT NULL DEFAULT ''
);
-- Existing adopters may already own the original recurring-job table. Keep the
-- Base projection additive so adopting one-off execution does not require a
-- destructive scheduler replacement.
-- base:not-null-backfill
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS job_kind text NOT NULL DEFAULT 'recurring';
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS operation_id uuid;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS idempotency_key text;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS payload_digest text NOT NULL DEFAULT '';
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS scope_type text NOT NULL DEFAULT 'global';
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS scope_key text NOT NULL DEFAULT '';
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS locked_by text NOT NULL DEFAULT '';
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS locked_at timestamptz;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS lease_until timestamptz;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS attempts integer NOT NULL DEFAULT 0;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS max_attempts integer NOT NULL DEFAULT 1;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS timeout_seconds integer NOT NULL DEFAULT 300;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS retry_backoff_seconds integer NOT NULL DEFAULT 0;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS max_backoff_seconds integer NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_scheduled_jobs_claim ON scheduled_jobs (status, next_run_at, lease_until);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_scheduled_jobs_definition ON scheduled_jobs (module_name, job_key, scope_type, scope_key) WHERE job_kind = 'recurring';
CREATE UNIQUE INDEX IF NOT EXISTS uniq_scheduled_jobs_one_off ON scheduled_jobs (module_name, tenant_id, job_key, idempotency_key) WHERE job_kind = 'one_off';
CREATE INDEX IF NOT EXISTS idx_scheduled_jobs_tenant_id ON scheduled_jobs (tenant_id);

CREATE TABLE IF NOT EXISTS job_runs (
    id uuid PRIMARY KEY,
    job_id uuid NOT NULL REFERENCES scheduled_jobs(id) ON DELETE CASCADE,
    attempt integer NOT NULL,
    worker_id text NOT NULL,
    status text NOT NULL,
    started_at timestamptz NOT NULL,
    completed_at timestamptz,
    heartbeat_at timestamptz,
    error_code text NOT NULL DEFAULT '',
    error_message text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_job_runs_job_attempt ON job_runs (job_id, attempt);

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
ALTER TABLE event_outbox ALTER COLUMN tenant_id DROP NOT NULL;
ALTER TABLE event_outbox ALTER COLUMN tenant_id DROP NOT NULL;
CREATE INDEX IF NOT EXISTS idx_event_outbox_dispatch ON event_outbox (status, available_at, lease_until);
CREATE INDEX IF NOT EXISTS idx_event_outbox_tenant_id ON event_outbox (tenant_id);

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

CREATE TABLE IF NOT EXISTS event_inbox (
    event_id text PRIMARY KEY,
    source_module text NOT NULL,
    event_type text NOT NULL,
    event_version integer NOT NULL,
    tenant_id uuid NOT NULL,
	 envelope_digest char(64) NOT NULL CHECK (envelope_digest ~ '^[0-9a-f]{64}$'),
	 payload_digest char(64) NOT NULL CHECK (payload_digest ~ '^[0-9a-f]{64}$'),
    status text NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    processed_at timestamptz,
    error_message text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_event_inbox_tenant_id ON event_inbox (tenant_id);
-- base:not-null-backfill -- Legacy accepted rows are deliberately conflict-only after upgrade.
ALTER TABLE event_inbox ADD COLUMN IF NOT EXISTS envelope_digest char(64) NOT NULL DEFAULT '0000000000000000000000000000000000000000000000000000000000000000';
-- base:not-null-backfill
ALTER TABLE event_inbox ADD COLUMN IF NOT EXISTS payload_digest char(64) NOT NULL DEFAULT '0000000000000000000000000000000000000000000000000000000000000000';

CREATE TABLE IF NOT EXISTS event_dead_letters (
    id text PRIMARY KEY,
    module_name text NOT NULL,
    consumer_group text NOT NULL,
    queue_family text NOT NULL,
    tenant_id uuid NOT NULL,
    envelope_json jsonb NOT NULL CHECK (jsonb_typeof(envelope_json) = 'object'),
    envelope_digest char(64) NOT NULL CHECK (envelope_digest ~ '^[0-9a-f]{64}$'),
    payload_digest char(64) NOT NULL CHECK (payload_digest ~ '^[0-9a-f]{64}$'),
    attempts integer NOT NULL CHECK (attempts > 0),
    error_digest char(64) NOT NULL CHECK (error_digest ~ '^[0-9a-f]{64}$'),
    failed_at timestamptz NOT NULL,
    reconciliation_event_id text NOT NULL,
    replay_command_id text NOT NULL DEFAULT '',
    replay_command_digest char(64) NOT NULL DEFAULT '0000000000000000000000000000000000000000000000000000000000000000',
    replay_actor_id text NOT NULL DEFAULT '',
    replay_reason text NOT NULL DEFAULT '',
    replay_correlation_id text NOT NULL DEFAULT '',
    replayed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (module_name, consumer_group, queue_family, reconciliation_event_id)
);
CREATE INDEX IF NOT EXISTS idx_event_dead_letters_tenant ON event_dead_letters (tenant_id, failed_at, id);
CREATE INDEX IF NOT EXISTS idx_event_dead_letters_family ON event_dead_letters (module_name, consumer_group, queue_family, failed_at);

CREATE TABLE IF NOT EXISTS module_purge_runs (
    id text PRIMARY KEY,
    event_id text NOT NULL UNIQUE,
    job_id text NOT NULL,
    generation integer NOT NULL CHECK (generation > 0),
    tenant_id uuid NOT NULL,
    app_id text NOT NULL,
    module_name text NOT NULL,
    manifest_version text NOT NULL,
    manifest_hash text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending', 'retry', 'running', 'completed', 'failed')),
    due_at timestamptz NOT NULL,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
	claim_count bigint NOT NULL DEFAULT 0 CHECK (claim_count >= 0),
	lease_version bigint NOT NULL DEFAULT 0 CHECK (lease_version >= 0),
    locked_by text NOT NULL DEFAULT '',
	locked_at timestamptz,
    lease_until timestamptz,
	available_at timestamptz NOT NULL DEFAULT now(),
    deleted_rows bigint NOT NULL DEFAULT 0,
    anonymized_rows bigint NOT NULL DEFAULT 0,
    retained_rows bigint NOT NULL DEFAULT 0,
    retention_evidence_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    result_digest text NOT NULL DEFAULT '',
    last_error text NOT NULL DEFAULT '',
    completed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_module_purge_runs_claim ON module_purge_runs (status, due_at, lease_until);
CREATE INDEX IF NOT EXISTS idx_module_purge_runs_tenant ON module_purge_runs (tenant_id, status);
CREATE INDEX IF NOT EXISTS idx_module_purge_runs_job_id ON module_purge_runs (job_id, generation);

CREATE TABLE IF NOT EXISTS module_purge_steps (
    run_id text NOT NULL REFERENCES module_purge_runs(id) ON DELETE CASCADE,
    step_key text NOT NULL,
    table_name text NOT NULL,
    scope_type text NOT NULL CHECK (scope_type IN ('tenant', 'app')),
    scope_column text NOT NULL,
    step_order integer NOT NULL CHECK (step_order >= 0),
    disposition text NOT NULL CONSTRAINT chk_module_purge_steps_disposition CHECK (disposition IN ('delete', 'anonymize', 'retain_with_evidence', 'retain_indefinitely')),
	retention_class text NOT NULL DEFAULT '',
	eligibility_policy text NOT NULL DEFAULT '',
	retention_anchor_column text NOT NULL DEFAULT '',
	after_retention_disposition text NOT NULL DEFAULT '',
	snapshot_anchor timestamptz,
    anonymize_columns_json jsonb NOT NULL DEFAULT '[]'::jsonb,
	cursor_columns_json jsonb NOT NULL CHECK (jsonb_typeof(cursor_columns_json) = 'array'),
	cursor_json jsonb,
	upper_cursor_json jsonb,
	attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    processed_rows bigint NOT NULL DEFAULT 0,
    affected_rows bigint NOT NULL DEFAULT 0,
    retained_rows bigint NOT NULL DEFAULT 0,
    policy_evidence_ref text NOT NULL DEFAULT '', policy_decision text NOT NULL DEFAULT '',
    policy_decision_digest text NOT NULL DEFAULT '', retain_until timestamptz,
    eligibility_evidence_json jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(eligibility_evidence_json) = 'array'),
    eligibility_decision_digest text NOT NULL DEFAULT '', eligibility_blocked_reason text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('pending', 'running', 'completed', 'failed')),
    last_error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id, step_key),
    UNIQUE (run_id, step_order)
);
CREATE INDEX IF NOT EXISTS idx_module_purge_steps_status ON module_purge_steps (run_id, status, step_order);

CREATE TABLE IF NOT EXISTS idempotency_keys (
    id text PRIMARY KEY,
    module_name text NOT NULL,
    tenant_id uuid NOT NULL,
    operation text NOT NULL,
    idempotency_key text NOT NULL,
    request_hash text NOT NULL,
    response_status integer,
    response_json jsonb,
    state text NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (module_name, tenant_id, operation, idempotency_key)
);
CREATE INDEX IF NOT EXISTS idx_idempotency_keys_expiry ON idempotency_keys (expires_at);
CREATE INDEX IF NOT EXISTS idx_idempotency_keys_tenant_id ON idempotency_keys (tenant_id);
