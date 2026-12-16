package moduleops

import (
	_ "embed"
	"regexp"
)

//go:embed schema/postgres.up.sql
var postgresSchemaUp string

//go:embed schema/postgres.down.sql
var postgresSchemaDown string

//go:embed schema/recovery_evidence.down.sql
var postgresRecoveryEvidenceSchemaDown string

//go:embed schema/recovery_evidence.up.sql
var postgresRecoveryEvidenceSchemaUp string

//go:embed schema/dead_letter_replay_receipt.down.sql
var postgresDeadLetterReplayReceiptSchemaDown string

//go:embed schema/dead_letter_replay_receipt.up.sql
var postgresDeadLetterReplayReceiptSchemaUp string

//go:embed schema/purge.up.sql
var postgresPurgeSchemaUp string

//go:embed schema/purge.down.sql
var postgresPurgeSchemaDown string

//go:embed schema/purge_v2.up.sql
var postgresPurgeV2SchemaUp string

//go:embed schema/purge_v2.down.sql
var postgresPurgeV2SchemaDown string

//go:embed schema/event_outbox.up.sql
var postgresEventOutboxSchemaUp string

//go:embed schema/event_outbox.down.sql
var postgresEventOutboxSchemaDown string

//go:embed schema/event_outbox_tenant_context.up.sql
var postgresEventOutboxTenantContextSchemaUp string

//go:embed schema/event_outbox_tenant_context.down.sql
var postgresEventOutboxTenantContextSchemaDown string

//go:embed schema/outbox_terminal_failures.up.sql
var postgresOutboxTerminalFailuresSchemaUp string

//go:embed schema/outbox_terminal_failures.down.sql
var postgresOutboxTerminalFailuresSchemaDown string

//go:embed schema/inbox_integrity.up.sql
var postgresInboxIntegritySchemaUp string

//go:embed schema/inbox_integrity.down.sql
var postgresInboxIntegritySchemaDown string

//go:embed schema/purge_eligibility.up.sql
var postgresPurgeEligibilitySchemaUp string

//go:embed schema/purge_eligibility.down.sql
var postgresPurgeEligibilitySchemaDown string

//go:embed schema/purge_retain_indefinitely.up.sql
var postgresPurgeRetainIndefinitelySchemaUp string

//go:embed schema/purge_retain_indefinitely.down.sql
var postgresPurgeRetainIndefinitelySchemaDown string

//go:embed schema/retention_planning.up.sql
var postgresRetentionPlanningSchemaUp string

//go:embed schema/retention_planning.down.sql
var postgresRetentionPlanningSchemaDown string

//go:embed schema/unified_background_work.up.sql
var postgresUnifiedBackgroundWorkSchemaUp string

//go:embed schema/unified_background_work.down.sql
var postgresUnifiedBackgroundWorkSchemaDown string

//go:embed schema/background_work_storage.up.sql
var postgresBackgroundWorkStorageSchemaUp string

//go:embed schema/background_work_storage.down.sql
var postgresBackgroundWorkStorageSchemaDown string

//go:embed schema/job_availability.up.sql
var postgresJobAvailabilityUp string

//go:embed schema/job_availability.down.sql
var postgresJobAvailabilityDown string

func PostgresJobAvailabilitySchemaUp() string   { return postgresJobAvailabilityUp }
func PostgresJobAvailabilitySchemaDown() string { return postgresJobAvailabilityDown }

//go:embed schema/background_operations.up.sql
var postgresBackgroundOperationsUp string

//go:embed schema/background_operations.down.sql
var postgresBackgroundOperationsDown string

func PostgresBackgroundOperationsSchemaUp() string   { return postgresBackgroundOperationsUp }
func PostgresBackgroundOperationsSchemaDown() string { return postgresBackgroundOperationsDown }

