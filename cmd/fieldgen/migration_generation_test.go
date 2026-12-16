package main

import (
	"go/ast"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildCreateTableSQLIncludesColumnsAndDefersIndexes(t *testing.T) {
	fields := []fieldInfo{
		{Name: "ID", Column: "id", TypeExpr: ast.NewIdent("string"), GormSize: "36", GormPrimaryKey: true},
		{Name: "CreatedAt", Column: "created_at", TypeExpr: timeTypeExpr(), GormNotNull: true},
		{Name: "CreatedBy", Column: "created_by", TypeExpr: ast.NewIdent("string"), GormSize: "64", GormNotNull: true, GormDefault: "''"},
		{Name: "Email", Column: "email", TypeExpr: ast.NewIdent("string"), GormSize: "255", GormNotNull: true, Unique: true},
		{Name: "AuthorID", Column: "author_id", TypeExpr: ast.NewIdent("string"), GormSize: "36", Index: true, IndexName: "idx_documents_author"},
	}

	sql, err := buildCreateTableSQL("documents", fields)
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, sql, "-- base:allow-missing-fk-index")
	assertContains(t, sql, "-- base:allow-missing-policy-index")
	assertContains(t, sql, "id VARCHAR(36) PRIMARY KEY")
	assertContains(t, sql, "created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()")
	assertContains(t, sql, "created_by VARCHAR(64) NOT NULL DEFAULT ''")
	assertContains(t, sql, "email VARCHAR(255) NOT NULL")
	if strings.Contains(sql, "CREATE INDEX") {
		t.Fatalf("create-table migration must defer secondary indexes:\n%s", sql)
	}
	indexSQL := buildIndexSQL("documents", fields)
	assertContains(t, indexSQL, "CREATE INDEX IF NOT EXISTS idx_documents_author ON documents (author_id);")
	assertContains(t, indexSQL, "CREATE UNIQUE INDEX IF NOT EXISTS uniq_documents_email ON documents (email);")
}

func TestBuildIndexSQLUsesPartialUniquenessForSoftDeletedResources(t *testing.T) {
	fields := []fieldInfo{
		{Name: "TenantID", Column: "tenant_id", TypeExpr: ast.NewIdent("string"), Unique: true, UniqueIndex: "uq_documents_code", UniquePriority: 1},
		{Name: "Code", Column: "code", TypeExpr: ast.NewIdent("string"), Unique: true, UniqueIndex: "uq_documents_code", UniquePriority: 2},
		{Name: "DeletedAt", Column: "deleted_at", TypeExpr: timeTypeExpr()},
	}

	assertContains(t, buildIndexSQL("documents", fields), "CREATE UNIQUE INDEX IF NOT EXISTS uq_documents_code ON documents (tenant_id, code) WHERE deleted_at IS NULL;")
}

func TestApplyQueryWorkloadIndexesBuildsOrderedPartialCompositeIndex(t *testing.T) {
	resource := metadataResourceDefinition{QueryWorkloads: []metadataQueryWorkloadDefinition{{
		Name: "sync.changed_since",
		Index: &metadataWorkloadIndexDefinition{
			Name:      "idx_documents_tenant_updated_id",
			Predicate: "deleted_at IS NULL",
			Columns: []metadataSortDefinition{
				{Field: "tenant_id", Direction: "ASC"},
				{Field: "updated_at", Direction: "ASC"},
				{Field: "id", Direction: "ASC"},
			},
		},
	}}}
	fields, err := applyQueryWorkloadIndexes(resource, []fieldInfo{
		{Name: "TenantID", Column: "tenant_id"},
		{Name: "UpdatedAt", Column: "updated_at"},
		{Name: "ID", Column: "id"},
		{Name: "DeletedAt", Column: "deleted_at"},
	})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, buildIndexSQL("documents", fields), "CREATE INDEX IF NOT EXISTS idx_documents_tenant_updated_id ON documents (tenant_id ASC, updated_at ASC, id ASC) WHERE deleted_at IS NULL;")
}

