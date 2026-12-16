package usecase

import (
	"fmt"
	"reflect"
	"strings"
	"time"
)

// WithStringIDAuditLifecycle wraps a DomainCRUDConfig with the standard base
// lifecycle for resources that expose exported `ID string`, `CreatedAt
// time.Time`, and `UpdatedAt time.Time` fields.
//
// Architecture contract:
//   - Use this for standard CRUD resources instead of repeating ID/timestamp
//     stamping in every module usecase or handler package.
//   - Keep product-specific mutation logic in the original BeforeAdd /
//     BeforeWrite callbacks that this helper wraps.
func WithStringIDAuditLifecycle[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response] {
	originalBeforeAdd := cfg.BeforeAdd
	cfg.BeforeAdd = func(entity *T) error {
		if err := assignStringIDAuditFields(entity); err != nil {
			return err
		}
		if originalBeforeAdd != nil {
			return originalBeforeAdd(entity)
		}
		return nil
	}

	originalBeforeWrite := cfg.BeforeWrite
	cfg.BeforeWrite = func(entity *T) error {
		if err := assignUpdatedAtField(entity, time.Now().UTC()); err != nil {
			return err
		}
		if originalBeforeWrite != nil {
			return originalBeforeWrite(entity)
		}
		return nil
	}

	return cfg
}

// InitializeStringIDAuditEntity sets standard ID, created_at, and updated_at
// fields using the base default ID generator.
func InitializeStringIDAuditEntity[T any](entity *T) error {
	return InitializeStringIDAuditEntityWithIDAt(entity, DefaultIDGenerator(), time.Now().UTC())
}

// InitializeStringIDAuditEntityWithID sets standard ID, created_at, and
// updated_at fields using the provided ID. This keeps manual CRUD paths aligned
// with the base audit contract even when the caller owns ID selection.
func InitializeStringIDAuditEntityWithID[T any](entity *T, id string) error {
	return InitializeStringIDAuditEntityWithIDAt(entity, id, time.Now().UTC())
}

// InitializeStringIDAuditEntityAt sets standard ID, created_at, and updated_at
// fields using the base default ID generator and the provided timestamp.
func InitializeStringIDAuditEntityAt[T any](entity *T, now time.Time) error {
	return InitializeStringIDAuditEntityWithIDAt(entity, DefaultIDGenerator(), now)
}

// InitializeStringIDAuditEntityWithIDAt sets standard ID, created_at, and
// updated_at fields using the provided ID and timestamp.
func InitializeStringIDAuditEntityWithIDAt[T any](entity *T, id string, now time.Time) error {
	return assignStringIDAuditFieldsWithID(entity, id, now.UTC())
}

// InitializeStringIDAuditActorEntityAt sets standard ID, created_at,
// updated_at, created_by, and updated_by fields using the base default ID
// generator and the provided actor/timestamp.
func InitializeStringIDAuditActorEntityAt[T any](entity *T, actorID string, now time.Time) error {
	return InitializeStringIDAuditActorEntityWithIDAt(entity, DefaultIDGenerator(), actorID, now)
}

// InitializeStringIDAuditActorEntityWithIDAt sets standard ID, created_at,
// updated_at, created_by, and updated_by fields using the provided ID,
// actor, and timestamp.
func InitializeStringIDAuditActorEntityWithIDAt[T any](entity *T, id string, actorID string, now time.Time) error {
	now = now.UTC()
	if err := assignStringIDAuditFieldsWithID(entity, id, now); err != nil {
		return err
	}
	value, err := lifecycleStruct(entity)
	if err != nil {
		return err
	}
	if err := setStringField(value, "CreatedBy", actorID); err != nil {
		return err
	}
	return setStringField(value, "UpdatedBy", actorID)
}

// TouchUpdatedAt refreshes the standard updated_at field on an entity.
func TouchUpdatedAt[T any](entity *T) error {
	return TouchUpdatedAtAt(entity, time.Now().UTC())
}

// InitializeStringIDNowCommandWithIDAt sets standard ID and Now fields on
// repository command structs that do not own full CreatedAt/UpdatedAt columns
// but still require consistent command metadata.
func InitializeStringIDNowCommandWithIDAt[T any](entity *T, id string, now time.Time) error {
	now = now.UTC()
	value, err := lifecycleStruct(entity)
	if err != nil {
		return err
	}
	if err := setStringField(value, "ID", id); err != nil {
		return err
	}
	return setTimeField(value, "Now", now)
}

