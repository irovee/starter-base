package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/query"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type filterScopeProvider struct{ tenantID string }

func (p filterScopeProvider) TenantID() string { return p.tenantID }

func (p filterScopeProvider) PartnerID() string { return "" }

func filterMustParseTenant(v string) string { return v }

func filterScopeCtx(tenantID string) context.Context {
	return WithScopeProvider(context.Background(), filterScopeProvider{tenantID: tenantID})
}

func init() {
	sql.Register("repository_relation_filter_test", relationFilterDriver{})
}

type relationFilterRoot struct {
	ID        string `gorm:"column:id;primaryKey"`
	Name      string `gorm:"column:name"`
	CreatedAt string `gorm:"column:created_at"`
	CreatedBy string `gorm:"column:created_by"`
	UpdatedAt string `gorm:"column:updated_at"`
}

func (relationFilterRoot) TableName() string { return "test_roots" }

type relationFilterChild struct {
	ID        string `gorm:"column:id;primaryKey"`
	RootID    string `gorm:"column:root_id"`
	CreatedAt string `gorm:"column:created_at"`
	AuthorID  string `gorm:"column:author_id"`
}

func (relationFilterChild) TableName() string { return "test_children" }

type relationFilterScopedRoot struct {
	ID        string `gorm:"column:id;primaryKey"`
	TenantID  string `gorm:"column:tenant_id"`
	DeletedAt string `gorm:"column:deleted_at"`
}

func (relationFilterScopedRoot) TableName() string { return "test_scoped_roots" }

type relationFilterBoolScopedRoot struct {
	ID       string `gorm:"column:id;primaryKey"`
	TenantID string `gorm:"column:tenant_id"`
	Archived bool   `gorm:"column:archived"`
}

func (relationFilterBoolScopedRoot) TableName() string { return "test_bool_scoped_roots" }

type relationFilterField string

func (f relationFilterField) Column() string { return string(f) }

func mustNewRelationFilterRepository(
	t *testing.T,
	cfg BaseRepositoryConfig[relationFilterRoot, string, relationFilterField],
) *BaseRepository[relationFilterRoot, string, relationFilterField] {
	t.Helper()
	if len(cfg.DefaultSort) == 0 {
		cfg.DefaultSort = relationFilterDefaultSort()
	}
	repo, err := NewBaseRepository[relationFilterRoot, string, relationFilterField](cfg)
	if err != nil {
		t.Fatalf("new repository: %v", err)
	}
	return repo
}

func relationFilterDefaultSort() []query.Sort[relationFilterField] {
	return []query.Sort[relationFilterField]{{Field: relationFilterField("id")}}
}

func TestQueryPlanAppliesDefaultSortAndProjection(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		DefaultSort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("created_at"), Desc: true},
			{Field: relationFilterField("id"), Desc: true},
		},
	})

	plan := repo.queryPlan(query.Query[relationFilterField]{
		Select: []relationFilterField{"name"},
	}, false)

	if !plan.Projection.Enabled {
		t.Fatal("expected projection to be enabled")
	}
	if len(plan.Projection.Columns) != 2 {
		t.Fatalf("expected id + selected field projection, got %#v", plan.Projection.Columns)
	}
	if len(plan.Query.Select) != 0 {
		t.Fatalf("expected select to be consumed by projection, got %#v", plan.Query.Select)
	}
	if len(plan.Query.Sort) != 2 {
		t.Fatalf("expected default sort, got %#v", plan.Query.Sort)
	}
}

