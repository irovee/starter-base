DROP TABLE IF EXISTS background_job_catalog;
ALTER TABLE IF EXISTS scheduled_jobs DROP COLUMN IF EXISTS hold_reason;
ALTER TABLE IF EXISTS scheduled_jobs DROP COLUMN IF EXISTS execution_held;
ALTER TABLE IF EXISTS background_worker_owners DROP COLUMN IF EXISTS catalog_digest;
