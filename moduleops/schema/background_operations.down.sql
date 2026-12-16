DROP TABLE IF EXISTS background_operation_commands;
DROP TABLE IF EXISTS background_worker_owners;
ALTER TABLE IF EXISTS scheduled_jobs DROP COLUMN IF EXISTS operator_revision;
ALTER TABLE IF EXISTS scheduled_jobs DROP COLUMN IF EXISTS operator_paused;