func TestQueryPlanCountStripsPaginationProjectionAndIncludes(t *testing.T) {
	total := int64(99)
	page := query.Page{Limit: 10, Offset: 20}
	plan := buildQueryPlan(
		query.Query[relationFilterField]{
			Select: []relationFilterField{"name"},
			Sort: []query.Sort[relationFilterField]{
				{Field: relationFilterField("name")},
			},
			Page:     &page,
			Includes: []query.Include{{Name: "children", Full: true}},
			Count:    true,
			Total:    &total,
		},
		"test_roots",
		"id",
		query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
		nil,
		nil,
		true,
	)

	if !plan.CountMode {
		t.Fatal("expected count mode")
	}
	if len(plan.Query.Select) != 0 || len(plan.Query.Sort) != 0 || len(plan.Query.Includes) != 0 {
		t.Fatalf("expected count query to strip projection/sort/includes, got %#v", plan.Query)
	}
	if plan.Query.Page != nil || plan.Query.Cursor != nil || plan.Query.Count || plan.Query.Total != nil {
		t.Fatalf("expected count query to strip pagination/count state, got %#v", plan.Query)
	}
}

func TestApplyQueryUsesSubqueryForDirectHasManyFilter(t *testing.T) {
	db := openRelationFilterDryRunDB(t)

	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		Joins: []JoinRule[relationFilterField]{
			{
				Name:    "children",
				JoinSQL: `LEFT JOIN test_children AS "Children" ON "Children".root_id = test_roots.id`,
				UsesField: func(f relationFilterField) bool {
					return query.IsRelationField(f, "children")
				},
				FilterSubquery: &FilterSubqueryRule{
					ParentColumn:  "test_roots.id",
					ChildTable:    "test_children",
					ChildFKColumn: "root_id",
				},
			},
		},
	})

	page := query.Page{Limit: 50}
	tx, _, err := repo.applyQuery(context.Background(), query.Query[relationFilterField]{
		Filter: query.C[relationFilterField]("children.body", query.Eq, "Body"),
		Page:   &page,
	})
	if err != nil {
		t.Fatalf("apply query: %v", err)
	}
	var roots []relationFilterRoot
	tx.Find(&roots)
	sql := tx.Statement.SQL.String()

	if strings.Contains(strings.ToUpper(sql), "LEFT JOIN") {
		t.Fatalf("expected no left join, got SQL: %s", sql)
	}
	if !strings.Contains(sql, "test_roots.id IN (SELECT \"root_id\" FROM test_children WHERE \"body\" =") {
		t.Fatalf("expected has-many filter subquery, got SQL: %s", sql)
	}
}

func TestHasManyIncludeQualifiesChildColumnsBeforeNestedJoins(t *testing.T) {
	db := openRelationFilterDryRunDB(t)

	children := []relationFilterChild{}
	inc := query.Include{
		Name:   "children",
		Fields: []string{"created_at", "author_id"},
		Children: []query.Include{
			{Name: "author", Fields: []string{"email"}},
		},
	}
	tx := db.Model(&relationFilterChild{}).Where("root_id IN ?", []string{"root-1"})
	selectCols := SelectColumnsIfFields(
		[]string{"test_children.id", "root_id"},
		func(f relationFilterField) string { return f.Column() },
	)(inc)
	selectCols = qualifySelectColumns(selectCols, "test_children")
	tx, joinCols, _ := ApplyJoinRulesForIncludes(tx, "", []JoinRuleAny{
		{
			Name:         "author",
			JoinSQL:      `LEFT JOIN authors AS "Author" ON "Author".id = test_children.author_id`,
			JoinOnSelect: true,
			SelectInMain: true,
			SelectColumn: func(field string) string { return `"Author"."` + field + `" AS "Author__` + field + `"` },
		},
	}, inc.Children)
	selectCols = append(selectCols, joinCols...)

	tx.Select(selectCols).Find(&children)
	sql := tx.Statement.SQL.String()
	if !strings.Contains(sql, `"test_children"."created_at"`) {
		t.Fatalf("expected qualified created_at, got SQL: %s", sql)
	}
	if strings.Contains(sql, `,"created_at",`) {
		t.Fatalf("expected no bare created_at projection, got SQL: %s", sql)
	}
	if !strings.Contains(sql, `"Author"."email" AS "Author__email"`) {
		t.Fatalf("expected nested author projection, got SQL: %s", sql)
	}
}

