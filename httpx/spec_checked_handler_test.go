package httpx

import (
	"errors"
	"testing"

	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/repository"
)

func TestNewHookedCRUDHandlerFromSpecCheckedReturnsSpecError(t *testing.T) {
	_, err := NewHookedCRUDHandlerFromSpecChecked[struct{}, string, struct{}](
		repository.SpecDatabase{},
		repository.Spec[struct{}, string, string]{},
		func(repository.BaseRepositoryPort[struct{}, string, string], struct{}) (CRUDHandler, error) {
			return nil, nil
		},
		struct{}{},
	)
	if err == nil {
		t.Fatal("expected spec error")
	}
}

func TestNewHookedCRUDHandlerFromSpecCheckedDelegatesToBuilder(t *testing.T) {
	db := openSpecCheckedDryRunDB(t)
	called := false
	spec := repository.Spec[testSpecEntity, string, testSpecFilter]{
		Model:    &testSpecEntity{},
		Table:    "entities",
		IDColumn: "id",
		Fields:   query.FieldResolverFunc[testSpecFilter](func(testSpecFilter) string { return "id" }),
		DefaultSort: []query.Sort[testSpecFilter]{
			{Field: "id"},
		},
	}
	handler, err := NewHookedCRUDHandlerFromSpecChecked(
		repository.NewSpecDatabase(db),
		spec,
		func(repo repository.BaseRepositoryPort[testSpecEntity, string, testSpecFilter], hooks struct{}) (CRUDHandler, error) {
			called = repo != nil
			return nil, errors.New("boom")
		},
		struct{}{},
	)
	if err == nil || err.Error() != "boom" {
		t.Fatalf("expected builder error, got %v", err)
	}
	if !called {
		t.Fatal("expected builder to receive repo")
	}
	if handler != nil {
		t.Fatal("expected nil handler on builder error")
	}
}

type testSpecEntity struct {
	ID string `gorm:"column:id;primaryKey"`
}
type testSpecFilter string
