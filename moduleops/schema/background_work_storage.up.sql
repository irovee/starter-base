-- base:allow-missing-policy-index -- Queue/lease workload indexes replace standalone policy-column indexes.
-- base:not-null-backfill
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
    timeout_seconds integer NOT NULL DEFAULT 300 CONSTRAINT chk_scheduled_jobs_timeout_seconds CHECK (timeout_seconds > 0),
    retry_backoff_seconds integer NOT NULL DEFAULT 0 CONSTRAINT chk_scheduled_jobs_retry_backoff_seconds CHECK (retry_backoff_seconds >= 0),
    max_backoff_seconds integer NOT NULL DEFAULT 0 CONSTRAINT chk_scheduled_jobs_max_backoff_seconds CHECK (max_backoff_seconds >= retry_backoff_seconds),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by text NOT NULL DEFAULT '',
    updated_by text NOT NULL DEFAULT ''
);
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

DO $background_work_backfill$
BEGIN
    IF to_regclass('event_outbox') IS NOT NULL THEN
        EXECUTE $sql$
            INSERT INTO scheduled_jobs (
                id, module_name, job_key, tenant_id, job_kind, idempotency_key, payload_digest,
                scope_type, scope_key, schedule, timezone, misfire_policy, concurrency_policy,
                payload_json, status, next_run_at, max_attempts, timeout_seconds,
                retry_backoff_seconds, max_backoff_seconds, created_at, updated_at
            )
            SELECT uuidv7(),
                   COALESCE(NULLIF(to_jsonb(event_outbox) ->> 'module_name', ''),
                            NULLIF(split_part(event_type, '.', 1), ''),
                            current_database()),
                   'base.outbox.publish', tenant_id, 'one_off', id,
                   md5(payload_json::text), 'tenant', COALESCE(tenant_id::text, ''), '', 'UTC', 'run_once', 'allow',
                   jsonb_build_object('outbox_id', id), 'pending',
                   COALESCE((to_jsonb(event_outbox) ->> 'available_at')::timestamptz,
                            (to_jsonb(event_outbox) ->> 'next_attempt_at')::timestamptz,
                            created_at,
                            now()),
                   8, 60, 1, 60, now(), now()
            FROM event_outbox
            WHERE status IN ('pending', 'failed', 'publishing')
            ON CONFLICT (module_name, tenant_id, job_key, idempotency_key) WHERE job_kind = 'one_off' DO NOTHING
        $sql$;
    END IF;
END
$background_work_backfill$;
