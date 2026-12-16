-- Bring legacy recurring scheduler tables to the canonical shape before the
-- one-off backfill below. Modules created from a pre-collective baseline never
-- received the collective operations migration, so every statement here is IF
-- NOT EXISTS guarded and databases on the canonical shape observe no change.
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
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS schedule text NOT NULL DEFAULT '';
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS timezone text NOT NULL DEFAULT 'UTC';
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS misfire_policy text NOT NULL DEFAULT 'run_once';
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS concurrency_policy text NOT NULL DEFAULT 'forbid';
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS jitter_seconds integer NOT NULL DEFAULT 0;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS payload_json jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS next_run_at timestamptz NOT NULL DEFAULT now();

-- base:allow-drop replaced by the canonical scoped definition below.
DROP INDEX IF EXISTS uniq_scheduled_jobs_definition;
CREATE UNIQUE INDEX IF NOT EXISTS uniq_scheduled_jobs_definition
  ON scheduled_jobs (module_name, job_key, scope_type, scope_key)
  WHERE job_kind = 'recurring';
CREATE UNIQUE INDEX IF NOT EXISTS uniq_scheduled_jobs_one_off
  ON scheduled_jobs (module_name, tenant_id, job_key, idempotency_key)
  WHERE job_kind = 'one_off';

-- base:not-null-backfill -- Existing work receives the prior five-minute execution default.
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS timeout_seconds integer NOT NULL DEFAULT 300;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS retry_backoff_seconds integer NOT NULL DEFAULT 0;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS max_backoff_seconds integer NOT NULL DEFAULT 0;

ALTER TABLE scheduled_jobs DROP CONSTRAINT IF EXISTS chk_scheduled_jobs_timeout_seconds;
ALTER TABLE scheduled_jobs ADD CONSTRAINT chk_scheduled_jobs_timeout_seconds CHECK (timeout_seconds > 0);
ALTER TABLE scheduled_jobs DROP CONSTRAINT IF EXISTS chk_scheduled_jobs_retry_backoff_seconds;
ALTER TABLE scheduled_jobs ADD CONSTRAINT chk_scheduled_jobs_retry_backoff_seconds CHECK (retry_backoff_seconds >= 0);
ALTER TABLE scheduled_jobs DROP CONSTRAINT IF EXISTS chk_scheduled_jobs_max_backoff_seconds;
ALTER TABLE scheduled_jobs ADD CONSTRAINT chk_scheduled_jobs_max_backoff_seconds CHECK (max_backoff_seconds >= retry_backoff_seconds);

INSERT INTO scheduled_jobs (
    id, module_name, job_key, tenant_id, job_kind, idempotency_key, payload_digest,
    scope_type, scope_key, schedule, timezone, misfire_policy, concurrency_policy,
    payload_json, status, next_run_at, max_attempts, timeout_seconds,
    retry_backoff_seconds, max_backoff_seconds, created_at, updated_at
)
SELECT uuidv7(), module_name, 'base.outbox.publish', tenant_id, 'one_off', id,
       md5(payload_json::text), 'tenant', tenant_id::text, '', 'UTC', 'run_once', 'allow',
       jsonb_build_object('outbox_id', id), 'pending', available_at, 8, 60, 1, 60, now(), now()
FROM event_outbox
WHERE status IN ('pending', 'failed', 'publishing')
ON CONFLICT (module_name, tenant_id, job_key, idempotency_key) WHERE job_kind = 'one_off' DO NOTHING;