func PostgresSchemaUp() string {
	return postgresSchemaUp + "\n" + postgresBackgroundOperationsUp + "\n" + postgresJobAvailabilityUp + "\n" + postgresDeadLetterReplayReceiptSchemaUp + "\n" + postgresRecoveryEvidenceSchemaUp + "\n" + postgresRetentionPlanningSchemaUp
}
func PostgresSchemaDown() string {
	return postgresJobAvailabilityDown + "\n" + postgresBackgroundOperationsDown + "\n" + postgresRecoveryEvidenceSchemaDown + "\n" + postgresRetentionPlanningSchemaDown + "\n" + postgresDeadLetterReplayReceiptSchemaDown + "\n" + postgresSchemaDown
}
func PostgresPurgeSchemaUp() string     { return postgresPurgeSchemaUp }
func PostgresPurgeSchemaDown() string   { return postgresPurgeSchemaDown }
func PostgresPurgeV2SchemaUp() string   { return postgresPurgeV2SchemaUp }
func PostgresPurgeV2SchemaDown() string { return postgresPurgeV2SchemaDown }
func PostgresEventOutboxSchemaUp() string {
	return postgresEventOutboxSchemaUp + "\n" + postgresOutboxTerminalFailuresSchemaUp
}
func PostgresEventOutboxSchemaDown() string {
	return postgresOutboxTerminalFailuresSchemaDown + "\n" + postgresEventOutboxSchemaDown
}
func PostgresEventOutboxTenantContextSchemaUp() string {
	return postgresEventOutboxTenantContextSchemaUp
}
func PostgresEventOutboxTenantContextSchemaDown() string {
	return postgresEventOutboxTenantContextSchemaDown
}
func PostgresOutboxTerminalFailuresSchemaUp() string {
	return postgresOutboxTerminalFailuresSchemaUp
}
func PostgresOutboxTerminalFailuresSchemaDown() string {
	return postgresOutboxTerminalFailuresSchemaDown
}
func PostgresInboxIntegritySchemaUp() string   { return postgresInboxIntegritySchemaUp }
func PostgresInboxIntegritySchemaDown() string { return postgresInboxIntegritySchemaDown }
func PostgresPurgeEligibilitySchemaUp() string { return postgresPurgeEligibilitySchemaUp }
func PostgresPurgeEligibilitySchemaDown() string {
	return postgresPurgeEligibilitySchemaDown
}
func PostgresPurgeRetainIndefinitelySchemaUp() string {
	return postgresPurgeRetainIndefinitelySchemaUp
}
func PostgresPurgeRetainIndefinitelySchemaDown() string {
	return postgresPurgeRetainIndefinitelySchemaDown
}
func PostgresRecoveryEvidenceSchemaUp() string   { return postgresRecoveryEvidenceSchemaUp }
func PostgresRecoveryEvidenceSchemaDown() string { return postgresRecoveryEvidenceSchemaDown }
func PostgresDeadLetterReplayReceiptSchemaUp() string {
	return postgresDeadLetterReplayReceiptSchemaUp
}
func PostgresDeadLetterReplayReceiptSchemaDown() string {
	return postgresDeadLetterReplayReceiptSchemaDown
}
func PostgresRetentionPlanningSchemaUp() string       { return postgresRetentionPlanningSchemaUp }
func PostgresRetentionPlanningSchemaDown() string     { return postgresRetentionPlanningSchemaDown }
func PostgresUnifiedBackgroundWorkSchemaUp() string   { return postgresUnifiedBackgroundWorkSchemaUp }
func PostgresUnifiedBackgroundWorkSchemaDown() string { return postgresUnifiedBackgroundWorkSchemaDown }
func PostgresBackgroundWorkStorageSchemaUp() string   { return postgresBackgroundWorkStorageSchemaUp }
func PostgresBackgroundWorkStorageSchemaDown() string { return postgresBackgroundWorkStorageSchemaDown }

var StandardTables = []string{
	"module_settings",
	"module_setting_versions",
	"scheduled_jobs",
	"job_runs",
	"event_outbox",
	"event_inbox",
	"module_purge_runs",
	"module_purge_steps",
	"idempotency_keys",
}

// CanonicalSchemaTables contains every physical table in PostgresSchemaUp.
// outbox_terminal_failures is a Base-managed companion of the event_outbox
// descriptor role, so modules do not declare or map it independently.
var CanonicalSchemaTables = append(append([]string{}, StandardTables...), "outbox_terminal_failures", "event_dead_letters", "transport_delivery_attempts", "transport_delivery_checkpoints", "retention_rule_manifests", "retention_event_contract_rules", "retention_legal_holds", "retention_dry_run_receipts", "background_worker_owners", "background_operation_commands", "background_job_catalog")

// RequiredTables returns the canonical tables needed by the declared
// capabilities, preserving StandardTables order.
func RequiredTables(capabilities []Capability) []string {
	required := map[string]bool{}
	for _, capability := range capabilities {
		switch capability {
		case CapabilitySettings:
			required["module_settings"] = true
			required["module_setting_versions"] = true
		case CapabilityScheduler:
			required["scheduled_jobs"] = true
			required["job_runs"] = true
		case CapabilityEvents:
			required["event_outbox"] = true
			required["event_inbox"] = true
		case CapabilityPurge:
			required["event_outbox"] = true
			required["event_inbox"] = true
			required["module_purge_runs"] = true
			required["module_purge_steps"] = true
		case CapabilityIdempotency:
			required["idempotency_keys"] = true
		}
	}
	result := make([]string, 0, len(required))
	for _, table := range StandardTables {
		if required[table] {
			result = append(result, table)
		}
	}
	return result
}

// RequiredTablesForDescriptor returns the canonical table roles owned by a
// descriptor. Event persistence is directional: publishers own an outbox and
// subscribers own an inbox.
func RequiredTablesForDescriptor(descriptor Descriptor) []string {
	required := map[string]bool{}
	for _, table := range RequiredTables(descriptor.Capabilities) {
		if table != "event_outbox" && table != "event_inbox" {
			required[table] = true
		}
	}
	if len(descriptor.PublishedEvents) > 0 {
		required["event_outbox"] = true
	}
	if len(descriptor.SubscribedEvents) > 0 {
		required["event_inbox"] = true
	}
	result := make([]string, 0, len(required))
	for _, table := range StandardTables {
		if required[table] {
			result = append(result, table)
		}
	}
	return result
}

var sqlIdentifierPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// IsStandardTable reports whether name is one of the canonical operational
// table roles owned by this contract.
func IsStandardTable(name string) bool {
	for _, table := range StandardTables {
		if name == table {
			return true
		}
	}
	return false
}

// IsCanonicalSchemaTable reports whether name is owned by the complete
// canonical module-operations schema, including physical companion tables.
func IsCanonicalSchemaTable(name string) bool {
	for _, table := range CanonicalSchemaTables {
		if name == table {
			return true
		}
	}
	return false
}
