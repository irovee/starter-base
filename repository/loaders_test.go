package repository

import (
	"context"
	"errors"
	"strings"
	"testing"

	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/query"
	"gorm.io/gorm"
)

type testScopeProvider2 struct{ tenantID string }

func (p testScopeProvider2) TenantID() string { return p.tenantID }

func (p testScopeProvider2) PartnerID() string { return "" }

func testMustParseTenant(v string) string { return v }

func scopeCtx2(tenantID string) context.Context {
	return WithScopeProvider(context.Background(), testScopeProvider2{tenantID: tenantID})
}

func TestQualifySelectColumnsQualifiesBareColumns(t *testing.T) {
	cols := qualifySelectColumns([]string{
		"id",
		"created_at",
		`"updated_at"`,
		"comment_replies.comment_id",
		`"Author"."email" AS "Author__email"`,
		"COUNT(*)",
	}, "comment_replies")

	expected := []string{
		`"comment_replies"."id"`,
		`"comment_replies"."created_at"`,
		`"comment_replies"."updated_at"`,
		"comment_replies.comment_id",
		`"Author"."email" AS "Author__email"`,
		"COUNT(*)",
	}
	if len(cols) != len(expected) {
		t.Fatalf("expected %d columns, got %d: %#v", len(expected), len(cols), cols)
	}
	for i := range expected {
		if cols[i] != expected[i] {
			t.Fatalf("column %d: expected %q, got %q", i, expected[i], cols[i])
		}
	}
}

func TestApplyLoaderScopesAddsTenantAndSoftDeleteFilters(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	tx, err := applyLoaderScopes(
		scopeCtx2("01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"),
		db.Model(&relationFilterChild{}),
		"test_children",
		TenantConfig{Enabled: true, Column: "tenant_id", Required: true},
		SoftDeleteConfig{Enabled: true, Column: "deleted_at", Mode: SoftDeleteTimestamp},
		false,
	)
	if err != nil {
		t.Fatalf("apply scopes: %v", err)
	}
	children := []relationFilterChild{}
	tx.Where("root_id IN ?", []string{"root-1"}).Find(&children)
	sql := tx.Statement.SQL.String()
	if !strings.Contains(sql, "test_children.tenant_id =") {
		t.Fatalf("expected tenant filter, got SQL: %s", sql)
	}
	if !strings.Contains(sql, "test_children.deleted_at IS NULL") {
		t.Fatalf("expected soft-delete filter, got SQL: %s", sql)
	}
}

func TestApplyLoaderScopesSkipsSoftDeleteWhenIncludeDeleted(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	tx, err := applyLoaderScopes(
		context.Background(),
		db.Model(&relationFilterChild{}),
		"test_children",
		TenantConfig{},
		SoftDeleteConfig{Enabled: true, Column: "deleted_at", Mode: SoftDeleteTimestamp},
		true,
	)
	if err != nil {
		t.Fatalf("apply scopes: %v", err)
	}
	children := []relationFilterChild{}
	tx.Where("root_id IN ?", []string{"root-1"}).Find(&children)
	sql := tx.Statement.SQL.String()
	if strings.Contains(sql, "deleted_at IS NULL") {
		t.Fatalf("expected include_deleted to skip soft-delete filter, got SQL: %s", sql)
	}
}

func TestApplyLoaderScopesRequiresTenant(t *testing.T) {
	_, err := applyLoaderScopes(
		context.Background(),
		(&gorm.DB{}),
		"test_children",
		TenantConfig{Enabled: true, Column: "tenant_id", Required: true},
		SoftDeleteConfig{},
		false,
	)
	if err == nil {
		t.Fatal("expected tenant error")
	}
	var appErr *baseerrors.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected app error, got %T: %v", err, err)
	}
	if appErr.Kind != baseerrors.KindValidation {
		t.Fatalf("expected validation error, got %s", appErr.Kind)
	}
}

func TestMarkIncludeDeletedPropagatesToNestedIncludes(t *testing.T) {
	includes := []query.Include{
		{
			Name: "comments",
			Children: []query.Include{
				{Name: "replies"},
			},
		},
	}
	out := markIncludeDeleted(includes, true)
	if !out[0].IncludeDeleted {
		t.Fatal("expected root include_deleted")
	}
	if !out[0].Children[0].IncludeDeleted {
		t.Fatal("expected nested include_deleted")
	}
	if includes[0].IncludeDeleted || includes[0].Children[0].IncludeDeleted {
		t.Fatal("expected original includes to remain unchanged")
	}
}
