package migration

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/irovee/starter-base/basemetadata"
)

func TestValidateDirReportsMissingPairsEmptyFilesAndUnsafeDrop(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_users.up.sql", "CREATE TABLE IF NOT EXISTS users (id text);")
	writeMigration(t, dir, "000002_drop_users.up.sql", "DROP TABLE users;")
	writeMigration(t, dir, "000002_drop_users.down.sql", "")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	for _, message := range []string{
		"migration file is empty",
		"unsafe DROP requires base:allow-drop annotation",
		"DROP TABLE/INDEX/TYPE requires IF EXISTS",
		"missing down migration",
	} {
		if !hasValidationError(errs, message) {
			t.Fatalf("expected validation error %q, got %#v", message, errs)
		}
	}
}

func TestValidateDirAllowsAnnotatedDrop(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_drop_users.up.sql", "-- base:allow-drop\nDROP TABLE IF EXISTS users;")
	writeMigration(t, dir, "000001_drop_users.down.sql", "CREATE TABLE IF NOT EXISTS users (id text);")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("expected no validation errors, got %#v", errs)
	}
}

func TestValidateNoPersistentRoutinesRejectsCreatedRoutinesAndTriggers(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		"function.sql":      "CREATE FUNCTION owned_fn() RETURNS void LANGUAGE sql AS $$ SELECT 1 $$;",
		"replace.sql":       "CREATE OR REPLACE FUNCTION owned_replace() RETURNS void LANGUAGE sql AS $$ SELECT 1 $$;",
		"procedure.sql":     "CREATE PROCEDURE owned_proc() LANGUAGE sql AS $$ SELECT 1 $$;",
		"trigger.sql":       "CREATE TRIGGER owned_trigger BEFORE UPDATE ON records EXECUTE FUNCTION owned_fn();",
		"event_trigger.sql": "CREATE EVENT TRIGGER owned_event ON ddl_command_end EXECUTE FUNCTION owned_fn();",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	errs, err := ValidateNoPersistentRoutines(root)
	if err != nil {
		t.Fatalf("validate routines: %v", err)
	}
	if len(errs) != 5 {
		t.Fatalf("expected five violations, got %#v", errs)
	}
	for _, validationErr := range errs {
		if !IsPersistentRoutineViolation(validationErr) {
			t.Fatalf("expected persistent routine violation, got %#v", validationErr)
		}
	}
}

