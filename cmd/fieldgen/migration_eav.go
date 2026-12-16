package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var customValueGroups = []string{"text", "number", "temporal", "reference"}
var eavSQLTypePattern = regexp.MustCompile(`^VARCHAR\(([1-9][0-9]{0,3})\)$`)

func normalizeEAVSQLType(value, fallback string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(value))
	if normalized == "" {
		normalized = fallback
	}
	if normalized == "UUID" {
		return normalized, nil
	}
	match := eavSQLTypePattern.FindStringSubmatch(normalized)
	if len(match) == 2 {
		size, err := strconv.Atoi(match[1])
		if err == nil && size <= 1024 {
			return normalized, nil
		}
	}
	return "", fmt.Errorf("unsupported EAV SQL type %q: use UUID or VARCHAR(1..1024)", value)
}

func normalizeEAVSQLTypes(cfg eavInfo) (eavInfo, error) {
	identifierType, err := normalizeEAVSQLType(cfg.IdentifierSQLType, "UUID")
	if err != nil {
		return cfg, fmt.Errorf("identifier SQL type: %w", err)
	}
	actorType, err := normalizeEAVSQLType(cfg.ActorSQLType, "UUID")
	if err != nil {
		return cfg, fmt.Errorf("actor SQL type: %w", err)
	}
	cfg.IdentifierSQLType = identifierType
	cfg.ActorSQLType = actorType
	return cfg, nil
}

func writeEAVValueMigrations(dir string, cfg eavInfo, parentTable string) error {
	var err error
	cfg, err = normalizeEAVSQLTypes(cfg)
	if err != nil {
		return err
	}
	if err := writeCustomFieldRegistryMigration(dir, cfg); err != nil {
		return err
	}
	if cfg.EnableSubmissions {
		if err := writeCustomSubmissionMigrations(dir, cfg); err != nil {
			return err
		}
	}
	for _, group := range customValueGroups {
		if err := writeSingleEAVValueMigration(dir, cfg, parentTable, group); err != nil {
			return err
		}
	}
	return nil
}

func writeSingleEAVValueMigration(dir string, cfg eavInfo, parentTable, group string) error {
	tableName := cfg.EntityName + "_custom_" + group + "_values"
	name := "create_" + tableName
	skip, err := migrationFileExists(dir, name)
	if err != nil || skip {
		return err
	}
	version, err := nextMigrationVersion(dir)
	if err != nil {
		return err
	}
	upPath := filepath.Join(dir, fmt.Sprintf("%s_%s.up.sql", version, name))
	downPath := filepath.Join(dir, fmt.Sprintf("%s_%s.down.sql", version, name))
	if err := os.WriteFile(upPath, []byte(buildConfiguredEAVValueTableSQLWithTypes(tableName, parentTable, group, cfg.IdentityColumn, cfg.IncludeEntityType, cfg.EnableSubmissions, cfg.IdentifierSQLType, cfg.ActorSQLType)), 0o644); err != nil {
		return err
	}
	return os.WriteFile(downPath, []byte("-- base:allow-drop\nDROP TABLE IF EXISTS "+tableName+";\n"), 0o644)
}

func buildEAVValueTableSQL(tableName, parentTable, group string) string {
	return buildConfiguredEAVValueTableSQL(tableName, parentTable, group, "entity_id", true)
}

func buildConfiguredEAVValueTableSQL(tableName, parentTable, group, identityColumn string, includeEntityType bool) string {
	return buildConfiguredEAVValueTableSQLWithSubmissions(tableName, parentTable, group, identityColumn, includeEntityType, false)
}

func buildConfiguredEAVValueTableSQLWithSubmissions(tableName, parentTable, group, identityColumn string, includeEntityType, enableSubmissions bool) string {
	return buildConfiguredEAVValueTableSQLWithTypes(tableName, parentTable, group, identityColumn, includeEntityType, enableSubmissions, "UUID", "UUID")
}