func TestFullNestedIncludesDoNotForceRootProjection(t *testing.T) {
	db := openRelationFilterDryRunDB(t)

	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		Includes: query.IncludeRegistry{
			"children": func(tx *gorm.DB, _ query.Include) (*gorm.DB, error) {
				return tx, nil
			},
		},
		Joins: []JoinRule[relationFilterField]{
			{
				Name: "children",
			},
		},
	})

	page := query.Page{Limit: 50}
	tx, _, err := repo.applyQuery(context.Background(), query.Query[relationFilterField]{
		Includes: []query.Include{
			{
				Name: "children",
				Full: true,
				Children: []query.Include{
					{Name: "author", Full: true},
				},
			},
		},
		Page: &page,
	})
	if err != nil {
		t.Fatalf("apply query: %v", err)
	}
	var roots []relationFilterRoot
	tx.Find(&roots)
	sql := tx.Statement.SQL.String()

	if strings.Contains(sql, `SELECT "test_roots"."id"`) {
		t.Fatalf("expected full root projection, got SQL: %s", sql)
	}
	if !strings.Contains(sql, `SELECT * FROM "test_roots"`) {
		t.Fatalf("expected default full root select, got SQL: %s", sql)
	}
}

func TestApplyQueryUsesDefaultSortWhenNoSortProvided(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		DefaultSort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("created_at"), Desc: true},
			{Field: relationFilterField("id"), Desc: true},
		},
	})

	page := query.Page{Limit: 50}
	tx, _, err := repo.applyQuery(context.Background(), query.Query[relationFilterField]{
		Page: &page,
	})
	if err != nil {
		t.Fatalf("apply query: %v", err)
	}
	var roots []relationFilterRoot
	tx.Find(&roots)
	sql := tx.Statement.SQL.String()

	if !strings.Contains(sql, "ORDER BY created_at DESC,id DESC") {
		t.Fatalf("expected default sort, got SQL: %s", sql)
	}
}

func TestApplyQueryKeepsExplicitSort(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		DefaultSort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("created_at"), Desc: true},
		},
	})

	page := query.Page{Limit: 50}
	tx, _, err := repo.applyQuery(context.Background(), query.Query[relationFilterField]{
		Sort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("name")},
		},
		Page: &page,
	})
	if err != nil {
		t.Fatalf("apply query: %v", err)
	}
	var roots []relationFilterRoot
	tx.Find(&roots)
	sql := tx.Statement.SQL.String()

	if !strings.Contains(sql, "ORDER BY name ASC") {
		t.Fatalf("expected explicit sort, got SQL: %s", sql)
	}
	if strings.Contains(sql, "created_at DESC") {
		t.Fatalf("expected no default sort when explicit sort is provided, got SQL: %s", sql)
	}
}

func TestUpdateAppliesOptimisticLockFromContext(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:             db,
		Model:          &relationFilterRoot{},
		IDColumn:       "id",
		Table:          "test_roots",
		OptimisticLock: OptimisticLockConfig{Enabled: true, Column: "updated_at"},
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
	})

	tx, err := repo.updateTx(WithOptimisticLock(context.Background(), "v1"), &relationFilterRoot{ID: "root-1"})
	if err != nil {
		t.Fatalf("update tx: %v", err)
	}
	sql := tx.Statement.SQL.String()
	if !strings.Contains(sql, "updated_at") {
		t.Fatalf("expected optimistic lock column in SQL, got %s", sql)
	}
	if strings.Contains(sql, "created_at") || strings.Contains(sql, "created_by") {
		t.Fatalf("expected protected audit fields omitted from update SQL, got %s", sql)
	}
}

