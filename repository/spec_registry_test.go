package repository

import (
	"strings"
	"testing"

	"github.com/irovee/starter-base/query"
)

func TestValidateRegisteredSpecsAcceptsValidSpec(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	spec := NewRegisteredSpec("roots", Spec[relationFilterRoot, string, relationFilterField]{
		Model:    &relationFilterRoot{},
		Table:    "test_roots",
		IDColumn: "id",
		Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
		DefaultSort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("id")},
		},
	})

	if err := ValidateRegisteredSpecs(db, []RegisteredSpec{spec}); err != nil {
		t.Fatalf("validate registered specs: %v", err)
	}
}

func TestValidateSpecContractAcceptsValidSpecWithoutDB(t *testing.T) {
	spec := Spec[relationFilterRoot, string, relationFilterField]{
		Model:    &relationFilterRoot{},
		Table:    "test_roots",
		IDColumn: "id",
		Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
		DefaultSort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("id")},
		},
	}

	if err := ValidateSpecContract(spec); err != nil {
		t.Fatalf("validate spec contract: %v", err)
	}
}

func TestSpecConfigPreservesOptimisticLock(t *testing.T) {
	spec := Spec[relationFilterRoot, string, relationFilterField]{
		OptimisticLock: OptimisticLockConfig{Enabled: true, Column: "updated_at"},
	}

	cfg := spec.Config(nil)
	if cfg.OptimisticLock != spec.OptimisticLock {
		t.Fatalf("optimistic lock = %#v, want %#v", cfg.OptimisticLock, spec.OptimisticLock)
	}
}

func TestNewRepositoryPortFromSpecChecked(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	spec := Spec[relationFilterRoot, string, relationFilterField]{
		Model:    &relationFilterRoot{},
		Table:    "test_roots",
		IDColumn: "id",
		Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
		DefaultSort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("id")},
		},
	}

	repo, err := NewRepositoryPortFromSpecChecked(db, spec)
	if err != nil {
		t.Fatalf("new repository port from spec: %v", err)
	}
	if repo == nil {
		t.Fatalf("expected repository port")
	}
}

func TestValidateSpecContractRejectsInvalidMetadataWithoutDB(t *testing.T) {
	spec := Spec[relationFilterRoot, string, relationFilterField]{
		Model:    &relationFilterRoot{},
		Table:    "test roots",
		IDColumn: "id",
		Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
		DefaultSort: []query.Sort[relationFilterField]{
			{Field: relationFilterField("id")},
		},
	}

	err := ValidateSpecContract(spec)
	if err == nil || !strings.Contains(err.Error(), "repository table contains invalid sql identifier") {
		t.Fatalf("expected table validation error, got %v", err)
	}
}

func TestValidateRegisteredSpecsRejectsMissingDB(t *testing.T) {
	spec := NewRegisteredSpec("roots", Spec[relationFilterRoot, string, relationFilterField]{
		Model:    &relationFilterRoot{},
		Table:    "test_roots",
		IDColumn: "id",
		Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
	})

	err := ValidateRegisteredSpecs(nil, []RegisteredSpec{spec})
	if err == nil || !strings.Contains(err.Error(), "repository spec db is required") {
		t.Fatalf("expected db error, got %v", err)
	}
}

func TestValidateRegisteredSpecsAggregatesInvalidSpecs(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	spec := NewRegisteredSpec("roots", Spec[relationFilterRoot, string, relationFilterField]{
		Model:    &relationFilterRoot{},
		Table:    "test roots",
		IDColumn: "id",
		Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
	})

	err := ValidateRegisteredSpecs(db, []RegisteredSpec{spec})
	if err == nil || !strings.Contains(err.Error(), "roots: repository table contains invalid sql identifier") {
		t.Fatalf("expected spec validation error, got %v", err)
	}
}

func TestRegisteredSpecRejectsMissingName(t *testing.T) {
	db := openRelationFilterDryRunDB(t)
	spec := NewRegisteredSpec("", Spec[relationFilterRoot, string, relationFilterField]{
		Model:    &relationFilterRoot{},
		Table:    "test_roots",
		IDColumn: "id",
		Fields:   query.FieldResolverFunc[relationFilterField](func(f relationFilterField) string { return f.Column() }),
	})

	err := spec.Validate(db)
	if err == nil || !strings.Contains(err.Error(), "repository spec name is required") {
		t.Fatalf("expected name error, got %v", err)
	}
}
