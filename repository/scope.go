package repository

import (
	"context"
	"strings"
)

// ScopeProvider exposes the tenant/partner scope for repository operations.
//
// OSS carries scope as opaque strings and never imports tenant, auth,
// identity, or permissions packages. Tenant-scoped query/filter enforcement
// lives in starter-base-ee, which bridges canonical tenant identities into
// this interface. When no provider is present in context, tenant-enabled
// repositories behave exactly as before: required scopes fail, optional
// scopes run unscoped.
type ScopeProvider interface {
	// TenantID returns the tenant scope for the current operation. Empty
	// means no tenant scope was established.
	TenantID() string
	// PartnerID returns the commercial partner scope for the current
	// operation. Empty means no partner scope was established. OSS ignores
	// this value; EE enforcement consumes it.
	PartnerID() string
}

type scopeContextKey struct{}

// WithScopeProvider stores a ScopeProvider in context. A nil provider leaves
// the context unchanged.
func WithScopeProvider(ctx context.Context, provider ScopeProvider) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if provider == nil {
		return ctx
	}
	return context.WithValue(ctx, scopeContextKey{}, provider)
}

// ScopeProviderFromContext returns the ScopeProvider stored in context.
func ScopeProviderFromContext(ctx context.Context) (ScopeProvider, bool) {
	if ctx == nil {
		return nil, false
	}
	provider, ok := ctx.Value(scopeContextKey{}).(ScopeProvider)
	if !ok || provider == nil {
		return nil, false
	}
	return provider, true
}

// ScopeTenantID returns the trimmed tenant scope from context. Empty tenant
// IDs report not-ok so callers fail closed on required scopes and run
// unscoped on optional ones.
func ScopeTenantID(ctx context.Context) (string, bool) {
	provider, ok := ScopeProviderFromContext(ctx)
	if !ok {
		return "", false
	}
	id := strings.TrimSpace(provider.TenantID())
	if id == "" {
		return "", false
	}
	return id, true
}