func TestMissingWriteErrorReturnsConflictWhenOptimisticLockIsPresent(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:             db,
		Model:          &relationFilterRoot{},
		IDColumn:       "id",
		Table:          "test_roots",
		OptimisticLock: OptimisticLockConfig{Enabled: true, Column: "updated_at"},
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
	})

	err := repo.missingWriteError(WithOptimisticLock(context.Background(), "v1"), &relationFilterRoot{ID: "root-1"})
	appErr, ok := err.(*baseerrors.AppError)
	if !ok {
		t.Fatalf("expected app error, got %T", err)
	}
	if appErr.Kind != baseerrors.KindConflict || appErr.Code != baseerrors.CodeRepositoryConflict {
		t.Fatalf("expected repository conflict, got kind=%s code=%s", appErr.Kind, appErr.Code)
	}
}

func TestApplyCountQueryRemovesPaginationAndSort(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		DefaultSort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("created_at"), Desc: true},
		},
	})

	page := query.Page{Limit: 25, Offset: 50}
	tx, err := repo.applyCountQuery(context.Background(), query.Query[relationFilterField]{
		Filter: query.C[relationFilterField]("id", query.Eq, "root-1"),
		Sort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("created_at"), Desc: true},
		},
		Page: &page,
	})
	if err != nil {
		t.Fatalf("apply count query: %v", err)
	}
	var total int64
	tx.Count(&total)
	sql := tx.Statement.SQL.String()

	if strings.Contains(sql, "ORDER BY") {
		t.Fatalf("expected count query without order, got SQL: %s", sql)
	}
	if strings.Contains(sql, "LIMIT") || strings.Contains(sql, "OFFSET") {
		t.Fatalf("expected count query without pagination, got SQL: %s", sql)
	}
	if !strings.Contains(sql, "WHERE id =") {
		t.Fatalf("expected count query to keep filter, got SQL: %s", sql)
	}
}

func TestApplyCountQueryUsesSubqueryForHasManyFilter(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		Joins: []JoinRule[relationFilterField]{
			{
				Name:    "children",
				JoinSQL: `LEFT JOIN test_children AS "Children" ON "Children".root_id = test_roots.id`,
				UsesField: func(f relationFilterField) bool {
					return query.IsRelationField(f, "children")
				},
				FilterSubquery: &FilterSubqueryRule{
					ParentColumn:  "test_roots.id",
					ChildTable:    "test_children",
					ChildFKColumn: "root_id",
				},
			},
		},
	})

	tx, err := repo.applyCountQuery(context.Background(), query.Query[relationFilterField]{
		Filter: query.C[relationFilterField]("children.body", query.Eq, "Body"),
	})
	if err != nil {
		t.Fatalf("apply count query: %v", err)
	}
	var total int64
	tx.Count(&total)
	sql := tx.Statement.SQL.String()

	if strings.Contains(strings.ToUpper(sql), "LEFT JOIN") {
		t.Fatalf("expected count query without left join, got SQL: %s", sql)
	}
	if !strings.Contains(sql, "test_roots.id IN (SELECT \"root_id\" FROM test_children WHERE \"body\" =") {
		t.Fatalf("expected has-many count filter subquery, got SQL: %s", sql)
	}
}

