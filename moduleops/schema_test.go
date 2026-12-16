package moduleops

import (
	"strings"
	"testing"
)

func TestPostgresSchemaContainsEveryStandardTable(t *testing.T) {
	up := PostgresSchemaUp()
	down := PostgresSchemaDown()
	for _, table := range CanonicalSchemaTables {
		if !strings.Contains(up, "CREATE TABLE IF NOT EXISTS "+table) {
			t.Errorf("up schema does not create %s", table)
		}
		if !strings.Contains(down, "DROP TABLE IF EXISTS "+table) {
			t.Errorf("down schema does not drop %s", table)
		}
	}
}

func TestTerminalFailureEvidenceIsCanonicalButNotSeparatelyMapped(t *testing.T) {
	if !IsCanonicalSchemaTable("outbox_terminal_failures") {
		t.Fatal("terminal failure evidence must be part of the canonical schema")
	}
	if IsStandardTable("outbox_terminal_failures") {
		t.Fatal("terminal failure evidence must not become a separate descriptor mapping role")
	}
	got := RequiredTablesForDescriptor(Descriptor{PublishedEvents: []EventDefinition{{Type: "orders.created", Version: 1}}})
	if len(got) != 1 || got[0] != "event_outbox" {
		t.Fatalf("publisher descriptor roles = %v, want [event_outbox]", got)
	}
}

func TestInboundDeadLetterEvidenceIsCanonicalButNotSeparatelyMapped(t *testing.T) {
	if !IsCanonicalSchemaTable("event_dead_letters") || IsStandardTable("event_dead_letters") {
		t.Fatal("inbound dead letters must be a Base-managed inbox companion")
	}
}

func TestInboxIntegrityDownSurvivesCanonicalTableRemoval(t *testing.T) {
	down := PostgresInboxIntegritySchemaDown()
	for _, reversal := range []string{
		"ALTER TABLE IF EXISTS event_inbox DROP CONSTRAINT IF EXISTS chk_event_inbox_payload_digest_sha256",
		"ALTER TABLE IF EXISTS event_inbox DROP CONSTRAINT IF EXISTS chk_event_inbox_envelope_digest_sha256",
		"ALTER TABLE IF EXISTS event_inbox DROP COLUMN IF EXISTS payload_digest",
		"ALTER TABLE IF EXISTS event_inbox DROP COLUMN IF EXISTS envelope_digest",
	} {
		if !strings.Contains(down, reversal) {
			t.Fatalf("inbox-integrity down must tolerate a newer canonical down dropping event_inbox; missing %q", reversal)
		}
	}
}

func TestPostgresSchemaUsesNativeTenantUUIDs(t *testing.T) {
	up := PostgresSchemaUp()
	if strings.Contains(up, "tenant_id text") || strings.Contains(up, "tenant_id varchar") {
		t.Fatal("Base operational tenant_id columns must use native UUID storage")
	}
	outboxStart := strings.Index(up, "CREATE TABLE IF NOT EXISTS event_outbox")
	if outboxStart < 0 || !strings.Contains(up[outboxStart:], "tenant_id uuid,") || !strings.Contains(up[outboxStart:], "ALTER TABLE event_outbox ALTER COLUMN tenant_id DROP NOT NULL") {
		t.Fatal("event_outbox must allow explicitly global/application-scoped envelopes")
	}
	for _, table := range []string{"event_inbox", "module_purge_runs", "idempotency_keys"} {
		start := strings.Index(up, "CREATE TABLE IF NOT EXISTS "+table)
		if start < 0 || !strings.Contains(up[start:], "tenant_id uuid NOT NULL") {
			t.Fatalf("%s must declare tenant_id uuid NOT NULL", table)
		}
	}
}

func TestEventOutboxSchemaNormalizesTenantContextAndGuardsRollback(t *testing.T) {
	if !strings.Contains(PostgresEventOutboxSchemaUp(), "ALTER TABLE event_outbox ALTER COLUMN tenant_id DROP NOT NULL") {
		t.Fatal("event outbox schema migration must normalize existing tables to nullable tenant context")
	}
	if !strings.Contains(PostgresEventOutboxTenantContextSchemaUp(), "ALTER COLUMN tenant_id DROP NOT NULL") {
		t.Fatal("tenant-context migration must make existing outbox scope nullable")
	}
	down := PostgresEventOutboxTenantContextSchemaDown()
	for _, required := range []string{"tenantless events exist", "ALTER COLUMN tenant_id SET NOT NULL"} {
		if !strings.Contains(down, required) {
			t.Fatalf("tenant-context rollback is missing fail-closed evidence %q", required)
		}
	}
}

func TestBackgroundOperationsNormalizesLegacySchedulerIdentifiers(t *testing.T) {
	up := PostgresBackgroundOperationsSchemaUp()
	for _, required := range []string{
		"(table_name = 'scheduled_jobs' AND column_name IN ('id', 'tenant_id'))",
		"(table_name = 'job_runs' AND column_name IN ('id', 'job_id'))",
		"data_type IN ('text', 'character varying')",
		"ALTER COLUMN tenant_id TYPE uuid USING NULLIF(tenant_id::text, '')::uuid",
		"ALTER COLUMN id TYPE uuid USING id::uuid",
		"ALTER COLUMN job_id TYPE uuid USING job_id::uuid",
		"ADD CONSTRAINT fk_job_runs_scheduled_job",
		"FOREIGN KEY (job_id) REFERENCES scheduled_jobs(id) ON DELETE CASCADE",
	} {
		if !strings.Contains(up, required) {
			t.Fatalf("background-operations schema must normalize legacy scheduler identifiers; missing %q", required)
		}
	}
}
