package repository

import (
	"context"
	"testing"
)

type scopeProviderFunc struct{ tenantID string }

func (p scopeProviderFunc) TenantID() string { return p.tenantID }

func (p scopeProviderFunc) PartnerID() string { return "" }

func scopeCtx(tenantID string) context.Context {
	return WithScopeProvider(context.Background(), scopeProviderFunc{tenantID: tenantID})
}

type optionalTenantWriteEntity struct {
	TenantID *string
}

func (e *optionalTenantWriteEntity) SetTenantID(value string) {
	e.TenantID = &value
}

func TestApplyTenantOnWritePreservesAbsentOptionalTenant(t *testing.T) {
	repository := &BaseRepository[optionalTenantWriteEntity, string, string]{
		tenant: TenantConfig{Enabled: true, Column: "tenant_id", Required: false, AllowGlobal: true},
	}
	entity := &optionalTenantWriteEntity{}
	ctx := scopeCtx("01890f8e-7b6d-7cc0-88c4-dc0c0c07398f")

	if err := repository.applyTenantOnWrite(ctx, entity); err != nil {
		t.Fatalf("apply optional tenant: %v", err)
	}
	if entity.TenantID != nil {
		t.Fatalf("optional tenant was populated from routing context: %s", *entity.TenantID)
	}
}

func TestApplyTenantOnWritePreservesExplicitOptionalTenant(t *testing.T) {
	repository := &BaseRepository[optionalTenantWriteEntity, string, string]{
		tenant: TenantConfig{Enabled: true, Column: "tenant_id", Required: false, AllowGlobal: true},
	}
	want := "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a"
	entity := &optionalTenantWriteEntity{TenantID: &want}
	ctx := scopeCtx("01890f8e-7b6d-7cc0-88c4-dc0c0c07398f")

	if err := repository.applyTenantOnWrite(ctx, entity); err != nil {
		t.Fatalf("apply optional tenant: %v", err)
	}
	if entity.TenantID == nil || *entity.TenantID != want {
		t.Fatalf("optional tenant changed: got %v want %s", entity.TenantID, want)
	}
}

func TestApplyTenantOnWriteAssignsRequiredTenant(t *testing.T) {
	repository := &BaseRepository[optionalTenantWriteEntity, string, string]{
		tenant: TenantConfig{Enabled: true, Column: "tenant_id", Required: true},
	}
	entity := &optionalTenantWriteEntity{}
	want := "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"

	if err := repository.applyTenantOnWrite(scopeCtx(want), entity); err != nil {
		t.Fatalf("apply required tenant: %v", err)
	}
	if entity.TenantID == nil || *entity.TenantID != want {
		t.Fatalf("required tenant = %v, want %s", entity.TenantID, want)
	}
}
