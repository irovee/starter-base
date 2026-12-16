package repository

import "context"

type optimisticLockContextKey struct{}

// OptimisticLockConfig enables compare-and-swap protection for update and
// patch operations. Column normally points at updated_at or a numeric version.
//
// Architecture role:
//   - Allows generated repositories to prevent lost updates without requiring
//     each service to hand-code version predicates.
type OptimisticLockConfig struct {
	Enabled bool
	Column  string
}

// OptimisticLocker can be implemented by entities that carry the version value
// observed by the caller before mutation.
//
// Contract:
//   - Return false when the entity does not have a caller-observed lock value.
//   - Return true only for values that should be compared in the update
//     predicate.
type OptimisticLocker interface {
	OptimisticLockValue() (any, bool)
}

// WithOptimisticLock stores the expected lock value in context for the next
// repository update or patch.
//
// Extension:
//   - Services may use this when lock values come from request headers or DTOs
//     rather than the entity itself.
func WithOptimisticLock(ctx context.Context, value any) context.Context {
	return context.WithValue(ctx, optimisticLockContextKey{}, value)
}

// OptimisticLockValue reads the expected optimistic-lock value from context.
//
// Extension:
//   - HTTP and service layers may use this to verify that a request-level
//     precondition was propagated before calling repository writes.
func OptimisticLockValue(ctx context.Context) (any, bool) {
	return optimisticLockFromContext(ctx)
}

func optimisticLockFromContext(ctx context.Context) (any, bool) {
	value := ctx.Value(optimisticLockContextKey{})
	if value == nil {
		return nil, false
	}
	return value, true
}