// InitializeStringFieldsAndNowCommandAt sets multiple named string fields plus
// a standard Now field on repository command structs. Use this for provisioning
// or orchestration commands that allocate more than one generated identifier.
func InitializeStringFieldsAndNowCommandAt[T any](entity *T, stringFields map[string]string, now time.Time) error {
	now = now.UTC()
	value, err := lifecycleStruct(entity)
	if err != nil {
		return err
	}
	for name, fieldValue := range stringFields {
		if err := setStringField(value, name, fieldValue); err != nil {
			return err
		}
	}
	return setTimeField(value, "Now", now)
}

// TouchUpdatedAtAt refreshes the standard updated_at field on an entity using
// the provided timestamp.
func TouchUpdatedAtAt[T any](entity *T, now time.Time) error {
	return assignUpdatedAtField(entity, now.UTC())
}

// AssignTenantID writes a tenant identity onto a domain entity.
//
// OSS carries the tenant identity as an opaque string and supports string
// TenantID fields only; canonical UUIDv7 tenant.ID enforcement lives in the
// starter-base-ee wrapper, which bridges typed identities into this call.
func AssignTenantID[T any](entity *T, tenantID string) error {
	if strings.TrimSpace(tenantID) == "" {
		return fmt.Errorf("tenant ID is required")
	}
	value, err := lifecycleStruct(entity)
	if err != nil {
		return err
	}
	field := value.FieldByName("TenantID")
	if !field.IsValid() || !field.CanSet() {
		return fmt.Errorf("lifecycle entity must expose settable TenantID")
	}
	if field.Kind() == reflect.String {
		field.SetString(tenantID)
		return nil
	}
	return fmt.Errorf("lifecycle entity TenantID must be a settable string")
}

func assignStringIDAuditFields(entity any) error {
	return assignStringIDAuditFieldsWithID(entity, DefaultIDGenerator(), time.Now().UTC())
}

func assignStringIDAuditFieldsWithID(entity any, id string, now time.Time) error {
	value, err := lifecycleStruct(entity)
	if err != nil {
		return err
	}
	if err := setStringField(value, "ID", id); err != nil {
		return err
	}
	if err := setTimeField(value, "CreatedAt", now); err != nil {
		return err
	}
	return setTimeField(value, "UpdatedAt", now)
}

func assignUpdatedAtField(entity any, now time.Time) error {
	value, err := lifecycleStruct(entity)
	if err != nil {
		return err
	}
	return setTimeField(value, "UpdatedAt", now)
}

// assignAuditActors stamps CreatedBy/UpdatedBy from actorID when the entity
// exposes those fields and they are still empty. Explicit values are never
// overwritten so governed commands and seeds keep their own attribution, and
// an empty actor (system context without a subject) leaves the entity
// untouched. Base-goal requires standard tenant resources to persist audit
// actors; without this, UUID audit columns reject the write while varchar
// columns silently store empty attribution.
func assignAuditActors(entity any, actorID string) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" || entity == nil {
		return
	}
	value := reflect.ValueOf(entity)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return
	}
	value = value.Elem()
	if value.Kind() != reflect.Struct {
		return
	}
	for _, name := range []string{"CreatedBy", "UpdatedBy"} {
		field := value.FieldByName(name)
		if !field.IsValid() || !field.CanSet() || field.Kind() != reflect.String {
			continue
		}
		if strings.TrimSpace(field.String()) == "" {
			field.SetString(actorID)
		}
	}
}

func lifecycleStruct(entity any) (reflect.Value, error) {
	if entity == nil {
		return reflect.Value{}, fmt.Errorf("lifecycle entity is nil")
	}
	value := reflect.ValueOf(entity)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return reflect.Value{}, fmt.Errorf("lifecycle entity must be a non-nil pointer")
	}
	value = value.Elem()
	if value.Kind() != reflect.Struct {
		return reflect.Value{}, fmt.Errorf("lifecycle entity must point to a struct")
	}
	return value, nil
}

func setStringField(value reflect.Value, name string, fieldValue string) error {
	field := value.FieldByName(name)
	if !field.IsValid() || !field.CanSet() || field.Kind() != reflect.String {
		return fmt.Errorf("lifecycle entity must expose settable %s string", name)
	}
	field.SetString(fieldValue)
	return nil
}

func setTimeField(value reflect.Value, name string, fieldValue time.Time) error {
	field := value.FieldByName(name)
	if !field.IsValid() || !field.CanSet() || field.Type() != reflect.TypeOf(time.Time{}) {
		return fmt.Errorf("lifecycle entity must expose settable %s time.Time", name)
	}
	field.Set(reflect.ValueOf(fieldValue))
	return nil
}