func buildConfiguredEAVValueTableSQLWithTypes(tableName, parentTable, group, identityColumn string, includeEntityType, enableSubmissions bool, identifierSQLType, actorSQLType string) string {
	if identityColumn == "" {
		identityColumn = "entity_id"
	}
	discriminator := ""
	if includeEntityType {
		discriminator = "entity_type, "
	}
	ownerColumns := ""
	if includeEntityType {
		ownerColumns += "    entity_type VARCHAR(120) NOT NULL,\n"
	}
	ownerNullability := " NOT NULL"
	if enableSubmissions {
		ownerNullability = ""
	}
	ownerColumns += "    " + identityColumn + " " + identifierSQLType + ownerNullability + ",\n"
	if enableSubmissions {
		ownerColumns += "    form_submission_id " + identifierSQLType + ",\n    section_instance_id " + identifierSQLType + ",\n"
	}

	var valueColumns, checks string
	switch group {
	case "text":
		valueColumns = "    value TEXT NOT NULL,\n    is_encrypted BOOLEAN NOT NULL DEFAULT FALSE,\n    value_hash VARCHAR(128),\n    masked_value TEXT,\n    encryption_key_reference VARCHAR(240),\n"
	case "number":
		valueColumns = "    value_type VARCHAR(20) NOT NULL,\n    value NUMERIC(30,10) NOT NULL,\n"
		checks = ",\n    CONSTRAINT chk_" + tableName + "_type CHECK (value_type IN ('INTEGER','DECIMAL','MONEY','PERCENTAGE','BOOLEAN')),\n    CONSTRAINT chk_" + tableName + "_boolean CHECK (value_type <> 'BOOLEAN' OR value IN (0,1)),\n    CONSTRAINT chk_" + tableName + "_integer CHECK (value_type <> 'INTEGER' OR value = trunc(value))"
	case "temporal":
		valueColumns = "    temporal_type VARCHAR(20) NOT NULL,\n    date_value DATE,\n    time_value TIME,\n    datetime_value TIMESTAMPTZ,\n"
		checks = ",\n    CONSTRAINT chk_" + tableName + "_value CHECK ((temporal_type = 'DATE' AND date_value IS NOT NULL AND time_value IS NULL AND datetime_value IS NULL) OR (temporal_type = 'TIME' AND date_value IS NULL AND time_value IS NOT NULL AND datetime_value IS NULL) OR (temporal_type = 'DATETIME' AND date_value IS NULL AND time_value IS NULL AND datetime_value IS NOT NULL))"
	case "reference":
		valueColumns = "    reference_type VARCHAR(20) NOT NULL,\n    option_id " + identifierSQLType + ",\n    file_id " + identifierSQLType + ",\n    referenced_entity_type VARCHAR(120),\n    referenced_entity_id " + identifierSQLType + ",\n    display_value_snapshot TEXT,\n"
		checks = ",\n    CONSTRAINT chk_" + tableName + "_target CHECK ((reference_type = 'LOOKUP_OPTION' AND option_id IS NOT NULL AND file_id IS NULL AND referenced_entity_type IS NULL AND referenced_entity_id IS NULL) OR (reference_type = 'FILE' AND option_id IS NULL AND file_id IS NOT NULL AND referenced_entity_type IS NULL AND referenced_entity_id IS NULL) OR (reference_type = 'ENTITY' AND option_id IS NULL AND file_id IS NULL AND referenced_entity_type IS NOT NULL AND referenced_entity_id IS NOT NULL))"
	default:
		panic("unsupported custom value group: " + group)
	}

	var b strings.Builder
	b.WriteString("CREATE UNIQUE INDEX IF NOT EXISTS uq_" + parentTable + "_id_tenant ON " + parentTable + " (id, tenant_id);\n\n")
	b.WriteString("CREATE TABLE IF NOT EXISTS " + tableName + " (\n")
	b.WriteString("    id " + identifierSQLType + " PRIMARY KEY,\n    tenant_id " + identifierSQLType + " NOT NULL,\n")
	b.WriteString(ownerColumns)
	b.WriteString("    field_definition_id " + identifierSQLType + " NOT NULL,\n    field_definition_version_id " + identifierSQLType + " NOT NULL,\n    value_index INTEGER NOT NULL DEFAULT 0,\n")
	b.WriteString(valueColumns)
	b.WriteString("    schema_version INTEGER NOT NULL DEFAULT 1,\n    effective_from DATE NOT NULL DEFAULT CURRENT_DATE,\n    effective_to DATE,\n    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,\n    created_by " + actorSQLType + " NOT NULL,\n    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,\n    updated_by " + actorSQLType + " NOT NULL,\n    deleted_at TIMESTAMPTZ,\n    version BIGINT NOT NULL DEFAULT 0,\n")
	b.WriteString("    CONSTRAINT fk_" + tableName + "_entity FOREIGN KEY (" + identityColumn + ", tenant_id) REFERENCES " + parentTable + "(id, tenant_id) ON DELETE CASCADE,\n")
	b.WriteString("    CONSTRAINT fk_" + tableName + "_field FOREIGN KEY (field_definition_id, tenant_id) REFERENCES custom_field_registry_definitions(field_definition_id, tenant_id),\n")
	b.WriteString("    CONSTRAINT fk_" + tableName + "_field_version FOREIGN KEY (field_definition_version_id, field_definition_id, tenant_id) REFERENCES custom_field_registry_versions(field_definition_version_id, field_definition_id, tenant_id),\n")
	if enableSubmissions {
		b.WriteString("    CONSTRAINT fk_" + tableName + "_submission FOREIGN KEY (form_submission_id, tenant_id) REFERENCES custom_form_submissions(id, tenant_id) ON DELETE CASCADE,\n")
		b.WriteString("    CONSTRAINT fk_" + tableName + "_section_instance FOREIGN KEY (section_instance_id, tenant_id) REFERENCES custom_section_instances(id, tenant_id) ON DELETE CASCADE,\n")
		b.WriteString("    CONSTRAINT chk_" + tableName + "_owner CHECK (num_nonnulls(" + identityColumn + ", form_submission_id, section_instance_id) = 1),\n")
	}
	b.WriteString("    CONSTRAINT chk_" + tableName + "_index CHECK (value_index >= 0),\n    CONSTRAINT chk_" + tableName + "_dates CHECK (effective_to IS NULL OR effective_to > effective_from)")
	b.WriteString(checks)
	b.WriteString("\n);\n\n")
	b.WriteString("CREATE UNIQUE INDEX IF NOT EXISTS uq_" + tableName + "_current_index ON " + tableName + " (tenant_id, " + discriminator + identityColumn + ", field_definition_id, value_index) WHERE deleted_at IS NULL AND effective_to IS NULL;\n")
	b.WriteString("CREATE INDEX IF NOT EXISTS idx_" + tableName + "_entity_field ON " + tableName + " (tenant_id, " + discriminator + identityColumn + ", field_definition_id, value_index);\n")
	b.WriteString("CREATE INDEX IF NOT EXISTS idx_" + tableName + "_field_version_fk ON " + tableName + " (field_definition_version_id, field_definition_id, tenant_id);\n")
	b.WriteString("CREATE INDEX IF NOT EXISTS idx_" + tableName + "_field_fk ON " + tableName + " (field_definition_id, tenant_id);\n")
	b.WriteString("CREATE INDEX IF NOT EXISTS idx_" + tableName + "_entity_tenant ON " + tableName + " (" + identityColumn + ", tenant_id);\n")
	// Audit timestamps are evidence fields, not implicit query workloads. UUIDv7
	// identity provides the standard newest-first traversal and modules must add
	// a timestamp index only for a declared synchronization, retention, report,
	// or operational workload.
	if group == "reference" {
		b.WriteString("CREATE UNIQUE INDEX IF NOT EXISTS uq_" + tableName + "_current_option ON " + tableName + " (tenant_id, " + discriminator + identityColumn + ", field_definition_id, option_id) WHERE option_id IS NOT NULL AND deleted_at IS NULL AND effective_to IS NULL;\n")
	}
	return b.String()
}

