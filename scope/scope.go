// Package scope provides the provider-neutral ownership-scope contract used
// by base operations (outbox, scheduler, dead-letter recovery, capability
// invocation, lifecycle purge) without binding them to the tenant identity
// implementation.
//
// A scope ID is any canonical UUIDv7 ownership link carried as a string:
// tenant ownership in enterprise deployments, or another deployment-defined
// partition. Tenant-specific policy (tenant.ID typing, X-TENANT-ID header
// authority, tenant requestable-field bans) lives in starter-base-ee.
package scope

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// ID is the provider-neutral ownership-scope identity. It is satisfied by
// tenant.ID and by the generic UUIDv7 scope parsed by this package, so
// enterprise adapters can pass either without base code importing tenant.
type ID interface {
	String() string
	IsZero() bool
}

// uuidScope is the generic UUIDv7 scope value used when callers do not carry
// a tenant.ID.
type uuidScope struct{ value uuid.UUID }

func (id uuidScope) String() string {
	if id.value == uuid.Nil {
		return ""
	}
	return id.value.String()
}

func (id uuidScope) IsZero() bool { return id.value == uuid.Nil }

// newUUIDv7 returns a new RFC 9562 UUIDv7 using the current UTC time.
func newUUIDv7() uuid.UUID {
	id, err := uuid.NewV7()
	if err != nil {
		panic(fmt.Sprintf("generate UUIDv7: %v", err))
	}
	return id
}

// parseUUIDv7 accepts only canonical RFC 9562 UUIDv7 identifiers.
func parseUUIDv7(value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, fmt.Errorf("parse UUID: %w", err)
	}
	if id.Version() != 7 {
		return uuid.Nil, fmt.Errorf("UUID version %d is not allowed; expected version 7", id.Version())
	}
	if id.Variant() != uuid.RFC4122 {
		return uuid.Nil, fmt.Errorf("UUID variant %v is not RFC 4122", id.Variant())
	}
	if id.String() != value {
		return uuid.Nil, fmt.Errorf("UUID must use canonical lowercase representation")
	}
	return id, nil
}

// New returns a new canonical UUIDv7 scope identity.
func New() ID { return uuidScope{value: newUUIDv7()} }

// Parse accepts only canonical lowercase RFC 9562 UUIDv7 scope values.
func Parse(value string) (ID, error) {
	parsed, err := parseUUIDv7(strings.TrimSpace(value))
	if err != nil {
		return nil, fmt.Errorf("parse scope ID: %w", err)
	}
	return uuidScope{value: parsed}, nil
}

// MustParse parses a scope identity and panics on failure. It is intended
// for constants and tests; request and event boundaries must use Parse.
func MustParse(value string) ID {
	id, err := Parse(value)
	if err != nil {
		panic(err)
	}
	return id
}

// FromString accepts a tenant.ID, a scope ID, or a canonical UUIDv7 string
// and normalizes it to a scope ID.
func FromString(value string) (ID, error) { return Parse(value) }

type ctxKey struct{}

// WithID stores a scope ID in context. Tenant.ID values are accepted
// directly so enterprise callers can bridge trusted tenant context without
// base packages importing tenant at the call site.
func WithID(ctx context.Context, value any) context.Context {
	var scopeID ID
	switch typed := value.(type) {
	case ID:
		scopeID = typed
	case string:
		parsed, err := Parse(typed)
		if err != nil {
			panic(fmt.Sprintf("unsupported scope ID string: %v", err))
		}
		scopeID = parsed
	default:
		panic(fmt.Sprintf("unsupported scope ID type %T", value))
	}
	if scopeID == nil || scopeID.IsZero() {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, scopeID)
}

// FromContext returns the scope ID stored under the scope key. Enterprise
// callers bridge their trusted tenant context into this key via WithID;
// tenant-specific authority policy remains owned by the tenant/EE packages.
func FromContext(ctx context.Context) (ID, bool) {
	if value := ctx.Value(ctxKey{}); value != nil {
		if scopeID, ok := value.(ID); ok && scopeID != nil && !scopeID.IsZero() {
			return scopeID, true
		}
	}
	return nil, false
}