func TestValidateNoPersistentRoutinesAllowsDeclarativeAndMigrationOnlySQL(t *testing.T) {
	root := t.TempDir()
	body := `
-- CREATE FUNCTION ignored_comment();
DO $$ BEGIN PERFORM pg_advisory_xact_lock(1); END $$;
SELECT lower(name), current_setting('app.tenant_id', true) FROM records;
DROP TRIGGER IF EXISTS legacy_trigger ON records;
DROP FUNCTION IF EXISTS legacy_function();
CREATE EXTENSION IF NOT EXISTS btree_gist;
`
	if err := os.WriteFile(filepath.Join(root, "allowed.sql"), []byte(body), 0o600); err != nil {
		t.Fatalf("write sql: %v", err)
	}

	errs, err := ValidateNoPersistentRoutines(root)
	if err != nil {
		t.Fatalf("validate routines: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("expected no violations, got %#v", errs)
	}
}

func TestValidateDirReportsDuplicateVersionNames(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_users.up.sql", "CREATE TABLE users (id text);")
	writeMigration(t, dir, "000001_create_accounts.down.sql", "DROP TABLE accounts; -- base:allow-drop")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if !hasValidationError(errs, "duplicate migration version uses different names") {
		t.Fatalf("expected duplicate version name error, got %#v", errs)
	}
}

func TestValidateDirReportsNonTransactionalStatements(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_index_users.up.sql", "CREATE INDEX CONCURRENTLY users_email_idx ON users (email);")
	writeMigration(t, dir, "000001_index_users.down.sql", "-- base:non-transactional\nDROP INDEX CONCURRENTLY users_email_idx;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if !hasValidationError(errs, "non-transactional statement requires base:non-transactional annotation") {
		t.Fatalf("expected non-transactional error, got %#v", errs)
	}
}

func TestValidateDirReportsInvalidIndexNames(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_index_users.up.sql", "CREATE INDEX users_email_idx ON users (email);")
	writeMigration(t, dir, "000001_index_users.down.sql", "-- base:allow-drop\nDROP INDEX users_email_idx;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if !hasValidationError(errs, "index name must start with idx_") {
		t.Fatalf("expected index name error, got %#v", errs)
	}
}

func TestValidateDirReportsMissingCreateIfNotExists(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_users.up.sql", "CREATE TABLE users (id text);")
	writeMigration(t, dir, "000001_create_users.down.sql", "-- base:allow-drop\nDROP TABLE IF EXISTS users;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if !hasValidationError(errs, "CREATE TABLE requires IF NOT EXISTS") {
		t.Fatalf("expected CREATE TABLE idempotency error, got %#v", errs)
	}
}

func TestValidateDirReportsMissingDropIfExists(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_users.up.sql", "CREATE TABLE IF NOT EXISTS users (id text);")
	writeMigration(t, dir, "000001_create_users.down.sql", "-- base:allow-drop\nDROP TABLE users;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if !hasValidationError(errs, "DROP TABLE/INDEX/TYPE requires IF EXISTS") {
		t.Fatalf("expected DROP idempotency error, got %#v", errs)
	}
}

func TestValidateDirReportsMissingColumnIfClauses(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_columns.up.sql", "ALTER TABLE users ADD COLUMN name text;")
	writeMigration(t, dir, "000001_columns.down.sql", "-- base:allow-drop\nALTER TABLE users DROP COLUMN name;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if !hasValidationError(errs, "ADD COLUMN requires IF NOT EXISTS") {
		t.Fatalf("expected ADD COLUMN idempotency error, got %#v", errs)
	}
	if !hasValidationError(errs, "DROP COLUMN requires IF EXISTS") {
		t.Fatalf("expected DROP COLUMN idempotency error, got %#v", errs)
	}
}

func TestValidateDirReportsNoOpDownWithoutIrreversibleAnnotation(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_users.up.sql", "CREATE TABLE IF NOT EXISTS users (id text);")
	writeMigration(t, dir, "000001_create_users.down.sql", "-- no-op rollback")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if !hasValidationError(errs, "no-op down migration requires base:irreversible annotation") {
		t.Fatalf("expected irreversible annotation error, got %#v", errs)
	}
}

func TestValidateDirAllowsAnnotatedNoOpDown(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_users.up.sql", "CREATE TABLE IF NOT EXISTS users (id text);")
	writeMigration(t, dir, "000001_create_users.down.sql", "-- base:irreversible\n-- no-op rollback")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("expected no validation errors, got %#v", errs)
	}
}

func TestValidateDirAllowsNamedIndexes(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_index_users.up.sql", "CREATE UNIQUE INDEX IF NOT EXISTS uniq_users_email ON users (email);")
	writeMigration(t, dir, "000001_index_users.down.sql", "-- base:allow-drop\nDROP INDEX IF EXISTS uniq_users_email;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("expected no validation errors, got %#v", errs)
	}
}

func TestValidateDirAllowsUQNamedUniqueIndexes(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_index_users.up.sql", "CREATE UNIQUE INDEX IF NOT EXISTS uq_users_email ON users (email);")
	writeMigration(t, dir, "000001_index_users.down.sql", "-- base:allow-drop\nDROP INDEX IF EXISTS uq_users_email;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("expected no validation errors, got %#v", errs)
	}
}