func TestBuildIndexSQLCombinesConfiguredAndSoftDeletePredicates(t *testing.T) {
	fields := []fieldInfo{
		{Name: "TenantID", Column: "tenant_id", TypeExpr: ast.NewIdent("string"), UniqueSpecs: []indexSpec{{Name: "uq_runs_idempotency", Priority: 1, Where: "idempotency_key IS NOT NULL AND idempotency_key <> ''"}}},
		{Name: "CallerModule", Column: "caller_module", TypeExpr: ast.NewIdent("string"), UniqueSpecs: []indexSpec{{Name: "uq_runs_idempotency", Priority: 2, Where: "idempotency_key IS NOT NULL AND idempotency_key <> ''"}}},
		{Name: "IdempotencyKey", Column: "idempotency_key", TypeExpr: ast.NewIdent("string"), UniqueSpecs: []indexSpec{{Name: "uq_runs_idempotency", Priority: 3, Where: "idempotency_key IS NOT NULL AND idempotency_key <> ''"}}},
		{Name: "DeletedAt", Column: "deleted_at", TypeExpr: timeTypeExpr()},
	}

	assertContains(t, buildIndexSQL("runs", fields), "CREATE UNIQUE INDEX IF NOT EXISTS uq_runs_idempotency ON runs (tenant_id, caller_module, idempotency_key) WHERE deleted_at IS NULL AND (idempotency_key IS NOT NULL AND idempotency_key <> '');")
}

func TestBuildIndexSQLNormalizesUniqueNamesAndIndexesCompositeForeignKeys(t *testing.T) {
	fields := []fieldInfo{
		{Name: "TenantID", Column: "tenant_id", TypeExpr: ast.NewIdent("string"), UniqueSpecs: []indexSpec{{Name: "ux_documents_id_tenant", Priority: 2}}},
		{Name: "ID", Column: "id", TypeExpr: ast.NewIdent("string"), UniqueSpecs: []indexSpec{{Name: "ux_documents_id_tenant", Priority: 1}}},
		{Name: "FolderID", Column: "folder_id", TypeExpr: ast.NewIdent("string"), FKTable: "folders", FKColumns: []string{"folder_id", "tenant_id"}, FKRefColumns: []string{"id", "tenant_id"}},
		{Name: "DeletedAt", Column: "deleted_at", TypeExpr: timeTypeExpr()},
	}

	sql := buildIndexSQL("documents", fields)
	assertContains(t, sql, "CREATE UNIQUE INDEX IF NOT EXISTS uniq_documents_id_tenant ON documents (id, tenant_id);")
	assertContains(t, sql, "CREATE INDEX IF NOT EXISTS idx_documents_folder_id_tenant_id ON documents (folder_id, tenant_id);")
}

func TestBuildIndexSQLKeepsParentTenantIdentityUniqueAcrossSoftDelete(t *testing.T) {
	fields := []fieldInfo{
		{Name: "ID", Column: "id", UniqueSpecs: []indexSpec{{Name: "ux_versions_id_parent_tenant", Priority: 1}}},
		{Name: "ParentID", Column: "parent_id", UniqueSpecs: []indexSpec{{Name: "ux_versions_id_parent_tenant", Priority: 2}}},
		{Name: "TenantID", Column: "tenant_id", UniqueSpecs: []indexSpec{{Name: "ux_versions_id_parent_tenant", Priority: 3}}},
		{Name: "DeletedAt", Column: "deleted_at", TypeExpr: timeTypeExpr()},
	}

	sql := buildIndexSQL("versions", fields)
	assertContains(t, sql, "CREATE UNIQUE INDEX IF NOT EXISTS uniq_versions_id_parent_tenant ON versions (id, parent_id, tenant_id);")
	if strings.Contains(sql, "uniq_versions_id_parent_tenant ON versions (id, parent_id, tenant_id) WHERE") {
		t.Fatalf("parent tenant identity must be a valid foreign-key target:\n%s", sql)
	}
}

func TestBuildConstraintSQLIncludesEnumCheck(t *testing.T) {
	fields := []fieldInfo{{Name: "Status", Column: "status", EnumValues: []string{"DRAFT", "ACTIVE"}}}
	assertContains(t, buildConstraintSQL("documents", fields), "CONSTRAINT chk_documents_status CHECK (status IN ('DRAFT', 'ACTIVE'))")
	assertContains(t, buildConstraintDownSQL("documents", fields), "DROP CONSTRAINT IF EXISTS chk_documents_status")
}

func TestBuildIncrementalSchemaSQLAddsBaseModelAuditActors(t *testing.T) {
	fields := []fieldInfo{
		{Name: "CreatedAt", Column: "created_at", TypeExpr: timeTypeExpr(), GormNotNull: true},
		{Name: "UpdatedAt", Column: "updated_at", TypeExpr: timeTypeExpr(), GormNotNull: true},
		{Name: "CreatedBy", Column: "created_by", TypeExpr: ast.NewIdent("string"), GormSize: "64", GormNotNull: true, GormDefault: "''"},
		{Name: "UpdatedBy", Column: "updated_by", TypeExpr: ast.NewIdent("string"), GormSize: "64", GormNotNull: true, GormDefault: "''"},
	}
	existing := existingTableSchema{
		Columns: map[string]struct{}{"created_at": {}, "updated_at": {}},
	}

	sql := buildIncrementalSchemaSQL("organizations", fields, existing)
	assertContains(t, sql, "ADD COLUMN IF NOT EXISTS created_by VARCHAR(64) NOT NULL DEFAULT ''")
	assertContains(t, sql, "ADD COLUMN IF NOT EXISTS updated_by VARCHAR(64) NOT NULL DEFAULT ''")
}

