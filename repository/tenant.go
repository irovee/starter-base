package repository

// TenantConfig controls per-entity multi-tenant behavior.
//
// SECURITY-CONTRACT:
// When Enabled is true, repositories must apply tenant filters to reads and
// write tenant ownership from context. Required means a missing scope is a
// request failure, not a reason to run an unscoped query. Scope arrives as an
// opaque string via ScopeProvider; canonical tenant identity enforcement
// lives in starter-base-ee.
type TenantConfig struct {
	Enabled     bool
	Column      string
	Required    bool
	AllowGlobal bool
}

// TenantSetter allows BaseRepository to assign tenant IDs on write.
//
// Expected implementation:
//   - Tenant-scoped models implement this method so BaseRepository can set the
//     tenant ID immediately before create. The value is the opaque scope
//     tenant string; EE bridges canonical tenant identities into it.
type TenantSetter interface {
	SetTenantID(string)
}

// DefaultTenantColumn is the conventional tenant discriminator column.
const DefaultTenantColumn = "tenant_id"
