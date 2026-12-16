package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteMigrationFilesAddsEAVTablesForExistingResource(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "000001_create_applications.up.sql"), []byte("CREATE TABLE applications (id VARCHAR(36) PRIMARY KEY);\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "000001_create_applications.down.sql"), []byte("DROP TABLE applications;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := writeMigrationFiles(dir, "Application", "applications", []fieldInfo{}, eavInfo{Enabled: true, EntityName: "applications"})
	if err != nil {
		t.Fatal(err)
	}
	for _, valueType := range []string{"text", "number", "temporal", "reference"} {
		matches, err := filepath.Glob(filepath.Join(dir, "*_create_applications_custom_"+valueType+"_values.up.sql"))
		if err != nil {
			t.Fatal(err)
		}
		if len(matches) != 1 {
			t.Fatalf("expected one %s EAV migration, got %d", valueType, len(matches))
		}
	}
}

func TestBuildEAVValueTableSQLUsesTypedColumns(t *testing.T) {
	tests := map[string]string{
		"text":      "value TEXT NOT NULL",
		"number":    "value NUMERIC(30,10) NOT NULL",
		"temporal":  "date_value DATE",
		"reference": "reference_type VARCHAR(20) NOT NULL",
	}
	for storageType, expected := range tests {
		t.Run(storageType, func(t *testing.T) {
			sql := buildEAVValueTableSQL("accounts_"+storageType+"_values", "accounts", storageType)
			if !strings.Contains(sql, expected) {
				t.Fatalf("generated SQL does not contain %q:\n%s", expected, sql)
			}
		})
	}
	setSQL := buildEAVValueTableSQL("accounts_custom_reference_values", "accounts", "reference")
	for _, expected := range []string{
		"id UUID PRIMARY KEY",
		"field_definition_id UUID NOT NULL",
		"value_index INTEGER NOT NULL DEFAULT 0",
		"(tenant_id, entity_type, entity_id, field_definition_id, option_id)",
	} {
		if !strings.Contains(setSQL, expected) {
			t.Fatalf("generated reference SQL does not contain %q:\n%s", expected, setSQL)
		}
	}
}

func TestBuildEAVValueTableSQLDoesNotIndexAuditTimestamps(t *testing.T) {
	for _, storageType := range []string{"text", "number", "temporal", "reference"} {
		sql := buildEAVValueTableSQL("accounts_custom_"+storageType+"_values", "accounts", storageType)
		for _, forbidden := range []string{"_created ON", "_updated ON", "_deleted ON"} {
			if strings.Contains(sql, forbidden) {
				t.Fatalf("generated %s EAV SQL contains implicit audit index %q:\n%s", storageType, forbidden, sql)
			}
		}
	}
}

func TestSubmissionCustomFieldsGenerateRepeatableSectionInfrastructure(t *testing.T) {
	dir := t.TempDir()
	if err := writeEAVValueMigrations(dir, eavInfo{Enabled: true, EntityName: "surveys", IdentityColumn: "survey_id", EnableSubmissions: true}, "surveys"); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*_create_custom_form_submission_infrastructure.up.sql"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected submission infrastructure migration, files=%v err=%v", files, err)
	}
	contents, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"CREATE TABLE IF NOT EXISTS custom_form_submissions", "CREATE TABLE IF NOT EXISTS custom_section_instances", "submission_id, section_id, instance_number"} {
		if !strings.Contains(string(contents), expected) {
			t.Fatalf("submission migration missing %q:\n%s", expected, contents)
		}
	}
	valueFiles, _ := filepath.Glob(filepath.Join(dir, "*_create_surveys_custom_text_values.up.sql"))
	valueSQL, err := os.ReadFile(valueFiles[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"form_submission_id UUID", "section_instance_id UUID", "num_nonnulls(survey_id, form_submission_id, section_instance_id) = 1"} {
		if !strings.Contains(string(valueSQL), expected) {
			t.Fatalf("submission-aware value table missing %q:\n%s", expected, valueSQL)
		}
	}
}

func TestEAVMigrationsUseConfiguredIdentifierAndActorTypes(t *testing.T) {
	dir := t.TempDir()
	definition := eavInfo{Enabled: true, EntityName: "users", IdentityColumn: "user_id", EnableSubmissions: true, IdentifierSQLType: "VARCHAR(36)", ActorSQLType: "VARCHAR(64)"}
	if err := writeEAVValueMigrations(dir, definition, "users"); err != nil {
		t.Fatal(err)
	}
	assertMigrationContains := func(pattern string, expected ...string) {
		t.Helper()
		files, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil || len(files) != 1 {
			t.Fatalf("expected one migration matching %q, files=%v err=%v", pattern, files, err)
		}
		contents, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		for _, fragment := range expected {
			if !strings.Contains(string(contents), fragment) {
				t.Fatalf("migration %s missing %q:\n%s", files[0], fragment, contents)
			}
		}
	}
	assertMigrationContains("*_create_custom_field_registry.up.sql", "field_definition_id VARCHAR(36) PRIMARY KEY")
	assertMigrationContains("*_create_custom_form_submission_infrastructure.up.sql", "id VARCHAR(36) PRIMARY KEY", "created_by VARCHAR(64) NOT NULL")
	assertMigrationContains("*_create_users_custom_text_values.up.sql", "tenant_id VARCHAR(36) NOT NULL", "form_submission_id VARCHAR(36)", "created_by VARCHAR(64) NOT NULL")
}

func TestEAVMigrationsRejectUnsafeConfiguredSQLType(t *testing.T) {
	err := writeEAVValueMigrations(t.TempDir(), eavInfo{Enabled: true, EntityName: "users", IdentifierSQLType: "UUID; DROP TABLE users"}, "users")
	if err == nil || !strings.Contains(err.Error(), "unsupported EAV SQL type") {
		t.Fatalf("expected unsafe EAV SQL type error, got %v", err)
	}
}
