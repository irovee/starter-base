package httpx

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
)

// mirrorTenantID stores the tenant in the seam-local tenant context.
// Test-only bridge. (Legacy tenant.WithID propagation was dropped: no
// starter-base production code reads it anymore.)
func mirrorTenantID(ctx context.Context, tenantID string) context.Context {
	if parsed, err := ParseTenantID(tenantID); err == nil {
		ctx = WithTenantID(ctx, parsed)
	}
	return ctx
}

// mirrorLocalClaims stores seam-local claims in context. Test-only helper so
// test files never import the owner auth package directly.
func mirrorLocalClaims(ctx context.Context, claims *Claims) context.Context {
	return WithClaims(ctx, claims)
}

// mustCanonicalCatalog validates exact permissions through the seam-local
// catalog so tests never import the owner permissions catalog.
func mustCanonicalCatalog(t *testing.T, values []string) ([]string, string) {
	t.Helper()
	catalog, version, err := canonicalPermissionCatalog(values)
	if err != nil {
		t.Fatal(err)
	}
	return catalog, version
}

// mustEncodeLocalBits encodes exact permissions against a canonical catalog
// using the seam-local bit positions.
func mustEncodeLocalBits(t *testing.T, permissions, catalog []string) string {
	t.Helper()
	index := make(map[string]int, len(catalog))
	for i, permission := range catalog {
		index[strings.TrimSpace(permission)] = i
	}
	bits := make([]byte, (len(catalog)+7)/8)
	for _, permission := range permissions {
		i, ok := index[strings.TrimSpace(permission)]
		if !ok {
			t.Fatalf("permission %q is not in catalog", permission)
		}
		bits[i/8] |= byte(1 << uint(i%8))
	}
	return base64.RawURLEncoding.EncodeToString(bits)
}
