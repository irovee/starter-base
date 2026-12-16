package usecase

import "context"

// BeforeCreateHook defines resource-specific validation or enrichment that
// runs before a create workflow persists data.
//
// Architecture contract:
//   - Implement this in module usecase packages, not handlers or repositories.
//   - Return domain/base errors; do not write HTTP responses or query storage.
type BeforeCreateHook[CreateRequest any] interface {
	BeforeCreate(context.Context, CreateRequest) error
}

// BeforeUpdateHook defines resource-specific validation or enrichment that
// runs before a full update workflow persists data.
//
// Architecture contract:
//   - Keep cross-resource workflow orchestration in explicit usecases.
//   - Keep persistence behind repository ports.
type BeforeUpdateHook[UpdateRequest any] interface {
	BeforeUpdate(context.Context, UpdateRequest) error
}

// BeforePatchHook defines resource-specific validation or enrichment that runs
// before a patch workflow persists explicitly selected fields.
//
// Architecture contract:
//   - Validate only the requested patch contract here.
//   - Do not infer fields that were not requested by the caller.
type BeforePatchHook[PatchRequest any, K comparable] interface {
	BeforePatch(context.Context, PatchRequest, []K) error
}

// BusinessRuleValidator defines resource-specific domain validation that runs
// after DTO mapping and structural validation but before persistence.
//
// Architecture contract:
//   - Use this for invariants that depend on normalized domain state.
//   - Keep cross-aggregate workflows in explicit usecases.
type BusinessRuleValidator[T any] interface {
	ValidateBusinessRule(context.Context, *T) error
}

// AfterCreateHook defines post-create behavior that runs after repository
// persistence succeeds.
//
// Architecture contract:
//   - Keep side effects idempotent.
//   - Do not write HTTP responses or bypass repository ports.
type AfterCreateHook[T any] interface {
	AfterCreate(context.Context, *T) error
}

// AfterUpdateHook defines post-update behavior that runs after repository
// persistence succeeds for full updates.
//
// Architecture contract:
//   - Prefer outbox/event handoff for durable side effects.
//   - Do not issue direct SQL from hook implementations.
type AfterUpdateHook[T any] interface {
	AfterUpdate(context.Context, *T) error
}

// AfterPatchHook defines post-patch behavior that runs after repository
// persistence succeeds for explicit field patches.
//
// Architecture contract:
//   - Use fields to scope side effects to the caller-requested patch.
//   - Do not infer unrequested field changes.
type AfterPatchHook[T any, K comparable] interface {
	AfterPatch(context.Context, *T, []K) error
}
