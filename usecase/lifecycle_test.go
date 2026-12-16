package usecase

import (
	"testing"
	"time"

	"github.com/irovee/starter-base/model"
)

type lifecycleEntity struct {
	ID        string
	CreatedAt time.Time
	UpdatedAt time.Time
	Name      string
}

type lifecycleMissingID struct {
	CreatedAt time.Time
	UpdatedAt time.Time
}

type lifecycleActorEntity struct {
	ID        string
	CreatedAt time.Time
	UpdatedAt time.Time
	CreatedBy string
	UpdatedBy string
}

type lifecycleEmbeddedBaseModelEntity struct {
	model.BaseModel
	ID string
}

type lifecycleCommandEntity struct {
	ID  string
	Now time.Time
}

type lifecycleMultiIDCommandEntity struct {
	TenantID    string
	AdminUserID string
	ClientID    string
	Now         time.Time
}

type lifecycleNativeTenantEntity struct {
	TenantID string
}

func TestAssignTenantIDUsesNativeUUIDv7Identity(t *testing.T) {
	tenantID := "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"
	entity := &lifecycleMultiIDCommandEntity{}
	if err := AssignTenantID(entity, tenantID); err != nil {
		t.Fatalf("AssignTenantID() error = %v", err)
	}
	if entity.TenantID != tenantID {
		t.Fatalf("TenantID = %v, want %v", entity.TenantID, tenantID)
	}
}

func TestWithStringIDAuditLifecycleSetsStandardFields(t *testing.T) {
	cfg := WithStringIDAuditLifecycle(DomainCRUDConfig[lifecycleEntity, string, struct{}, struct{}, struct{}, struct{}]{})
	entity := &lifecycleEntity{}
	if err := cfg.BeforeAdd(entity); err != nil {
		t.Fatalf("before add: %v", err)
	}
	if entity.ID == "" {
		t.Fatalf("expected generated ID")
	}
	if entity.CreatedAt.IsZero() || entity.UpdatedAt.IsZero() {
		t.Fatalf("expected audit timestamps to be set")
	}
	createdAt := entity.CreatedAt
	if err := cfg.BeforeWrite(entity); err != nil {
		t.Fatalf("before write: %v", err)
	}
	if entity.UpdatedAt.Before(createdAt) {
		t.Fatalf("expected updated_at to be refreshed")
	}
}

func TestWithStringIDAuditLifecyclePreservesOriginalHooks(t *testing.T) {
	cfg := WithStringIDAuditLifecycle(DomainCRUDConfig[lifecycleEntity, string, struct{}, struct{}, struct{}, struct{}]{
		BeforeAdd: func(entity *lifecycleEntity) error {
			entity.Name = "created"
			return nil
		},
		BeforeWrite: func(entity *lifecycleEntity) error {
			entity.Name = "updated"
			return nil
		},
	})
	entity := &lifecycleEntity{}
	if err := cfg.BeforeAdd(entity); err != nil {
		t.Fatalf("before add: %v", err)
	}
	if entity.Name != "created" {
		t.Fatalf("name = %q, want %q", entity.Name, "created")
	}
	if err := cfg.BeforeWrite(entity); err != nil {
		t.Fatalf("before write: %v", err)
	}
	if entity.Name != "updated" {
		t.Fatalf("name = %q, want %q", entity.Name, "updated")
	}
}

func TestWithStringIDAuditLifecycleRejectsMissingFields(t *testing.T) {
	cfg := WithStringIDAuditLifecycle(DomainCRUDConfig[lifecycleMissingID, string, struct{}, struct{}, struct{}, struct{}]{})
	entity := &lifecycleMissingID{}
	if err := cfg.BeforeAdd(entity); err == nil {
		t.Fatalf("expected missing lifecycle field error")
	}
}

func TestInitializeStringIDAuditEntityWithIDSetsStandardFields(t *testing.T) {
	entity := &lifecycleEntity{}
	if err := InitializeStringIDAuditEntityWithID(entity, "custom-id"); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if entity.ID != "custom-id" {
		t.Fatalf("id = %q, want %q", entity.ID, "custom-id")
	}
	if entity.CreatedAt.IsZero() || entity.UpdatedAt.IsZero() {
		t.Fatalf("expected audit timestamps to be set")
	}
}

func TestInitializeStringIDAuditEntityWithIDAtUsesProvidedTimestamp(t *testing.T) {
	now := time.Date(2026, time.June, 18, 9, 30, 0, 0, time.UTC)
	entity := &lifecycleEntity{}
	if err := InitializeStringIDAuditEntityWithIDAt(entity, "custom-id", now); err != nil {
		t.Fatalf("initialize at: %v", err)
	}
	if entity.ID != "custom-id" {
		t.Fatalf("id = %q, want %q", entity.ID, "custom-id")
	}
	if !entity.CreatedAt.Equal(now) {
		t.Fatalf("created_at = %v, want %v", entity.CreatedAt, now)
	}
	if !entity.UpdatedAt.Equal(now) {
		t.Fatalf("updated_at = %v, want %v", entity.UpdatedAt, now)
	}
}