func TestRootTenantAndSoftDeleteApplyToListAndCount(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo, err := NewBaseRepository[relationFilterScopedRoot, string, relationFilterField](BaseRepositoryConfig[relationFilterScopedRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterScopedRoot{},
		IDColumn: "id",
		Table:    "test_scoped_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		DefaultSort: []query.Sort[relationFilterField]{{Field: "id"}},
		Tenant:      TenantConfig{Enabled: true, Required: true, Column: "tenant_id"},
		SoftDelete:  SoftDeleteConfig{Enabled: true, Column: "deleted_at", Mode: SoftDeleteTimestamp},
	})
	if err != nil {
		t.Fatalf("new repository: %v", err)
	}
	ctx := filterScopeCtx("01890f8e-7b6d-7cc0-88c4-dc0c0c07398f")
	listTx, _, err := repo.applyQuery(ctx, query.Query[relationFilterField]{Page: &query.Page{Limit: 10}})
	if err != nil {
		t.Fatalf("apply list query: %v", err)
	}
	var rows []relationFilterScopedRoot
	listTx.Find(&rows)
	listSQL := listTx.Statement.SQL.String()
	if !strings.Contains(listSQL, "test_scoped_roots.tenant_id =") || !strings.Contains(listSQL, "deleted_at IS NULL") {
		t.Fatalf("expected tenant and soft delete filters on list, got SQL: %s", listSQL)
	}
	countTx, err := repo.applyCountQuery(ctx, query.Query[relationFilterField]{})
	if err != nil {
		t.Fatalf("apply count query: %v", err)
	}
	var total int64
	countTx.Count(&total)
	countSQL := countTx.Statement.SQL.String()
	if !strings.Contains(countSQL, "test_scoped_roots.tenant_id =") || !strings.Contains(countSQL, "deleted_at IS NULL") {
		t.Fatalf("expected tenant and soft delete filters on count, got SQL: %s", countSQL)
	}
}

func TestArchiveTxUsesConfiguredSoftDeleteColumn(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo, err := NewBaseRepository[relationFilterScopedRoot, string, relationFilterField](BaseRepositoryConfig[relationFilterScopedRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterScopedRoot{},
		IDColumn: "id",
		Table:    "test_scoped_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		DefaultSort: []query.Sort[relationFilterField]{{Field: "id"}},
		Tenant:      TenantConfig{Enabled: true, Required: true, Column: "tenant_id"},
		SoftDelete:  SoftDeleteConfig{Enabled: true, Column: "deleted_at", Mode: SoftDeleteTimestamp},
	})
	if err != nil {
		t.Fatalf("new repository: %v", err)
	}
	ctx := filterScopeCtx("01890f8e-7b6d-7cc0-88c4-dc0c0c07398f")
	tx, err := repo.archiveTx(ctx, "root-1")
	if err != nil {
		t.Fatalf("archive tx: %v", err)
	}
	sql := tx.Statement.SQL.String()
	if !strings.Contains(sql, `UPDATE "test_scoped_roots" SET "deleted_at"=`) {
		t.Fatalf("expected soft-delete update SQL, got %s", sql)
	}
	if !containsIDPredicate(sql) || !containsTenantPredicate(sql) {
		t.Fatalf("expected tenant and id scopes in archive SQL, got %s", sql)
	}
}

func TestRestoreTxClearsConfiguredSoftDeleteColumn(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo, err := NewBaseRepository[relationFilterBoolScopedRoot, string, relationFilterField](BaseRepositoryConfig[relationFilterBoolScopedRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterBoolScopedRoot{},
		IDColumn: "id",
		Table:    "test_bool_scoped_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		DefaultSort: []query.Sort[relationFilterField]{{Field: "id"}},
		Tenant:      TenantConfig{Enabled: true, Required: true, Column: "tenant_id"},
		SoftDelete:  SoftDeleteConfig{Enabled: true, Column: "archived", Mode: SoftDeleteBool},
	})
	if err != nil {
		t.Fatalf("new repository: %v", err)
	}
	ctx := filterScopeCtx("01890f8e-7b6d-7cc0-88c4-dc0c0c07398f")
	tx, err := repo.restoreTx(ctx, "root-1")
	if err != nil {
		t.Fatalf("restore tx: %v", err)
	}
	sql := tx.Statement.SQL.String()
	if !strings.Contains(sql, `UPDATE "test_bool_scoped_roots" SET "archived"=`) {
		t.Fatalf("expected restore update SQL, got %s", sql)
	}
	if !containsIDPredicate(sql) || !containsTenantPredicate(sql) {
		t.Fatalf("expected tenant and id scopes in restore SQL, got %s", sql)
	}
}

func containsIDPredicate(sql string) bool {
	return strings.Contains(sql, `"id" =`) || strings.Contains(sql, " id =")
}