func writeCustomFieldRegistryMigration(dir string, cfg eavInfo) error {
	const name = "create_custom_field_registry"
	skip, err := migrationFileExists(dir, name)
	if err != nil || skip {
		return err
	}
	version, err := nextMigrationVersion(dir)
	if err != nil {
		return err
	}
	up := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS custom_field_registry_definitions (
    field_definition_id %[1]s PRIMARY KEY,
    tenant_id %[1]s NOT NULL,
    entity_type VARCHAR(120) NOT NULL,
    code VARCHAR(180) NOT NULL,
    active_version_id %[1]s,
    status VARCHAR(20) NOT NULL,
    source_event_id %[1]s NOT NULL,
    source_updated_at TIMESTAMPTZ NOT NULL,
    synced_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_custom_field_registry_definition_tenant UNIQUE (field_definition_id, tenant_id),
    CONSTRAINT uq_custom_field_registry_code UNIQUE (tenant_id, entity_type, code),
    CONSTRAINT chk_custom_field_registry_definition_status CHECK (status IN ('DRAFT','ACTIVE','INACTIVE','ARCHIVED'))
);

CREATE TABLE IF NOT EXISTS custom_field_registry_versions (
    field_definition_version_id %[1]s PRIMARY KEY,
    tenant_id %[1]s NOT NULL,
    field_definition_id %[1]s NOT NULL,
    version_number INTEGER NOT NULL,
    data_type VARCHAR(40) NOT NULL,
    lookup_id %[1]s,
    entity_reference_type VARCHAR(160),
    value_scope VARCHAR(30) NOT NULL,
    is_multivalued BOOLEAN NOT NULL,
    is_sensitive BOOLEAN NOT NULL,
    is_encrypted BOOLEAN NOT NULL,
    is_searchable BOOLEAN NOT NULL,
    is_filterable BOOLEAN NOT NULL,
    is_sortable BOOLEAN NOT NULL,
    is_unique BOOLEAN NOT NULL,
    status VARCHAR(20) NOT NULL,
    checksum VARCHAR(64) NOT NULL,
    effective_from DATE NOT NULL,
    effective_to DATE,
    source_event_id %[1]s NOT NULL,
    source_updated_at TIMESTAMPTZ NOT NULL,
    synced_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_custom_field_registry_version_identity UNIQUE (field_definition_version_id, field_definition_id, tenant_id),
    CONSTRAINT uq_custom_field_registry_version_number UNIQUE (tenant_id, field_definition_id, version_number),
    CONSTRAINT fk_custom_field_registry_version_definition FOREIGN KEY (field_definition_id, tenant_id) REFERENCES custom_field_registry_definitions(field_definition_id, tenant_id),
    CONSTRAINT chk_custom_field_registry_version_status CHECK (status IN ('PUBLISHED','ARCHIVED')),
    CONSTRAINT chk_custom_field_registry_version_scope CHECK (value_scope IN ('ENTITY','SUBMISSION','SECTION_INSTANCE')),
    CONSTRAINT chk_custom_field_registry_version_dates CHECK (effective_to IS NULL OR effective_to > effective_from)
);

CREATE INDEX IF NOT EXISTS idx_custom_field_registry_versions_active ON custom_field_registry_versions (tenant_id, field_definition_id, status, effective_from DESC);
CREATE INDEX IF NOT EXISTS idx_custom_field_registry_definitions_tenant ON custom_field_registry_definitions (tenant_id);
CREATE INDEX IF NOT EXISTS idx_custom_field_registry_versions_definition_fk ON custom_field_registry_versions (field_definition_id, tenant_id);
`, cfg.IdentifierSQLType)
	down := "-- base:allow-drop\nDROP TABLE IF EXISTS custom_field_registry_versions;\nDROP TABLE IF EXISTS custom_field_registry_definitions;\n"
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s_%s.up.sql", version, name)), []byte(up), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s_%s.down.sql", version, name)), []byte(down), 0o644)
}

func writeCustomSubmissionMigrations(dir string, cfg eavInfo) error {
	const name = "create_custom_form_submission_infrastructure"
	skip, err := migrationFileExists(dir, name)
	if err != nil || skip {
		return err
	}
	version, err := nextMigrationVersion(dir)
	if err != nil {
		return err
	}
	up := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS custom_form_submissions (
    id %[1]s PRIMARY KEY,
    tenant_id %[1]s NOT NULL,
    form_id %[1]s NOT NULL,
    form_version_id %[1]s NOT NULL,
    entity_type VARCHAR(120) NOT NULL,
    entity_id %[1]s NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'DRAFT',
    submitted_at TIMESTAMPTZ,
    submitted_by %[2]s,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by %[2]s NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by %[2]s NOT NULL,
    deleted_at TIMESTAMPTZ,
    version BIGINT NOT NULL DEFAULT 0,
    CONSTRAINT uq_custom_form_submissions_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT chk_custom_form_submission_status CHECK (status IN ('DRAFT','SUBMITTED','APPROVED','REJECTED','ARCHIVED'))
);

CREATE TABLE IF NOT EXISTS custom_section_instances (
    id %[1]s PRIMARY KEY,
    tenant_id %[1]s NOT NULL,
    submission_id %[1]s NOT NULL,
    section_id %[1]s NOT NULL,
    instance_number INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by %[2]s NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by %[2]s NOT NULL,
    CONSTRAINT uq_custom_section_instances_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT fk_custom_section_instance_submission FOREIGN KEY (submission_id, tenant_id) REFERENCES custom_form_submissions(id, tenant_id) ON DELETE CASCADE,
    CONSTRAINT chk_custom_section_instance_number CHECK (instance_number >= 1),
    CONSTRAINT uq_custom_section_instance UNIQUE (tenant_id, submission_id, section_id, instance_number)
);

CREATE INDEX IF NOT EXISTS idx_custom_form_submissions_entity ON custom_form_submissions (tenant_id, entity_type, entity_id, created_at DESC);
`, cfg.IdentifierSQLType, cfg.ActorSQLType)
	down := "-- base:allow-drop\nDROP TABLE IF EXISTS custom_section_instances;\nDROP TABLE IF EXISTS custom_form_submissions;\n"
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s_%s.up.sql", version, name)), []byte(up), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s_%s.down.sql", version, name)), []byte(down), 0o644)
}
