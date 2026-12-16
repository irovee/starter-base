CREATE TABLE IF NOT EXISTS event_inbox (
    event_id text PRIMARY KEY,
    source_module text NOT NULL,
    event_type text NOT NULL,
    event_version integer NOT NULL CHECK (event_version > 0),
    tenant_id uuid NOT NULL,
	 envelope_digest char(64) NOT NULL DEFAULT '0000000000000000000000000000000000000000000000000000000000000000' CHECK (envelope_digest ~ '^[0-9a-f]{64}$'),
	 payload_digest char(64) NOT NULL DEFAULT '0000000000000000000000000000000000000000000000000000000000000000' CHECK (payload_digest ~ '^[0-9a-f]{64}$'),
    status text NOT NULL CHECK (status IN ('processing', 'processed', 'failed')),
    received_at timestamptz NOT NULL DEFAULT now(),
    processed_at timestamptz,
    error_message text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_event_inbox_tenant_id ON event_inbox (tenant_id);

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
CREATE INDEX IF NOT EXISTS idx_module_purge_runs_claim ON module_purge_runs (status, available_at, due_at, lease_until);
CREATE INDEX IF NOT EXISTS idx_module_purge_runs_tenant_id ON module_purge_runs (tenant_id);
CREATE INDEX IF NOT EXISTS idx_module_purge_runs_job_id ON module_purge_runs (job_id, generation);
CREATE INDEX IF NOT EXISTS idx_module_purge_runs_created_at ON module_purge_runs (created_at);
CREATE INDEX IF NOT EXISTS idx_module_purge_runs_updated_at ON module_purge_runs (updated_at);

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
    policy_evidence_ref text NOT NULL DEFAULT '',
    policy_decision text NOT NULL DEFAULT '',
    policy_decision_digest text NOT NULL DEFAULT '',
    retain_until timestamptz,
    eligibility_evidence_json jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(eligibility_evidence_json) = 'array'),
    eligibility_decision_digest text NOT NULL DEFAULT '',
    eligibility_blocked_reason text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('pending', 'running', 'completed', 'failed')),
    last_error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id, step_key),
    UNIQUE (run_id, step_order)
);
CREATE INDEX IF NOT EXISTS idx_module_purge_steps_status ON module_purge_steps (run_id, status, step_order);
CREATE INDEX IF NOT EXISTS idx_module_purge_steps_created_at ON module_purge_steps (created_at);
CREATE INDEX IF NOT EXISTS idx_module_purge_steps_updated_at ON module_purge_steps (updated_at);

ALTER TABLE module_purge_steps
    ADD COLUMN IF NOT EXISTS eligibility_policy text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS eligibility_evidence_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS eligibility_decision_digest text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS eligibility_blocked_reason text NOT NULL DEFAULT '';
