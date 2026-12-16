package httpx

import (
	"github.com/irovee/starter-base/repository"
)

// NewHookedCRUDHandlerFromSpecChecked constructs a spec-backed repository port
// and binds it into a generated or base-owned hook-aware CRUD handler
// constructor.
//
// Architecture role:
//   - Removes repeated bootstrap code that first calls
//     repository.NewRepositoryPortFromSpecChecked(...) and then immediately
//     feeds that repo into one hook-aware CRUD handler constructor.
//   - Keeps repo-plus-handler framework assembly in base while modules keep
//     only their business hook callbacks.
func NewHookedCRUDHandlerFromSpecChecked[T any, K comparable, Hooks any](
	database repository.SpecDatabase,
	spec repository.Spec[T, string, K],
	build func(repository.BaseRepositoryPort[T, string, K], Hooks) (CRUDHandler, error),
	hooks Hooks,
) (CRUDHandler, error) {
	repo, err := repository.NewRepositoryPortFromSpecDatabaseChecked(database, spec)
	if err != nil {
		return nil, err
	}
	return build(repo, hooks)
}
