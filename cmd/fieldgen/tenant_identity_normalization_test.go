package main

import "testing"

func TestNormalizeTenantIdentityFieldUsesCanonicalType(t *testing.T) {
	fields := []fieldInfo{{Name: "TenantID", Column: "tenant_id", GoType: "string"}}

	normalized, err := normalizeTenantIdentityField(fields, tenantInfo{Enabled: true, FieldName: "TenantID"})
	if err != nil {
		t.Fatalf("normalizeTenantIdentityField() error = %v", err)
	}
	if got := normalized[0].GoType; got != "tenant.ID" {
		t.Fatalf("tenant Go type = %q, want tenant.ID", got)
	}
	if normalized[0].Nullable {
		t.Fatal("tenant identity must not be nullable")
	}
}

func TestNormalizeTenantIdentityFieldPreservesOptionalControlPlaneContext(t *testing.T) {
	fields := []fieldInfo{{Name: "TenantID", Column: "tenant_id", GoType: "string"}}

	normalized, err := normalizeTenantIdentityField(fields, tenantInfo{Enabled: true, FieldName: "TenantID", AllowGlobal: true})
	if err != nil {
		t.Fatalf("normalizeTenantIdentityField() error = %v", err)
	}
	if got := normalized[0].GoType; got != "*tenant.ID" {
		t.Fatalf("optional tenant Go type = %q, want *tenant.ID", got)
	}
	if !normalized[0].Nullable {
		t.Fatal("optional tenant context must remain nullable")
	}
}
