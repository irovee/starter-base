package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irovee/starter-base/basemetadata"
)

func TestFinalExplicitIndexesUsesFinalMigrationState(t *testing.T) {
	dir := t.TempDir()
	migrations := filepath.Join(dir, "migrations")
	if err := os.Mkdir(migrations, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(migrations, "000001_indexes.up.sql"), `
-- initial indexes
CREATE INDEX IF NOT EXISTS idx_documents_created ON documents (created_at);
CREATE INDEX IF NOT EXISTS idx_documents_status ON documents (status);
`)
	writeTestFile(t, filepath.Join(migrations, "000002_cleanup.up.sql"), `
DROP INDEX IF EXISTS idx_documents_created;
CREATE INDEX IF NOT EXISTS idx_documents_updated ON documents (updated_at DESC, id DESC) WHERE deleted_at IS NULL;
`)
	indexes, err := finalExplicitIndexes(migrations)
	if err != nil {
		t.Fatal(err)
	}
	if len(indexes["documents"]) != 2 {
		t.Fatalf("final indexes = %#v", indexes["documents"])
	}
	for _, index := range indexes["documents"] {
		if index.Name == "idx_documents_created" {
			t.Fatal("dropped index remained in final state")
		}
	}
}

func TestQueryIndexCatalogValidatorDetectsEquivalentIndexes(t *testing.T) {
	dir := t.TempDir()
	catalog := `version: base.query-index-catalog.v1
module: sample
tables:
  - table: documents
    resource: Document
    primary_key: id
    workloads:
      - name: crud.list.by_id
        purpose: stable list
        uses_primary_key: true
    schema_indexes:
      - name: idx_documents_created
        definition: CREATE INDEX idx_documents_created ON documents (created_at)
        source: 1.up.sql
      - name: idx_documents_created_duplicate
        definition: CREATE INDEX idx_documents_created_duplicate ON documents (created_at)
        source: 2.up.sql
`
	writeTestFile(t, filepath.Join(dir, queryIndexCatalogFile), catalog)
	err := validateQueryIndexCatalog(dir, false)
	if err == nil || !strings.Contains(err.Error(), "equivalent indexes") {
		t.Fatalf("expected equivalent index error, got %v", err)
	}
}

func TestWriteQueryIndexCatalogIncludesWorkloadAndPrivateTable(t *testing.T) {
	dir := t.TempDir()
	migrations := filepath.Join(dir, "migrations")
	if err := os.Mkdir(migrations, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(migrations, "000001_indexes.up.sql"), `CREATE INDEX idx_receipts_provider ON provider_receipts (provider_id);`)
	resources := []resourceDefinitionExport{{Resource: basemetadata.ResourceDefinition{
		Name: "Document", TableName: "documents", PrimaryKey: "id",
		QueryWorkloads: []basemetadata.QueryWorkloadDefinition{{Name: "crud.list.by_id", Purpose: "stable list", UsesPrimaryKey: true}},
	}}}
	if err := writeQueryIndexCatalog(dir, resources); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(filepath.Join(dir, queryIndexCatalogFile))
	if err != nil {
		t.Fatal(err)
	}
	text := string(contents)
	if !strings.Contains(text, "crud.list.by_id") || !strings.Contains(text, "PRIVATE_OR_LEGACY_TABLE") || !strings.Contains(text, "provider_receipts") {
		t.Fatalf("catalog missing workload/private table:\n%s", text)
	}
}

func TestCleanupEquivalentIndexesWritesReversibleAdditiveMigration(t *testing.T) {
	dir := t.TempDir()
	migrations := filepath.Join(dir, "migrations")
	if err := os.Mkdir(migrations, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(migrations, "000007_indexes.up.sql"), `
CREATE INDEX idx_documents_tenant ON documents (tenant_id);
CREATE INDEX idx_documents_tenant_id ON documents (tenant_id);
CREATE UNIQUE INDEX uq_documents_id_tenant ON documents (id, tenant_id);
CREATE UNIQUE INDEX uniq_documents_id_tenant ON documents (id, tenant_id);
`)
	if err := cleanupIndexes(dir, true, false); err != nil {
		t.Fatal(err)
	}
	up, err := os.ReadFile(filepath.Join(migrations, "000008_drop_equivalent_indexes.up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	down, err := os.ReadFile(filepath.Join(migrations, "000008_drop_equivalent_indexes.down.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(up), "DROP INDEX IF EXISTS idx_documents_tenant;") || !strings.Contains(string(up), "retained idx_documents_tenant_id") {
		t.Fatalf("unexpected cleanup migration:\n%s", up)
	}
	if !strings.HasPrefix(string(up), "-- base:allow-drop\n") {
		t.Fatalf("cleanup migration must carry reviewed drop annotation:\n%s", up)
	}
	if strings.Contains(string(up), "DROP INDEX IF EXISTS uq_documents_id_tenant") {
		t.Fatalf("cleanup migration must not drop dependency-bearing unique indexes:\n%s", up)
	}
	if !strings.Contains(string(down), "DO $$ BEGIN IF to_regclass('documents') IS NOT NULL THEN CREATE INDEX idx_documents_tenant ON documents (tenant_id); END IF; END $$;") {
		t.Fatalf("unexpected rollback migration:\n%s", down)
	}
}

func TestCleanupIndexesRemovesOnlyUnclaimedResourceAuditTimestamps(t *testing.T) {
	dir := t.TempDir()
	migrations := filepath.Join(dir, "migrations")
	if err := os.Mkdir(migrations, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(migrations, "000001_indexes.up.sql"), `
CREATE INDEX idx_documents_created_at ON documents (created_at);
CREATE INDEX idx_documents_updated_at ON documents (updated_at);
CREATE INDEX idx_documents_updated_partial ON documents (updated_at) WHERE deleted_at IS NULL;
CREATE INDEX idx_private_created_at ON private_receipts (created_at);
`)
	writeTestFile(t, filepath.Join(dir, queryIndexCatalogFile), `version: base.query-index-catalog.v1
module: sample
tables:
  - table: documents
    resource: Document
    primary_key: id
    workloads:
      - name: sync.changed
        purpose: changed rows
        index:
          name: idx_documents_updated_at
          columns:
            - field: updated_at
              direction: ASC
  - table: private_receipts
    resource: PRIVATE_OR_LEGACY_TABLE
    primary_key: ""
    workloads: []
`)
	if err := cleanupIndexes(dir, true, true); err != nil {
		t.Fatal(err)
	}
	up, err := os.ReadFile(filepath.Join(migrations, "000002_cleanup_workload_indexes.up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(up)
	if !strings.Contains(text, "DROP INDEX IF EXISTS idx_documents_created_at") {
		t.Fatalf("created_at index not removed:\n%s", text)
	}
	for _, protected := range []string{"idx_documents_updated_at", "idx_documents_updated_partial", "idx_private_created_at"} {
		if strings.Contains(text, "DROP INDEX IF EXISTS "+protected) {
			t.Fatalf("protected index %s was removed:\n%s", protected, text)
		}
	}
}

func writeTestFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}
