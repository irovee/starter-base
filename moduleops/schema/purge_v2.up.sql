ALTER TABLE module_purge_runs
    ADD COLUMN IF NOT EXISTS job_id text,
    ADD COLUMN IF NOT EXISTS generation integer;
-- base:not-null-backfill existing purge runs predate execution generations and map to generation one.
UPDATE module_purge_runs SET job_id = id WHERE job_id IS NULL;
UPDATE module_purge_runs SET generation = 1 WHERE generation IS NULL;
ALTER TABLE module_purge_runs ALTER COLUMN job_id SET NOT NULL, ALTER COLUMN generation SET NOT NULL;
ALTER TABLE module_purge_runs DROP CONSTRAINT IF EXISTS chk_module_purge_runs_generation;
ALTER TABLE module_purge_runs ADD CONSTRAINT chk_module_purge_runs_generation CHECK (generation > 0);
CREATE INDEX IF NOT EXISTS idx_module_purge_runs_job_id ON module_purge_runs (job_id, generation);
