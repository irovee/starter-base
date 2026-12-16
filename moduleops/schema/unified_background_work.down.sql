ALTER TABLE scheduled_jobs DROP CONSTRAINT IF EXISTS chk_scheduled_jobs_max_backoff_seconds;
ALTER TABLE scheduled_jobs DROP CONSTRAINT IF EXISTS chk_scheduled_jobs_retry_backoff_seconds;
ALTER TABLE scheduled_jobs DROP CONSTRAINT IF EXISTS chk_scheduled_jobs_timeout_seconds;
ALTER TABLE scheduled_jobs DROP COLUMN IF EXISTS max_backoff_seconds;
ALTER TABLE scheduled_jobs DROP COLUMN IF EXISTS retry_backoff_seconds;
ALTER TABLE scheduled_jobs DROP COLUMN IF EXISTS timeout_seconds;
