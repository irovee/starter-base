package main

import (
	"go/ast"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irovee/starter-base/dbtest"
)

func integrityTestFields() []fieldInfo {
	return []fieldInfo{
		{Name: "ID", Column: "id", TypeExpr: ast.NewIdent("int"), GormPrimaryKey: true},
		{Name: "TenantID", Column: "tenant_id", TypeExpr: ast.NewIdent("int"), UniqueSpecs: []indexSpec{{Name: "uq_records_revision", Priority: 1, Scope: "all_rows"}}},
		{Name: "Revision", Column: "revision", TypeExpr: ast.NewIdent("int"), Checks: []checkConstraint{{Name: "ck_revision", Expression: "revision > 0"}}, UniqueSpecs: []indexSpec{{Name: "uq_records_revision", Priority: 2, Scope: "all_rows"}}},
		{Name: "DeletedAt", Column: "deleted_at", TypeExpr: timeTypeExpr()},
	}
}

func TestIntegrityDeclarationsRejectAmbiguity(t *testing.T) {
	for _, tag := range []string{"check:missing", "check:bad-name,x > 0", "check:ck,x > 0 -- comment", "uniqueIndex:uq_x,scope:unknown", "uniqueIndex:uq_x,scope:all_rows,where:x > 0"} {
		if err := validateIntegrityAttrs(parseGormAttrs(tag)); err == nil {
			t.Fatalf("accepted %s", tag)
		}
	}
	fields := integrityTestFields()
	fields[2].UniqueSpecs[0].Scope = "active_rows"
	if err := validateIntegrityFields(fields); err == nil {
		t.Fatal("accepted conflicting scope")
	}
	fields = integrityTestFields()
	fields[0].Checks = []checkConstraint{{Name: "ck_revision", Expression: "revision > 1"}}
	if err := validateIntegrityFields(fields); err == nil {
		t.Fatal("accepted conflicting check")
	}
}

func TestIntegrityConstraintHistoryIsTableScoped(t *testing.T) {
	sql := `CREATE TABLE records (id INTEGER);
ALTER TABLE unrelated ADD CONSTRAINT chk_shared CHECK (id > 0);
ALTER TABLE records ADD CONSTRAINT chk_own CHECK (id > 0);`
	names := extractTableConstraintNames(sql, "records")
	if len(names) != 1 || names[0] != "chk_own" {
		t.Fatalf("unscoped constraint history: %v", names)
	}
}

func TestIntegrityCanonicalProjectionAndIncrementalPredicates(t *testing.T) {
	field, err := fieldInfoFromResourceField(metadataFieldDefinition{Name: "Revision", DBColumn: "revision", GoType: "int", GORMOptions: "check:ck_revision,revision > 0;uniqueIndex:uq_revision,scope:all_rows"})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, entityGORMTag(field), "check:ck_revision,revision > 0")
	assertContains(t, entityGORMTag(field), "scope:all_rows")
	for _, scope := range []string{"", "all_rows", "active_rows"} {
		fields := integrityTestFields()
		fields[1].UniqueSpecs[0].Scope, fields[2].UniqueSpecs[0].Scope = scope, scope
		fresh := buildIndexSQL("records", fields)
		incremental := buildIncrementalSchemaSQL("records", fields, existingTableSchema{})
		for _, line := range strings.Split(strings.TrimSpace(fresh), "\n") {
			assertContains(t, incremental, line)
		}
	}
}

func TestIntegrityUpgradeReversibleAndRegenerationStable(t *testing.T) {
	dir := t.TempDir()
	fields := integrityTestFields()
	legacy := integrityTestFields()
	legacy[2].Checks = nil
	legacy[1].UniqueSpecs[0].Scope, legacy[2].UniqueSpecs[0].Scope = "", ""
	if err := writeMigrationFiles(dir, "Record", "records", legacy, eavInfo{}); err != nil {
		t.Fatal(err)
	}
	before := readMigrationFiles(t, dir)
	if err := writeMigrationFiles(dir, "Record", "records", fields, eavInfo{}); err != nil {
		t.Fatal(err)
	}
	after := readMigrationFiles(t, dir)
	if len(after) != len(before)+2 {
		t.Fatalf("expected one additive pair: %d -> %d", len(before), len(after))
	}
	for name, content := range before {
		if after[name] != content {
			t.Fatalf("rewrote %s", name)
		}
	}
	for name, content := range after {
		if !strings.Contains(name, "sync_integrity") {
			continue
		}
		if strings.HasSuffix(name, ".up.sql") {
			assertContains(t, content, "CREATE UNIQUE INDEX IF NOT EXISTS uq_records_revision ON records (tenant_id, revision);")
			assertContains(t, content, "ADD CONSTRAINT ck_revision CHECK (revision > 0)")
		} else {
			assertContains(t, content, "WHERE deleted_at IS NULL")
			assertContains(t, content, "DROP CONSTRAINT IF EXISTS ck_revision")
		}
	}
	if err := writeMigrationFiles(dir, "Record", "records", fields, eavInfo{}); err != nil {
		t.Fatal(err)
	}
	if got := readMigrationFiles(t, dir); len(got) != len(after) {
		t.Fatal("regeneration added migrations")
	}
	fields[2].Checks[0].Expression = "revision > 1"
	if err := writeMigrationFiles(dir, "Record", "records", fields, eavInfo{}); err != nil {
		t.Fatal(err)
	}
	if got := readMigrationFiles(t, dir); len(got) != len(after)+2 {
		t.Fatal("changed check not migrated")
	}
}

func readMigrationFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(path)] = string(data)
	}
	return out
}

func TestGeneratedIntegrityFreshPostgreSQL18(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	dir := t.TempDir()
	fields := integrityTestFields()
	if err := writeMigrationFiles(dir, "Record", "records", fields, eavInfo{}); err != nil {
		t.Fatal(err)
	}
	apply := func(down bool) {
		suffix := ".up.sql"
		if down {
			suffix = ".down.sql"
		}
		paths, err := filepath.Glob(filepath.Join(dir, "*"+suffix))
		if err != nil {
			t.Fatal(err)
		}
		if down {
			for i, j := 0, len(paths)-1; i < j; i, j = i+1, j-1 {
				paths[i], paths[j] = paths[j], paths[i]
			}
		}
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			pg.ExecSQL(t, string(data))
		}
	}
	apply(false)
	pg.ExecSQL(t, "INSERT INTO records (id,tenant_id,revision,deleted_at) VALUES (1,1,1,now())")
	if err := pg.DB.Exec("INSERT INTO records (id,tenant_id,revision) VALUES (2,1,1)").Error; err == nil {
		t.Fatal("permanent duplicate accepted")
	}
	if err := pg.DB.Exec("INSERT INTO records (id,tenant_id,revision) VALUES (3,1,0)").Error; err == nil {
		t.Fatal("invalid revision accepted")
	}
	pg.ExecSQL(t, "INSERT INTO records (id,tenant_id,revision) VALUES (4,2,1)")
	apply(true)
	apply(false)
	var count int64
	if err := pg.DB.Raw("SELECT count(*) FROM records").Scan(&count).Error; err != nil || count != 0 {
		t.Fatalf("clean reapply: %d %v", count, err)
	}
}
