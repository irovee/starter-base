package postgres

import (
	"strings"
	"testing"
)

func TestSchemaSQLUsesValidatedModulePrefix(t *testing.T) {
	sql, err := SchemaSQL("school")
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"school_saga_runs", "school_saga_steps", "school_saga_commands", "school_saga_history"} {
		if !strings.Contains(sql, table) {
			t.Fatalf("schema missing %s", table)
		}
	}
	for _, contract := range []string{"id uuid PRIMARY KEY", "tenant_id uuid NOT NULL", "run_id uuid NOT NULL", "uuid_extract_version(id) = 7", "uuid_extract_version(tenant_id) = 7"} {
		if !strings.Contains(sql, contract) {
			t.Fatalf("schema missing native UUID contract %q", contract)
		}
	}
	if _, err := SchemaSQL("school; DROP TABLE users"); err == nil {
		t.Fatal("unsafe prefix accepted")
	}
}
