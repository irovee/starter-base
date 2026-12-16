-- Normalize the original module-operations scheduler projection before adding
-- UUID-owned control-plane records. Early adopters stored these identifiers as
-- text even though their values were UUIDs. The casts deliberately fail closed
-- when a historical value is not a UUID; silently retaining mixed identifier
-- types would violate the canonical module-operations contract.
DO $$
DECLARE
 constraint_name text;
BEGIN
 IF EXISTS (
  SELECT 1
  FROM information_schema.columns
  WHERE table_schema = current_schema()
    AND (
     (table_name = 'scheduled_jobs' AND column_name IN ('id', 'tenant_id'))
     OR (table_name = 'job_runs' AND column_name IN ('id', 'job_id'))
    )
    AND data_type IN ('text', 'character varying')
 ) THEN
  FOR constraint_name IN
   SELECT con.conname
   FROM pg_constraint con
   JOIN pg_class child ON child.oid = con.conrelid
   JOIN pg_class parent ON parent.oid = con.confrelid
   JOIN pg_namespace namespace ON namespace.oid = child.relnamespace
   WHERE con.contype = 'f'
     AND namespace.nspname = current_schema()
     AND child.relname = 'job_runs'
     AND parent.relname = 'scheduled_jobs'
  LOOP
   EXECUTE format('ALTER TABLE job_runs DROP CONSTRAINT %I', constraint_name);
  END LOOP;

  -- PostgreSQL attempts to coerce the old empty-string default while planning
  -- a combined ALTER statement. Remove it in a separate statement first.
  ALTER TABLE scheduled_jobs
   ALTER COLUMN tenant_id DROP DEFAULT,
   ALTER COLUMN tenant_id DROP NOT NULL;
  ALTER TABLE scheduled_jobs
   ALTER COLUMN tenant_id TYPE uuid USING NULLIF(tenant_id::text, '')::uuid,
   ALTER COLUMN id TYPE uuid USING id::uuid;
  ALTER TABLE job_runs
   ALTER COLUMN id TYPE uuid USING id::uuid,
   ALTER COLUMN job_id TYPE uuid USING job_id::uuid;
  ALTER TABLE job_runs
   ADD CONSTRAINT fk_job_runs_scheduled_job
   FOREIGN KEY (job_id) REFERENCES scheduled_jobs(id) ON DELETE CASCADE;
 END IF;
END $$;

-- base:not-null-backfill -- Operator state is independent of reconciled definitions.
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS operator_paused boolean NOT NULL DEFAULT false;
ALTER TABLE scheduled_jobs ADD COLUMN IF NOT EXISTS operator_revision bigint NOT NULL DEFAULT 1 CHECK (operator_revision > 0);
CREATE TABLE IF NOT EXISTS background_worker_owners (
 module_name text PRIMARY KEY,
 worker_id text NOT NULL,
 generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0),
 heartbeat_at timestamptz NOT NULL,
 lease_until timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS background_operation_commands (
 id uuid PRIMARY KEY,
 module_name text NOT NULL,
 tenant_id uuid NOT NULL,
 job_id uuid NOT NULL REFERENCES scheduled_jobs(id),
 action text NOT NULL CHECK (action IN ('pause', 'resume', 'trigger', 'retry', 'cancel')),
 expected_revision bigint NOT NULL,
 resulting_revision bigint NOT NULL,
 actor_id text NOT NULL,
 reason text NOT NULL,
 digest text NOT NULL,
 created_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_background_operation_commands_job ON background_operation_commands (tenant_id, job_id, created_at);
ALTER TABLE background_operation_commands ENABLE ROW LEVEL SECURITY;
ALTER TABLE background_operation_commands FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS background_operation_commands_tenant ON background_operation_commands;
CREATE POLICY background_operation_commands_tenant ON background_operation_commands
 USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
 WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE INDEX IF NOT EXISTS idx_background_operation_commands_job_id ON background_operation_commands (job_id);
CREATE INDEX IF NOT EXISTS idx_background_operation_commands_created_at ON background_operation_commands (created_at);
