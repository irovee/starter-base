DROP INDEX IF EXISTS idx_module_purge_runs_job_id;
ALTER TABLE IF EXISTS module_purge_runs DROP CONSTRAINT IF EXISTS chk_module_purge_runs_generation;
ALTER TABLE IF EXISTS module_purge_runs DROP COLUMN IF EXISTS generation, DROP COLUMN IF EXISTS job_id;