func containsTenantPredicate(sql string) bool {
	return strings.Contains(sql, `"tenant_id" =`) || strings.Contains(sql, ".tenant_id =")
}

func TestBaseRepositoryWithTxClonesRepository(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	txDB := db.Session(&gorm.Session{})
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
	})

	clone := repo.WithTx(txDB)
	if clone == repo {
		t.Fatal("expected cloned repository")
	}
	if clone.db != txDB {
		t.Fatal("expected clone to use transaction db")
	}
	if repo.db != db {
		t.Fatal("expected original repository db to remain unchanged")
	}
	if repo.WithTx(nil) != repo {
		t.Fatal("expected nil tx to return original repository")
	}
}

func TestBaseRepositoryUsesConfiguredLoggerForQueryErrors(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	var gotMessage string
	var gotFields map[string]any
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			if f == "id" {
				return f.Column()
			}
			return ""
		}),
		Observability: Observability{
			Logger: LoggerFunc{
				ErrorFunc: func(_ context.Context, message string, fields map[string]any) {
					gotMessage = message
					gotFields = fields
				},
			},
		},
	})

	_, err := repo.List(context.Background(), query.Query[relationFilterField]{
		Filter: query.C[relationFilterField]("unknown", query.Eq, "value"),
	})
	if err == nil {
		t.Fatal("expected invalid query error")
	}
	assertAppErrorCode(t, err, baseerrors.CodeQueryInvalid)
	if gotMessage != "repository query error" {
		t.Fatalf("expected repository query log message, got %q", gotMessage)
	}
	if gotFields["op"] != "list" {
		t.Fatalf("expected list op field, got %#v", gotFields)
	}
	if gotFields["err"] == nil {
		t.Fatalf("expected err field, got %#v", gotFields)
	}
	if gotFields["model"] != "*repository.relationFilterRoot" {
		t.Fatalf("expected model field, got %#v", gotFields)
	}
}

func TestBaseRepositoryRecordsOperationMetrics(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	var countName string
	var durationName string
	var outcome any
	var resultCount any
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		Observability: Observability{
			Metrics: MetricsFunc{
				CountFunc: func(_ context.Context, name string, _ int64, fields map[string]any) {
					countName = name
					outcome = fields["outcome"]
					resultCount = fields["result_count"]
				},
				ObserveDurationFunc: func(_ context.Context, name string, _ time.Duration, _ map[string]any) {
					durationName = name
				},
			},
		},
	})

	if _, err := repo.List(context.Background(), query.Query[relationFilterField]{}); err != nil {
		t.Fatalf("list: %v", err)
	}
	if countName != "repository_operations_total" || durationName != "repository_operation_duration" {
		t.Fatalf("expected repository metrics, got count=%q duration=%q", countName, durationName)
	}
	if outcome != "success" {
		t.Fatalf("expected success outcome, got %#v", outcome)
	}
	if resultCount != 0 {
		t.Fatalf("expected result count, got %#v", resultCount)
	}
}

func TestBaseRepositoryEnforcesQueryLimits(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		Limits: query.Limits{MaxLimit: 2},
	})

	page := query.Page{Limit: 3}
	_, err := repo.List(context.Background(), query.Query[relationFilterField]{Page: &page})
	if err == nil {
		t.Fatal("expected query limit error")
	}
	assertAppErrorCode(t, err, baseerrors.CodeQueryLimitExceeded)
}

