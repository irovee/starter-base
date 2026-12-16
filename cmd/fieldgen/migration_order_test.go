package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestExistingPlaceholderAddsColumnsBeforeConstraints(t *testing.T) {
	dir := t.TempDir()
	baseline := filepath.Join(dir, "000001_create_children.up.sql")
	if err := os.WriteFile(baseline, []byte("CREATE TABLE IF NOT EXISTS children (\n  id UUID PRIMARY KEY,\n  tenant_id UUID NOT NULL\n);\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "000001_create_children.down.sql"), []byte("DROP TABLE children;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fields := []fieldInfo{{Name: "ParentID", Column: "parent_id", GoType: "string", GormType: "uuid", GormNotNull: true, FKTable: "parents", FKColumn: "id", FKColumns: []string{"parent_id"}, FKRefColumns: []string{"id"}}}
	if err := writeMigrationFiles(dir, "Child", "children", fields, eavInfo{}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var generated []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".up.sql") && !strings.HasPrefix(entry.Name(), "000001_") {
			generated = append(generated, entry.Name())
		}
	}
	sort.Strings(generated)
	if len(generated) != 2 || !strings.Contains(generated[0], "sync_schema") || !strings.Contains(generated[1], "add_constraints") {
		all := make([]string, 0, len(entries))
		for _, entry := range entries {
			all = append(all, entry.Name())
		}
		t.Fatalf("columns must precede constraints: generated=%v all=%v", generated, all)
	}
}
