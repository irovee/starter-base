package postgres

import (
	"testing"

	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/moduleops"
)

func TestCanonicalSchemaApplyDownReapplyIncludesFailureEvidence(t *testing.T) {
	pg := dbtest.StartPostgres(t)

	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	if !pg.DB.Migrator().HasTable("outbox_terminal_failures") {
		t.Fatal("canonical schema apply omitted outbox_terminal_failures")
	}
	if !pg.DB.Migrator().HasTable("event_dead_letters") || !pg.DB.Migrator().HasColumn("event_dead_letters", "replay_command_digest") || !pg.DB.Migrator().HasColumn("event_inbox", "envelope_digest") || !pg.DB.Migrator().HasColumn("event_inbox", "payload_digest") {
		t.Fatal("canonical schema apply omitted inbox digest or dead-letter evidence")
	}
	if !pg.DB.Migrator().HasTable("transport_delivery_attempts") || !pg.DB.Migrator().HasTable("transport_delivery_checkpoints") {
		t.Fatal("canonical schema apply omitted delivery recovery evidence")
	}
	if !pg.DB.Migrator().HasColumn("module_purge_steps", "eligibility_policy") || !pg.DB.Migrator().HasColumn("module_purge_steps", "eligibility_evidence_json") || !pg.DB.Migrator().HasColumn("module_purge_steps", "eligibility_decision_digest") {
		t.Fatal("canonical schema apply omitted purge eligibility evidence")
	}

	pg.ExecSQL(t, moduleops.PostgresSchemaDown())
	if pg.DB.Migrator().HasTable("outbox_terminal_failures") {
		t.Fatal("canonical schema down retained outbox_terminal_failures")
	}
	if pg.DB.Migrator().HasTable("event_dead_letters") {
		t.Fatal("canonical schema down retained event_dead_letters")
	}
	if pg.DB.Migrator().HasTable("transport_delivery_attempts") || pg.DB.Migrator().HasTable("transport_delivery_checkpoints") {
		t.Fatal("canonical schema down retained delivery recovery evidence")
	}

	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	if !pg.DB.Migrator().HasTable("outbox_terminal_failures") {
		t.Fatal("canonical schema reapply omitted outbox_terminal_failures")
	}
	if !pg.DB.Migrator().HasTable("event_dead_letters") {
		t.Fatal("canonical schema reapply omitted event_dead_letters")
	}
}

func TestInboxIntegrityDownAfterNewerCanonicalDown(t *testing.T) {
	pg := dbtest.StartPostgres(t)

	// Model an older moduleops owner schema, its additive inbox-integrity
	// migration, and then the newer collective module-operations schema.
	pg.ExecSQL(t, moduleops.PostgresPurgeSchemaUp())
	pg.ExecSQL(t, moduleops.PostgresInboxIntegritySchemaUp())
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())

	// Reverse-version rollback removes the newer canonical schema first. The
	// older additive down must remain safe even though event_inbox is gone.
	pg.ExecSQL(t, moduleops.PostgresSchemaDown())
	pg.ExecSQL(t, moduleops.PostgresInboxIntegritySchemaDown())
	pg.ExecSQL(t, moduleops.PostgresDeadLetterReplayReceiptSchemaDown())

	if pg.DB.Migrator().HasTable("event_inbox") || pg.DB.Migrator().HasTable("event_dead_letters") {
		t.Fatal("reverse rollback retained canonical inbox tables")
	}
}

func TestPurgeRetainIndefinitelyConstraintApplyAndFailClosedDown(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresPurgeSchemaUp())
	pg.ExecSQL(t, moduleops.PostgresPurgeRetainIndefinitelySchemaUp())
	pg.ExecSQL(t, `INSERT INTO module_purge_runs (id, event_id, job_id, generation, tenant_id, app_id, module_name, manifest_version, manifest_hash, status, due_at, created_at, updated_at) VALUES ('retain-run', 'retain-event', 'retain-job', 1, '01890f8e-7b6d-7cc0-88c4-dc0c0c07398f', 'app-1', 'audit', 'v1', 'hash', 'pending', now(), now(), now())`)
	pg.ExecSQL(t, `INSERT INTO module_purge_steps (run_id, step_key, table_name, scope_type, scope_column, step_order, disposition, cursor_columns_json, status, created_at, updated_at) VALUES ('retain-run', 'evidence', 'audit_events', 'tenant', 'tenant_id', 0, 'retain_indefinitely', '["id"]'::jsonb, 'pending', now(), now())`)
	if err := pg.DB.Exec(moduleops.PostgresPurgeRetainIndefinitelySchemaDown()).Error; err == nil {
		t.Fatal("down migration must reject persisted retain_indefinitely evidence")
	}
	if err := pg.DB.Exec(`INSERT INTO module_purge_steps (run_id, step_key, table_name, scope_type, scope_column, step_order, disposition, cursor_columns_json, status, created_at, updated_at) VALUES ('retain-run', 'unknown', 'audit_events', 'tenant', 'tenant_id', 1, 'unknown', '["id"]'::jsonb, 'pending', now(), now())`).Error; err == nil {
		t.Fatal("canonical constraint accepted an unknown disposition")
	}
}