func TestBuildCreateTableSQLRejectsDuplicateColumns(t *testing.T) {
	fields := []fieldInfo{
		{Name: "Email", Column: "email", TypeExpr: ast.NewIdent("string")},
		{Name: "OtherEmail", Column: "email", TypeExpr: ast.NewIdent("string")},
	}

	_, err := buildCreateTableSQL("authors", fields)
	if err == nil {
		t.Fatal("expected duplicate column error")
	}
	assertContains(t, err.Error(), `duplicate column "email"`)
}

func TestBuildCreateTableSQLIncludesPgvectorAndDefersHNSW(t *testing.T) {
	fields := []fieldInfo{{Name: "Embedding", Column: "embedding", GoType: "pgvector.Vector", TypeExpr: mustParseTypeExpr("pgvector.Vector"), GormType: "vector(1536)", GormNotNull: true, Vector: &metadataVectorDefinition{Dimensions: 1536, Distance: "cosine", Index: "hnsw"}}}
	sql, err := buildCreateTableSQL("ai_embeddings", fields)
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, sql, "CREATE EXTENSION IF NOT EXISTS vector;")
	assertContains(t, sql, "embedding VECTOR(1536) NOT NULL")
	if strings.Contains(sql, "CREATE INDEX") {
		t.Fatalf("create-table migration must defer vector indexes:\n%s", sql)
	}
	assertContains(t, buildIndexSQL("ai_embeddings", fields), "CREATE INDEX IF NOT EXISTS idx_ai_embeddings_embedding_hnsw ON ai_embeddings USING hnsw (embedding vector_cosine_ops);")
}

func TestBuildIndexSQLIncludesGovernedVariableVectorIndexes(t *testing.T) {
	fields := []fieldInfo{{Name: "Embedding", Column: "embedding", GoType: "*pgvector.Vector", TypeExpr: mustParseTypeExpr("*pgvector.Vector"), GormType: "vector", Vector: &metadataVectorDefinition{AllowedDimensions: []int{768, 1536, 3072}, Distance: "cosine", Index: "hnsw_partial"}}}
	sql := buildIndexSQL("ai_embeddings", fields)
	assertContains(t, sql, "USING hnsw ((embedding::vector(768)) vector_cosine_ops) WHERE dimension = 768 AND deleted_at IS NULL")
	assertContains(t, sql, "USING hnsw ((embedding::vector(1536)) vector_cosine_ops) WHERE dimension = 1536 AND deleted_at IS NULL")
	assertContains(t, sql, "USING hnsw ((embedding::halfvec(3072)) halfvec_cosine_ops) WHERE dimension = 3072 AND deleted_at IS NULL")
}

func TestWriteMigrationFilesCreatesIndexesForFreshResource(t *testing.T) {
	dir := t.TempDir()
	fields := []fieldInfo{
		{Name: "ID", Column: "id", TypeExpr: ast.NewIdent("string"), GormPrimaryKey: true},
		{Name: "Dimension", Column: "dimension", TypeExpr: ast.NewIdent("int")},
		{Name: "Embedding", Column: "embedding", TypeExpr: mustParseTypeExpr("*pgvector.Vector"), GormType: "vector", Vector: &metadataVectorDefinition{AllowedDimensions: []int{768, 1536}, Distance: "cosine", Index: "hnsw_partial"}},
		{Name: "DeletedAt", Column: "deleted_at", TypeExpr: timeTypeExpr()},
	}
	if err := writeMigrationFiles(dir, "AIEmbedding", "ai_embeddings", fields, eavInfo{}); err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*_add_indexes_ai_embeddings.up.sql"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("fresh generation index migrations = %v, %v", paths, err)
	}
	body, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, string(body), "embedding::vector(768)")
	assertContains(t, string(body), "embedding::vector(1536)")
}

