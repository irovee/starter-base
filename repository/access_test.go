package repository

import (
	"context"
	"testing"

	"github.com/irovee/starter-base/basemetadata"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type accessTestRecord struct {
	ID            string `gorm:"column:id;primaryKey"`
	TenantID      string `gorm:"column:tenant_id"`
	LegalEntityID string `gorm:"column:legal_entity_id"`
}

func TestAccessFilterRequiresVerifiedContext(t *testing.T) {
	repo := newAccessTestRepository(t)
	if _, err := repo.applyAccessFilter(context.Background(), repo.db); err == nil {
		t.Fatal("expected missing access context to be rejected")
	}
}

func TestAccessFilterConstrainsFixedScope(t *testing.T) {
	repo := newAccessTestRepository(t)
	ctx := WithAuthorizedPermission(WithEffectiveAccess(context.Background(), EffectiveAccess{
		SubjectID: "user-1", AuthorizationVersion: 2, HierarchyVersion: 3,
		Grants: []AccessGrant{{RoleID: "reader", PermissionPatterns: []string{"finance.invoice.read"}, Effect: "allow", ScopeType: "legal_entity", ScopeID: "entity-1"}, {RoleID: "reader", PermissionPatterns: []string{"finance.invoice.read"}, Effect: "allow", ScopeType: "legal_entity", ScopeID: "entity-2"}},
	}), "finance.invoice.read")
	tx, err := repo.applyAccessFilter(ctx, repo.db)
	if err != nil {
		t.Fatalf("apply access filter: %v", err)
	}
	sql := tx.Find(&[]accessTestRecord{}).Statement.SQL.String()
	if sql == "" || len(tx.Statement.Vars) != 2 {
		t.Fatalf("expected fixed-scope SQL with two IDs, sql=%q vars=%v", sql, tx.Statement.Vars)
	}
}

func TestAccessCreateAllowsOnlyAuthorizedScopeOrTenantWildcard(t *testing.T) {
	repo := newAccessTestRepository(t)
	record := &accessTestRecord{ID: "record-1", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", LegalEntityID: "entity-2"}
	ctx := WithAuthorizedPermission(WithEffectiveAccess(context.Background(), EffectiveAccess{
		SubjectID: "user-1", AuthorizationVersion: 1, HierarchyVersion: 1,
		Grants: []AccessGrant{{RoleID: "reader", PermissionPatterns: []string{"finance.invoice.read"}, Effect: "allow", ScopeType: "legal_entity", ScopeID: "entity-1"}},
	}), "finance.invoice.write")
	if err := repo.validateAccessOnCreate(ctx, record); err == nil {
		t.Fatal("expected scope from a role without write permission to be rejected")
	}
	wildcard := WithAuthorizedPermission(WithEffectiveAccess(context.Background(), EffectiveAccess{
		SubjectID: "user-1", AuthorizationVersion: 1, HierarchyVersion: 1,
		Grants: []AccessGrant{{RoleID: "admin", PermissionPatterns: []string{"finance.*"}, Effect: "allow", ScopeType: "tenant", ScopeID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", IncludeDescendants: true}},
	}), "finance.invoice.write")
	if err := repo.validateAccessOnCreate(wildcard, record); err != nil {
		t.Fatalf("tenant-wide assignment should allow create: %v", err)
	}
}

func TestAccessDenyOverridesMatchingAllow(t *testing.T) {
	repo := newAccessTestRepository(t)
	record := &accessTestRecord{ID: "record-1", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", LegalEntityID: "entity-2"}
	ctx := WithAuthorizedPermission(WithEffectiveAccess(context.Background(), EffectiveAccess{
		SubjectID: "user-1", AuthorizationVersion: 1, HierarchyVersion: 1,
		Grants: []AccessGrant{
			{RoleID: "reader", PermissionPatterns: []string{"finance.invoice.read"}, Effect: "allow", ScopeType: "tenant", ScopeID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", IncludeDescendants: true},
			{RoleID: "restricted", PermissionPatterns: []string{"finance.invoice.read"}, Effect: "deny", ScopeType: "legal_entity", ScopeID: "entity-2"},
		},
	}), "finance.invoice.read")
	if err := repo.validateAccessOnCreate(ctx, record); err == nil {
		t.Fatal("expected explicit deny to override tenant-wide allow")
	}
}

func newAccessTestRepository(t *testing.T) *BaseRepository[accessTestRecord, string, string] {
	t.Helper()
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=localhost user=test dbname=test sslmode=disable", PreferSimpleProtocol: true}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run db: %v", err)
	}
	return &BaseRepository[accessTestRecord, string, string]{
		db: db, table: "access_test_records",
		access: AccessConfig{Enabled: true, Mode: basemetadata.ScopeFixed, ScopeType: "legal_entity", IDColumn: "legal_entity_id"},
	}
}