func TestValidateDirReportsInvalidConstraintNames(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_constraints.up.sql", `
CREATE TABLE users (
	id text PRIMARY KEY,
	org_id text,
	CONSTRAINT users_org_fk FOREIGN KEY (org_id) REFERENCES orgs(id),
	CONSTRAINT users_email_check CHECK (id <> '')
);`)
	writeMigration(t, dir, "000001_constraints.down.sql", "-- base:allow-drop\nDROP TABLE users;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if !hasValidationError(errs, "constraint name must start with fk_") {
		t.Fatalf("expected fk constraint name error, got %#v", errs)
	}
	if !hasValidationError(errs, "constraint name must start with chk_") {
		t.Fatalf("expected check constraint name error, got %#v", errs)
	}
}

func TestValidateDirReportsNotNullAddColumnWithoutBackfillAnnotation(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_add_name.up.sql", "ALTER TABLE users ADD COLUMN name text NOT NULL;")
	writeMigration(t, dir, "000001_add_name.down.sql", "-- base:allow-drop\nALTER TABLE users DROP COLUMN name;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if !hasValidationError(errs, "ADD COLUMN NOT NULL requires base:not-null-backfill annotation") {
		t.Fatalf("expected not-null backfill error, got %#v", errs)
	}
}

func TestValidateDirAllowsAnnotatedNotNullAddColumn(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_add_name.up.sql", "-- base:not-null-backfill\nALTER TABLE users ADD COLUMN IF NOT EXISTS name text NOT NULL;")
	writeMigration(t, dir, "000001_add_name.down.sql", "-- base:allow-drop\nALTER TABLE users DROP COLUMN IF EXISTS name;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("expected no validation errors, got %#v", errs)
	}
}

func TestValidateMetadataSQLReportsMissingTableAndColumn(t *testing.T) {
	errs := ValidateMetadataSQL(map[string]string{
		"000001_create_documents.up.sql": "CREATE TABLE IF NOT EXISTS documents (id text PRIMARY KEY);",
	}, []basemetadata.ResourceDefinition{
		metadataResource("comments", "id"),
		metadataResource("documents", "id", "body"),
	})

	if !hasValidationError(errs, "metadata table is missing from migrations") {
		t.Fatalf("expected missing table error, got %#v", errs)
	}
	if !hasValidationError(errs, "metadata column is missing from migrations: body") {
		t.Fatalf("expected missing column error, got %#v", errs)
	}
}

func TestValidateMetadataSQLReportsScopeColumnPresence(t *testing.T) {
	resource := metadataResource("documents", "id", "body")
	resource.Tenant = &basemetadata.TenantDefinition{
		Enabled:  true,
		Column:   "tenant_id",
		Required: true,
		Header:   "X-TENANT-ID",
	}
	errs := ValidateMetadataSQL(map[string]string{
		"000001_create_documents.up.sql": "CREATE TABLE IF NOT EXISTS documents (id text PRIMARY KEY, body text);",
	}, []basemetadata.ResourceDefinition{resource})

	if !hasValidationError(errs, "scope column is missing from migrations") {
		t.Fatalf("expected scope column error, got %#v", errs)
	}
}

func TestValidateMetadataSQLLeavesTenantPolicyToEnterprise(t *testing.T) {
	resource := metadataResource("documents", "id", "tenant_id", "body")
	resource.Tenant = &basemetadata.TenantDefinition{
		Enabled:  true,
		Column:   "tenant_id",
		Required: true,
		Header:   "X-TENANT-ID",
	}
	errs := ValidateMetadataSQL(map[string]string{
		"000001_create_documents.up.sql": "CREATE TABLE IF NOT EXISTS documents (id text PRIMARY KEY, tenant_id text, body text);",
	}, []basemetadata.ResourceDefinition{resource})

	if hasValidationError(errs, "tenant column must be NOT NULL") || hasValidationError(errs, "tenant column requires supporting index") {
		t.Fatalf("tenant NOT NULL/index policy lives in the enterprise wrapper, got %#v", errs)
	}
}

func TestValidateMetadataSQLAllowsTenantColumnWithNotNullAndIndex(t *testing.T) {
	resource := metadataResource("documents", "id", "tenant_id", "body")
	resource.Tenant = &basemetadata.TenantDefinition{
		Enabled:  true,
		Column:   "tenant_id",
		Required: true,
		Header:   "X-TENANT-ID",
	}
	errs := ValidateMetadataSQL(map[string]string{
		"000001_create_documents.up.sql": `
CREATE TABLE IF NOT EXISTS documents (id text PRIMARY KEY, tenant_id text NOT NULL, body text);
CREATE INDEX IF NOT EXISTS idx_documents_tenant_id ON documents (tenant_id);
`,
	}, []basemetadata.ResourceDefinition{resource})

	if len(errs) != 0 {
		t.Fatalf("expected no metadata errors, got %#v", errs)
	}
}

func TestValidateMetadataSQLRequiresFilterSortIndexes(t *testing.T) {
	resource := metadataResource("documents", "id", "title")
	title := resource.Fields["title"]
	title.Filterable = true
	title.Sortable = true
	resource.Fields["title"] = title

	errs := ValidateMetadataSQL(map[string]string{
		"000001_create_documents.up.sql": "CREATE TABLE IF NOT EXISTS documents (id text PRIMARY KEY, title text);",
	}, []basemetadata.ResourceDefinition{resource})

	if !hasValidationError(errs, "filter/sort column requires supporting index: title") {
		t.Fatalf("expected filter/sort index error, got %#v", errs)
	}
}

func TestValidateDirReportsForeignKeyWithoutSupportingIndex(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_comments.up.sql", `
CREATE TABLE comments (
	id text PRIMARY KEY,
	document_id text REFERENCES documents(id)
);`)
	writeMigration(t, dir, "000001_create_comments.down.sql", "-- base:allow-drop\nDROP TABLE comments;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if !hasValidationError(errs, "foreign key column requires supporting index") {
		t.Fatalf("expected fk index error, got %#v", errs)
	}
}

func TestValidateDirAcceptsForeignKeyIndexFromLaterMigration(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_comments.up.sql", `
CREATE TABLE comments (
	id text PRIMARY KEY,
	document_id text REFERENCES documents(id)
);`)
	writeMigration(t, dir, "000001_create_comments.down.sql", "-- base:allow-drop\nDROP TABLE comments;")
	writeMigration(t, dir, "000002_index_comments.up.sql", "CREATE INDEX IF NOT EXISTS idx_comments_document_id ON comments (document_id);")
	writeMigration(t, dir, "000002_index_comments.down.sql", "-- base:allow-drop\nDROP INDEX idx_comments_document_id;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if hasValidationError(errs, "foreign key column requires supporting index") {
		t.Fatalf("expected fk index to satisfy validation, got %#v", errs)
	}
}

func TestValidateDirAllowsAnnotatedMissingForeignKeyIndex(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_comments.up.sql", `
-- base:allow-missing-fk-index
CREATE TABLE comments (
	id text PRIMARY KEY,
	document_id text REFERENCES documents(id)
);`)
	writeMigration(t, dir, "000001_create_comments.down.sql", "-- base:allow-drop\nDROP TABLE comments;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if hasValidationError(errs, "foreign key column requires supporting index") {
		t.Fatalf("expected annotation to allow missing fk index, got %#v", errs)
	}
}

func TestValidateDirLeavesTenantIndexPolicyToEnterprise(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_projects.up.sql", `
CREATE TABLE IF NOT EXISTS projects (
	id text PRIMARY KEY,
	tenant_id text NOT NULL
);`)
	writeMigration(t, dir, "000001_create_projects.down.sql", "-- base:allow-drop\nDROP TABLE IF EXISTS projects;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if hasValidationError(errs, "tenant column requires supporting index") {
		t.Fatalf("tenant index policy lives in the enterprise wrapper, got %#v", errs)
	}
}

func TestValidateDirReportsSoftDeleteColumnWithoutSupportingIndex(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_projects.up.sql", `
CREATE TABLE IF NOT EXISTS projects (
	id text PRIMARY KEY,
	deleted_at timestamptz
);`)
	writeMigration(t, dir, "000001_create_projects.down.sql", "-- base:allow-drop\nDROP TABLE IF EXISTS projects;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if !hasValidationError(errs, "soft-delete column requires supporting index") {
		t.Fatalf("expected soft-delete index error, got %#v", errs)
	}
}

func TestValidateDirReportsCursorColumnWithoutSupportingIndex(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_projects.up.sql", `
CREATE TABLE IF NOT EXISTS projects (
	id text PRIMARY KEY,
	created_at timestamptz NOT NULL,
	updated_at timestamptz NOT NULL
);`)
	writeMigration(t, dir, "000001_create_projects.down.sql", "-- base:allow-drop\nDROP TABLE IF EXISTS projects;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if !hasValidationError(errs, "cursor/sort column requires supporting index") {
		t.Fatalf("expected cursor/sort index error, got %#v", errs)
	}
}

func TestValidateDirAcceptsPolicyIndexesFromLaterMigration(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_projects.up.sql", `
CREATE TABLE IF NOT EXISTS projects (
	id text PRIMARY KEY,
	tenant_id text NOT NULL,
	deleted_at timestamptz,
	created_at timestamptz NOT NULL
);`)
	writeMigration(t, dir, "000001_create_projects.down.sql", "-- base:allow-drop\nDROP TABLE IF EXISTS projects;")
	writeMigration(t, dir, "000002_index_projects.up.sql", `
CREATE INDEX IF NOT EXISTS idx_projects_tenant_id ON projects (tenant_id);
CREATE INDEX IF NOT EXISTS idx_projects_deleted_at ON projects (deleted_at);
CREATE INDEX IF NOT EXISTS idx_projects_created_at ON projects (created_at);
`)
	writeMigration(t, dir, "000002_index_projects.down.sql", `-- base:allow-drop
DROP INDEX IF EXISTS idx_projects_tenant_id;
DROP INDEX IF EXISTS idx_projects_deleted_at;
DROP INDEX IF EXISTS idx_projects_created_at;
`)

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	for _, message := range []string{
		"tenant column requires supporting index",
		"soft-delete column requires supporting index",
		"cursor/sort column requires supporting index",
	} {
		if hasValidationError(errs, message) {
			t.Fatalf("expected policy index to satisfy %q, got %#v", message, errs)
		}
	}
}

func TestValidateDirAllowsAnnotatedMissingPolicyIndexes(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "000001_create_projects.up.sql", `-- base:allow-missing-policy-index
CREATE TABLE IF NOT EXISTS projects (
	id text PRIMARY KEY,
	tenant_id text NOT NULL,
	created_at timestamptz NOT NULL
);`)
	writeMigration(t, dir, "000001_create_projects.down.sql", "-- base:allow-drop\nDROP TABLE IF EXISTS projects;")

	errs, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("validate dir: %v", err)
	}
	if hasValidationError(errs, "tenant column requires supporting index") || hasValidationError(errs, "cursor/sort column requires supporting index") {
		t.Fatalf("expected annotation to suppress policy index errors, got %#v", errs)
	}
}

func hasValidationError(errs []ValidationError, message string) bool {
	for _, err := range errs {
		if err.Message == message {
			return true
		}
	}
	return false
}

func metadataResource(table string, columns ...string) basemetadata.ResourceDefinition {
	fields := make(map[string]basemetadata.FieldDefinition, len(columns))
	for _, column := range columns {
		fields[column] = basemetadata.FieldDefinition{
			Name:         column,
			JSONName:     column,
			DBColumn:     column,
			DataType:     basemetadata.STRING,
			Requestable:  true,
			Responseable: true,
			Creatable:    true,
			Updatable:    true,
			Patchable:    column != "id",
			Selectable:   true,
		}
	}
	if field, ok := fields["id"]; ok {
		field.Requestable = false
		field.Creatable = false
		field.Updatable = false
		field.Patchable = false
		fields["id"] = field
	}
	return basemetadata.ResourceDefinition{
		Name:          table,
		TableName:     table,
		PrimaryKey:    "id",
		Fields:        fields,
		Relationships: map[string]basemetadata.RelationshipDefinition{},
		AllowedPaths:  map[string]basemetadata.PathDefinition{},
	}
}

func writeMigration(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatalf("write migration: %v", err)
	}
}
