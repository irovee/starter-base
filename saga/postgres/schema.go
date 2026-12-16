package postgres

import "fmt"

func SchemaSQL(prefix string) (string, error) {
	if !prefixPattern.MatchString(prefix) {
		return "", fmt.Errorf("invalid saga module prefix %q", prefix)
	}
	return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %[1]s_saga_runs (
 id uuid PRIMARY KEY CHECK (uuid_extract_version(id) = 7), tenant_id uuid NOT NULL CHECK (uuid_extract_version(tenant_id) = 7), definition_name varchar(160) NOT NULL, definition_version integer NOT NULL,
 business_key varchar(200) NOT NULL, idempotency_key varchar(200) NOT NULL, actor_id varchar(120) NOT NULL DEFAULT '', status varchar(40) NOT NULL,
 input jsonb NOT NULL DEFAULT '{}'::jsonb, output jsonb NOT NULL DEFAULT '{}'::jsonb, error_code varchar(160) NOT NULL DEFAULT '', error_message varchar(2000) NOT NULL DEFAULT '', revision bigint NOT NULL DEFAULT 1, created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
 UNIQUE (tenant_id, idempotency_key));
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_runs_status ON %[1]s_saga_runs(status, updated_at);
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_runs_tenant ON %[1]s_saga_runs(tenant_id);
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_runs_created ON %[1]s_saga_runs(created_at);
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_runs_updated ON %[1]s_saga_runs(updated_at);
CREATE TABLE IF NOT EXISTS %[1]s_saga_steps (
 id varchar(64) PRIMARY KEY, tenant_id uuid NOT NULL CHECK (uuid_extract_version(tenant_id) = 7), run_id uuid NOT NULL REFERENCES %[1]s_saga_runs(id) ON DELETE CASCADE,
 step_index integer NOT NULL, step_key varchar(160) NOT NULL, handler varchar(160) NOT NULL, compensates boolean NOT NULL DEFAULT false,
 max_attempts integer NOT NULL DEFAULT 8, timeout_nanos bigint NOT NULL DEFAULT 0, retry_backoff jsonb NOT NULL DEFAULT '[]'::jsonb,
 status varchar(40) NOT NULL, work_kind varchar(24) NOT NULL, attempt integer NOT NULL DEFAULT 0, output jsonb NOT NULL DEFAULT '{}'::jsonb,
 signal jsonb NOT NULL DEFAULT '{}'::jsonb, wait_key varchar(320) NOT NULL DEFAULT '', wait_correlation_key varchar(320) NOT NULL DEFAULT '', wait_event_type varchar(200) NOT NULL DEFAULT '', wait_event_version integer NOT NULL DEFAULT 0, wait_expected_digest varchar(128) NOT NULL DEFAULT '', wait_deadline timestamptz, wait_checkpoint jsonb NOT NULL DEFAULT '{}'::jsonb, lease_owner varchar(160) NOT NULL DEFAULT '', lease_until timestamptz,
 available_at timestamptz NOT NULL, error_code varchar(160) NOT NULL DEFAULT '', error_message varchar(2000) NOT NULL DEFAULT '', created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
 UNIQUE (tenant_id, run_id, step_key));
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_steps_claim ON %[1]s_saga_steps(status, available_at, lease_until);
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_steps_wait ON %[1]s_saga_steps(tenant_id, wait_key) WHERE status = 'waiting_event';
CREATE UNIQUE INDEX IF NOT EXISTS idx_%[1]s_saga_steps_external_wait ON %[1]s_saga_steps(tenant_id, run_id, step_key) WHERE status = 'waiting_external';
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_steps_tenant ON %[1]s_saga_steps(tenant_id);
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_steps_run_id ON %[1]s_saga_steps(run_id);
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_steps_created ON %[1]s_saga_steps(created_at);
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_steps_updated ON %[1]s_saga_steps(updated_at);
CREATE TABLE IF NOT EXISTS %[1]s_saga_commands (
 id varchar(160) PRIMARY KEY, tenant_id uuid NOT NULL CHECK (uuid_extract_version(tenant_id) = 7), event_id varchar(160) NOT NULL, run_id uuid NOT NULL REFERENCES %[1]s_saga_runs(id) ON DELETE CASCADE,
 command_type varchar(40) NOT NULL, command_digest varchar(64) NOT NULL DEFAULT '', created_at timestamptz NOT NULL, UNIQUE(tenant_id, event_id));
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_commands_tenant ON %[1]s_saga_commands(tenant_id);
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_commands_run_id ON %[1]s_saga_commands(run_id);
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_commands_created ON %[1]s_saga_commands(created_at);
CREATE TABLE IF NOT EXISTS %[1]s_saga_history (
 sequence_id bigserial PRIMARY KEY, tenant_id uuid NOT NULL CHECK (uuid_extract_version(tenant_id) = 7), run_id uuid NOT NULL REFERENCES %[1]s_saga_runs(id) ON DELETE CASCADE,
 step_key varchar(160) NOT NULL DEFAULT '', event_type varchar(120) NOT NULL, data jsonb NOT NULL DEFAULT '{}'::jsonb, occurred_at timestamptz NOT NULL);
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_history_run ON %[1]s_saga_history(tenant_id, run_id, sequence_id);
CREATE INDEX IF NOT EXISTS idx_%[1]s_saga_history_run_id ON %[1]s_saga_history(run_id);`, prefix), nil
}