func TestBuildConstraintSQLIncludesCompositeTenantForeignKey(t *testing.T) {
	fields := []fieldInfo{{Name: "ModelID", Column: "model_id", FKTable: "ai_models", FKColumns: []string{"model_id", "tenant_id"}, FKRefColumns: []string{"id", "tenant_id"}, FKOnDelete: "restrict", FKOnUpdate: "restrict"}}
	assertContains(t, buildConstraintSQL("ai_embeddings", fields), "FOREIGN KEY (model_id, tenant_id) REFERENCES ai_models(id, tenant_id) ON DELETE RESTRICT ON UPDATE RESTRICT")
}

func TestBuildIncrementalSchemaSQLSkipsExistingObjects(t *testing.T) {
	existing := existingTableSchema{
		Columns:     map[string]struct{}{"id": {}, "email": {}},
		Indexes:     map[string]struct{}{"idx_authors_email": {}},
		Constraints: map[string]struct{}{"fk_authors_org_id": {}},
	}
	fields := []fieldInfo{
		{Name: "ID", Column: "id", TypeExpr: ast.NewIdent("string"), GormPrimaryKey: true},
		{Name: "Email", Column: "email", TypeExpr: ast.NewIdent("string"), Index: true, IndexName: "idx_authors_email"},
		{Name: "DisplayName", Column: "display_name", TypeExpr: ast.NewIdent("string"), GormSize: "120"},
		{Name: "OrgID", Column: "org_id", TypeExpr: ast.NewIdent("string"), FKTable: "organizations", FKColumn: "id"},
	}

	sql := buildIncrementalSchemaSQL("authors", fields, existing)
	assertContains(t, sql, "ADD COLUMN IF NOT EXISTS display_name VARCHAR(120);")
	if strings.Contains(sql, "idx_authors_email") {
		t.Fatalf("unexpected existing index in SQL:\n%s", sql)
	}
	if strings.Contains(sql, "fk_authors_org_id") {
		t.Fatalf("unexpected existing constraint in SQL:\n%s", sql)
	}
}

func TestBuildIncrementalSchemaSQLCreatesCompositeUniqueIndex(t *testing.T) {
	fields := []fieldInfo{
		{Name: "TenantID", Column: "tenant_id", TypeExpr: ast.NewIdent("string"), UniqueSpecs: []indexSpec{{Name: "uniq_sessions_tenant_number", Priority: 1}}},
		{Name: "Number", Column: "number", TypeExpr: ast.NewIdent("int"), UniqueSpecs: []indexSpec{{Name: "uniq_sessions_tenant_number", Priority: 2}}},
	}

	sql := buildIncrementalSchemaSQL("sessions", fields, existingTableSchema{
		Columns:     map[string]struct{}{"tenant_id": {}, "number": {}},
		Indexes:     map[string]struct{}{},
		Constraints: map[string]struct{}{},
	})
	assertContains(t, sql, "CREATE UNIQUE INDEX IF NOT EXISTS uniq_sessions_tenant_number ON sessions (tenant_id, number);")
}

func TestBuildIncrementalSchemaSQLAnnotatesNotNullBackfill(t *testing.T) {
	sql := buildIncrementalSchemaSQL("runs", []fieldInfo{
		{Name: "LockVersion", Column: "lock_version", TypeExpr: ast.NewIdent("int"), GormNotNull: true, GormDefault: "0"},
	}, existingTableSchema{Columns: map[string]struct{}{}})
	assertContains(t, sql, "-- base:not-null-backfill")
	assertContains(t, sql, "-- base:allow-missing-fk-index")
	assertContains(t, sql, "-- base:allow-missing-policy-index")
	assertContains(t, sql, "ADD COLUMN IF NOT EXISTS lock_version INTEGER NOT NULL DEFAULT 0")
}

func TestBuildIncrementalSchemaSQLRequiresExplicitBackfillForRequiredColumnWithoutDefault(t *testing.T) {
	sql := buildIncrementalSchemaSQL("invoices", []fieldInfo{
		{Name: "LegalEntityID", Column: "legal_entity_id", TypeExpr: ast.NewIdent("string"), GormNotNull: true},
	}, existingTableSchema{Columns: map[string]struct{}{}})
	assertContains(t, sql, "IF EXISTS (SELECT 1 FROM invoices LIMIT 1) THEN")
	assertContains(t, sql, "invoices requires an explicit backfill before required columns can be added")
}

func TestFormatSQLColumnQuotesReservedWords(t *testing.T) {
	if got := formatSQLColumn("order"); got != `"order"` {
		t.Fatalf("formatSQLColumn(order) = %q, want quoted order", got)
	}
	if got := formatSQLColumn("email"); got != "email" {
		t.Fatalf("formatSQLColumn(email) = %q, want email", got)
	}
}

func assertContains(t *testing.T, got string, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Fatalf("expected %q in:\n%s", want, got)
	}
}
