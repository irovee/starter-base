-- base:not-null-backfill -- Existing work remains executable until explicitly held by the elected catalog owner.
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS execution_held boolean NOT NULL DEFAULT false;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS hold_reason text NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS background_job_catalog (
 module_name text NOT NULL,
 job_key text NOT NULL,
 availability text NOT NULL CHECK (availability IN ('registered', 'disabled', 'unavailable')),
 reason_code text NOT NULL DEFAULT '',
 reason text NOT NULL DEFAULT '',
 owner_generation bigint NOT NULL CHECK (owner_generation > 0),
 updated_at timestamptz NOT NULL,
 PRIMARY KEY (module_name, job_key),
 CHECK ((availability = 'registered' AND reason_code = '' AND reason = '') OR
        (availability <> 'registered' AND reason_code <> '' AND reason <> ''))
);
ALTER TABLE background_worker_owners ADD COLUMN IF NOT EXISTS catalog_digest text NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_background_job_catalog_updated ON background_job_catalog (updated_at, module_name, job_key);
