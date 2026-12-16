package repository

import (
	"context"
	"strings"
	"testing"

	"github.com/irovee/starter-base/query"
)

func TestNewBaseRepositoryReturnsErrorOnInvalidConfig(t *testing.T) {
	assertRepositoryError(t, "repository db is required", func() error {
		_, err := NewBaseRepository[relationFilterRoot, string, relationFilterField](BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
			Model:    &relationFilterRoot{},
			Table:    "test_roots",
			IDColumn: "id",
			Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
			DefaultSort: []query.Sort[relationFilterField]{
				{Field: relationFilterField("id")},
			},
		})
		return err
	})

	db := openRelationFilterDryRunDB(t)
	assertRepositoryError(t, "repository table contains invalid sql identifier", func() error {
		_, err := NewBaseRepository[relationFilterRoot, string, relationFilterField](BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
			DB:       db,
			Model:    &relationFilterRoot{},
			Table:    "test roots",
			IDColumn: "id",
			Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
			DefaultSort: []query.Sort[relationFilterField]{
				{Field: relationFilterField("id")},
			},
		})
		return err
	})

	assertRepositoryError(t, "repository field resolver is required", func() error {
		_, err := NewBaseRepository[relationFilterRoot, string, relationFilterField](BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
			DB:       db,
			Model:    &relationFilterRoot{},
			Table:    "test_roots",
			IDColumn: "id",
		})
		return err
	})

	assertRepositoryError(t, `repository id column "missing_id" is not present on repository model`, func() error {
		_, err := NewBaseRepository[relationFilterRoot, string, relationFilterField](BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
			DB:       db,
			Model:    &relationFilterRoot{},
			Table:    "test_roots",
			IDColumn: "missing_id",
			Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
			DefaultSort: []query.Sort[relationFilterField]{
				{Field: relationFilterField("id")},
			},
		})
		return err
	})
}

func TestNewBaseRepositoryRequiresDefaultSort(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	assertRepositoryError(t, "repository default sort is required", func() error {
		_, err := NewBaseRepository[relationFilterRoot, string, relationFilterField](BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
			DB:       db,
			Model:    &relationFilterRoot{},
			Table:    "test_roots",
			IDColumn: "id",
			Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
		})
		return err
	})
}

func TestRepositoryConfigContractMatrix(t *testing.T) {
	valid := func() BaseRepositoryConfig[relationFilterRoot, string, relationFilterField] {
		return BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
			Model:    &relationFilterRoot{},
			Table:    "test_roots",
			IDColumn: "id",
			Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
			DefaultSort: []query.Sort[relationFilterField]{
				{Field: relationFilterField("id")},
			},
		}
	}
	cases := []struct {
		name string
		mut  func(*BaseRepositoryConfig[relationFilterRoot, string, relationFilterField])
		want string
	}{
		{name: "missing_model", mut: func(cfg *BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]) { cfg.Model = nil }, want: "repository model is required"},
		{name: "model_not_pointer", mut: func(cfg *BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]) {
			cfg.Model = relationFilterRoot{}
		}, want: "repository model must be a pointer"},
		{name: "missing_table", mut: func(cfg *BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]) { cfg.Table = "" }, want: "repository table is required"},
		{name: "missing_id", mut: func(cfg *BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]) { cfg.IDColumn = "" }, want: "repository id column is required"},
		{name: "empty_default_sort_column", mut: func(cfg *BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]) {
			cfg.Fields = query.FieldResolverFunc[relationFilterField](func(relationFilterField) string { return "" })
		}, want: "repository default sort 0 resolves to empty column"},
		{name: "missing_tenant_column", mut: func(cfg *BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]) {
			cfg.Tenant.Enabled = true
		}, want: "repository tenant column is required"},
		{name: "missing_join_sql", mut: func(cfg *BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]) {
			cfg.Joins = []JoinRule[relationFilterField]{{Name: "children", JoinOnInclude: true, UsesField: func(relationFilterField) bool { return true }}}
		}, want: `repository relation "children" join SQL is required`},
	}
	for _, tc := range cases {
		cfg := valid()
		tc.mut(&cfg)
		err := validateRepositoryConfigContract(cfg)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: expected %q, got %v", tc.name, tc.want, err)
		}
	}
}

func TestRepositoryContractRejectsDuplicateRelationNames(t *testing.T) {
	err := validateRepositoryConfigContract(BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		Model:    &relationFilterRoot{},
		Table:    "test_roots",
		IDColumn: "id",
		Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
		DefaultSort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("id")},
		},
		Joins: []JoinRule[relationFilterField]{
			{Name: "children", UsesField: func(relationFilterField) bool { return true }},
			{Name: "children", UsesField: func(relationFilterField) bool { return true }},
		},
	})
	if err == nil || !strings.Contains(err.Error(), `repository relation "children" is duplicated`) {
		t.Fatalf("expected duplicate relation error, got %v", err)
	}
}

func TestRepositoryContractRejectsIncompleteFilterSubquery(t *testing.T) {
	err := validateRepositoryConfigContract(BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		Model:    &relationFilterRoot{},
		Table:    "test_roots",
		IDColumn: "id",
		Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
		DefaultSort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("id")},
		},
		Joins: []JoinRule[relationFilterField]{
			{
				Name:      "children",
				UsesField: func(relationFilterField) bool { return true },
				FilterSubquery: &FilterSubqueryRule{
					ParentColumn:  "test_roots.id",
					ChildTable:    "test_children",
					ChildFKColumn: "",
				},
			},
		},
	})
	if err == nil || !strings.Contains(err.Error(), `repository relation "children" filter subquery child foreign key column is required`) {
		t.Fatalf("expected incomplete subquery error, got %v", err)
	}
}

func TestBaseRepositoryRejectsProtectedPatchFields(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	repo, err := NewBaseRepository[relationFilterRoot, string, relationFilterField](BaseRepositoryConfig[relationFilterRoot, string, relationFilterField]{
		DB:       db,
		Model:    &relationFilterRoot{},
		Table:    "test_roots",
		IDColumn: "id",
		Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
		DefaultSort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("id")},
		},
	})
	if err != nil {
		t.Fatalf("new repository: %v", err)
	}

	err = repo.Patch(context.Background(), &relationFilterRoot{ID: "root-1"}, []relationFilterField{"id"})
	if err == nil || !strings.Contains(err.Error(), "protected field") {
		t.Fatalf("expected protected field error, got %v", err)
	}

	err = repo.Patch(context.Background(), &relationFilterRoot{ID: "root-1"}, []relationFilterField{"updated_at"})
	if err == nil || !strings.Contains(err.Error(), "protected field") {
		t.Fatalf("expected updated_at protected field error, got %v", err)
	}
}

func assertRepositoryError(t *testing.T, want string, fn func() error) {
	t.Helper()
	err := fn()
	if err == nil {
		t.Fatalf("expected error containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("expected error containing %q, got %v", want, err)
	}
}
