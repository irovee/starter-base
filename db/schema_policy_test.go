package db

import (
	"reflect"
	"testing"
	"testing/fstest"
)

func TestSchemaModeForModule(t *testing.T) {
	t.Setenv("DB_SCHEMA_MODE", "migrate")
	t.Setenv("SUPPORT_DB_SCHEMA_MODE", "validate")

	mode, err := SchemaModeForModule("support")
	if err != nil {
		t.Fatalf("SchemaModeForModule: %v", err)
	}
	if mode != SchemaModeValidate {
		t.Fatalf("mode = %q, want %q", mode, SchemaModeValidate)
	}
}

func TestSchemaModeForModuleDefaultsToValidate(t *testing.T) {
	t.Setenv("DB_SCHEMA_MODE", "")
	t.Setenv("EXAMPLE_DB_SCHEMA_MODE", "")

	mode, err := SchemaModeForModule("example")
	if err != nil {
		t.Fatalf("SchemaModeForModule: %v", err)
	}
	if mode != SchemaModeValidate {
		t.Fatalf("mode = %q, want %q", mode, SchemaModeValidate)
	}
}

func TestSchemaModeForModuleRejectsUnknownMode(t *testing.T) {
	t.Setenv("DB_SCHEMA_MODE", "repair")
	if _, err := SchemaModeForModule("example"); err == nil {
		t.Fatal("expected invalid mode error")
	}
}

func TestExpectedMigrationVersion(t *testing.T) {
	migrations := fstest.MapFS{
		"migrations/000001_create.up.sql":   {Data: []byte("SELECT 1;")},
		"migrations/000001_create.down.sql": {Data: []byte("SELECT 1;")},
		"migrations/000009_sync.up.sql":     {Data: []byte("SELECT 1;")},
	}
	version, err := expectedMigrationVersion(migrations)
	if err != nil {
		t.Fatalf("expectedMigrationVersion: %v", err)
	}
	if version != 9 {
		t.Fatalf("version = %d, want 9", version)
	}
}

func TestSanitizedDatabaseIdentity(t *testing.T) {
	got := sanitizedDatabaseIdentity("postgres://user:secret@db.internal:5432/support?sslmode=require")
	if got != "db.internal:5432/support" {
		t.Fatalf("identity = %q", got)
	}
}

func TestValidateMigrationVersion(t *testing.T) {
	tests := []struct {
		name     string
		expected uint
		current  int64
		dirty    bool
		wantErr  bool
	}{
		{name: "exact", expected: 9, current: 9},
		{name: "ahead compatible", expected: 9, current: 10},
		{name: "behind", expected: 9, current: 8, wantErr: true},
		{name: "dirty", expected: 9, current: 9, dirty: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateMigrationVersion(tt.expected, tt.current, tt.dirty)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateMigrationVersion() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestMissingResourceSchema(t *testing.T) {
	required := map[string]map[string]struct{}{
		"support_sla_policies": {"id": {}, "created_by": {}},
		"support_tickets":      {"id": {}},
	}
	actual := map[string]map[string]struct{}{
		"support_sla_policies": {"id": {}},
	}
	want := []string{"column support_sla_policies.created_by", "table support_tickets"}
	if got := missingResourceSchema(required, actual); !reflect.DeepEqual(got, want) {
		t.Fatalf("missingResourceSchema() = %v, want %v", got, want)
	}
}