func TestTouchUpdatedAtRefreshesUpdatedAt(t *testing.T) {
	entity := &lifecycleEntity{
		ID:        "id-1",
		CreatedAt: time.Now().UTC().Add(-time.Minute),
		UpdatedAt: time.Now().UTC().Add(-time.Minute),
	}
	updatedAt := entity.UpdatedAt
	if err := TouchUpdatedAt(entity); err != nil {
		t.Fatalf("touch updated_at: %v", err)
	}
	if !entity.UpdatedAt.After(updatedAt) {
		t.Fatalf("expected updated_at to move forward")
	}
}

func TestTouchUpdatedAtAtUsesProvidedTimestamp(t *testing.T) {
	now := time.Date(2026, time.June, 18, 10, 0, 0, 0, time.UTC)
	entity := &lifecycleEntity{
		ID:        "id-1",
		CreatedAt: now.Add(-time.Hour),
		UpdatedAt: now.Add(-time.Hour),
	}
	if err := TouchUpdatedAtAt(entity, now); err != nil {
		t.Fatalf("touch updated_at at: %v", err)
	}
	if !entity.UpdatedAt.Equal(now) {
		t.Fatalf("updated_at = %v, want %v", entity.UpdatedAt, now)
	}
}

func TestInitializeStringIDAuditActorEntityWithIDAtUsesProvidedActorAndTimestamp(t *testing.T) {
	now := time.Date(2026, time.June, 18, 10, 30, 0, 0, time.UTC)
	entity := &lifecycleActorEntity{}
	if err := InitializeStringIDAuditActorEntityWithIDAt(entity, "custom-id", "user-1", now); err != nil {
		t.Fatalf("initialize actor audit: %v", err)
	}
	if entity.ID != "custom-id" {
		t.Fatalf("id = %q, want %q", entity.ID, "custom-id")
	}
	if !entity.CreatedAt.Equal(now) || !entity.UpdatedAt.Equal(now) {
		t.Fatalf("expected audit timestamps to match %v", now)
	}
	if entity.CreatedBy != "user-1" || entity.UpdatedBy != "user-1" {
		t.Fatalf("expected actor fields to be set")
	}
}

func TestInitializeStringIDAuditEntityWithIDAtSupportsEmbeddedBaseModel(t *testing.T) {
	now := time.Date(2026, time.June, 18, 11, 0, 0, 0, time.UTC)
	entity := &lifecycleEmbeddedBaseModelEntity{}
	if err := InitializeStringIDAuditEntityWithIDAt(entity, "embedded-id", now); err != nil {
		t.Fatalf("initialize embedded base model: %v", err)
	}
	if entity.ID != "embedded-id" {
		t.Fatalf("id = %q, want %q", entity.ID, "embedded-id")
	}
	if !entity.CreatedAt.Equal(now) || !entity.UpdatedAt.Equal(now) {
		t.Fatalf("expected embedded base model timestamps to match %v", now)
	}
}

func TestInitializeStringIDNowCommandWithIDAtSetsCommandFields(t *testing.T) {
	now := time.Date(2026, time.June, 18, 11, 30, 0, 0, time.UTC)
	entity := &lifecycleCommandEntity{}
	if err := InitializeStringIDNowCommandWithIDAt(entity, "command-id", now); err != nil {
		t.Fatalf("initialize command: %v", err)
	}
	if entity.ID != "command-id" {
		t.Fatalf("id = %q, want %q", entity.ID, "command-id")
	}
	if !entity.Now.Equal(now) {
		t.Fatalf("now = %v, want %v", entity.Now, now)
	}
}

func TestInitializeStringFieldsAndNowCommandAtSetsNamedFields(t *testing.T) {
	now := time.Date(2026, time.June, 18, 11, 45, 0, 0, time.UTC)
	entity := &lifecycleMultiIDCommandEntity{}
	if err := InitializeStringFieldsAndNowCommandAt(entity, map[string]string{
		"TenantID":    "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f",
		"AdminUserID": "user-1",
		"ClientID":    "client-1",
	}, now); err != nil {
		t.Fatalf("initialize multi-id command: %v", err)
	}
	if entity.TenantID != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f" || entity.AdminUserID != "user-1" || entity.ClientID != "client-1" {
		t.Fatalf("expected named string fields to be set, got %+v", entity)
	}
	if !entity.Now.Equal(now) {
		t.Fatalf("now = %v, want %v", entity.Now, now)
	}
}