func TestBaseRepositoryEnforcesSortFieldLimit(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		Limits: query.Limits{MaxSortFields: 1},
	})

	_, err := repo.List(context.Background(), query.Query[relationFilterField]{
		Sort: []query.Sort[relationFilterField]{
			{Field: "id"},
			{Field: "name"},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "sort must contain <= 1 fields") {
		t.Fatalf("expected sort limit error, got %v", err)
	}
	assertAppErrorCode(t, err, baseerrors.CodeQueryLimitExceeded)
}

func TestBaseRepositoryEnforcesFilterDepthLimit(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo := mustNewRelationFilterRepository(t, BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		IDColumn: "id",
		Table:    "test_roots",
		Fields: query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string {
			return f.Column()
		}),
		Limits: query.Limits{MaxFilterDepth: 1},
	})

	_, err := repo.List(context.Background(), query.Query[relationFilterField]{
		Filter: query.AND[relationFilterField](
			query.C[relationFilterField]("id", query.Eq, "root-1"),
		),
	})
	if err == nil || !strings.Contains(err.Error(), "filter depth must be <= 1") {
		t.Fatalf("expected filter depth limit error, got %v", err)
	}
	assertAppErrorCode(t, err, baseerrors.CodeQueryLimitExceeded)
}

func TestHasManyIncludeDoesNotApplyStaticFilterByDefault(t *testing.T) {
	cfg := HasManySpec[relationFilterRoot, string, relationFilterField, relationFilterChild]{
		RelationSpecBase: RelationSpecBase[relationFilterField]{
			Name: "children",
		},
		JoinSpec: JoinSpec{
			JoinTable:  "test_children",
			JoinParent: "test_roots.id",
			JoinRemote: "root_id",
		},
		ParentID: func(item *relationFilterRoot) string { return item.ID },
		ChildFK:  func(item *relationFilterChild) string { return item.RootID },
		Set:      func(item *relationFilterRoot, items []relationFilterChild) {},
		Model:    &relationFilterChild{},
		FKColumn: "root_id",
	}

	relation := BuildHasMany(cfg)
	if relation.FilterSubquery == nil {
		t.Fatal("expected filter subquery metadata")
	}
	if relation.FilterSubquery.StaticFilterSQL != "" {
		t.Fatalf("expected no static filter, got %q", relation.FilterSubquery.StaticFilterSQL)
	}
}

func assertAppErrorCode(t *testing.T, err error, code string) {
	t.Helper()
	var appErr *baseerrors.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected app error, got %T: %v", err, err)
	}
	if appErr.Code != code {
		t.Fatalf("expected app error code %q, got %#v", code, appErr)
	}
}

func openRelationFilterDryRunDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, err := sql.Open("repository_relation_filter_test", "")
	if err != nil {
		t.Fatalf("open fake sql db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		DryRun:               true,
		DisableAutomaticPing: true,
	})
	if err != nil {
		t.Fatalf("open dry-run db: %v", err)
	}
	return db
}

type relationFilterDriver struct{}

func (relationFilterDriver) Open(string) (driver.Conn, error) {
	return relationFilterConn{}, nil
}

type relationFilterConn struct{}

func (relationFilterConn) Prepare(string) (driver.Stmt, error) {
	return relationFilterStmt{}, nil
}

func (relationFilterConn) Close() error {
	return nil
}

func (relationFilterConn) Begin() (driver.Tx, error) {
	return relationFilterTx{}, nil
}

type relationFilterStmt struct{}

func (relationFilterStmt) Close() error {
	return nil
}

func (relationFilterStmt) NumInput() int {
	return -1
}

func (relationFilterStmt) Exec([]driver.Value) (driver.Result, error) {
	return relationFilterResult(0), nil
}

func (relationFilterStmt) Query([]driver.Value) (driver.Rows, error) {
	return relationFilterRows{}, nil
}

type relationFilterTx struct{}

func (relationFilterTx) Commit() error {
	return nil
}

func (relationFilterTx) Rollback() error {
	return nil
}

type relationFilterResult int64

func (r relationFilterResult) LastInsertId() (int64, error) {
	return int64(r), nil
}

func (r relationFilterResult) RowsAffected() (int64, error) {
	return int64(r), nil
}

type relationFilterRows struct{}

func (relationFilterRows) Columns() []string {
	return nil
}

func (relationFilterRows) Close() error {
	return nil
}

func (relationFilterRows) Next([]driver.Value) error {
	return io.EOF
}
