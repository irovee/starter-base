package basemetadata

import (
	"fmt"
	"strings"
)

// ModuleSetting explicitly places a resource in its module's settings catalog.
func ModuleSetting(category, description string, order int, keywords ...string) *FrontendSettingsDefinition {
	return &FrontendSettingsDefinition{
		Category:    category,
		Description: description,
		Order:       order,
		Keywords:    append([]string(nil), keywords...),
	}
}

// ScopedResourceOption customizes BaseScopedResource defaults. Tenant-specific
// policy (tenant_id enforcement, X-TENANT-ID authority) is applied by the
// enterprise basemetadata_tenant decorators; base options stay scope-agnostic.
type ScopedResourceOption func(*scopedResourceOptions)

type scopedResourceOptions struct {
	deletedAtResponseable bool
	scopeGORMOptions      []string
	identityGORMOptions   []string
	scopeIdentityUnique   bool
	indexPolicy           IndexPolicy
	queryWorkloads        []QueryWorkloadDefinition
}

// WithQueryWorkloads declares the named query shapes that justify non-unique
// indexes for a resource. Audit timestamp sorting is enabled only when a
// workload explicitly orders by that field.
func WithQueryWorkloads(workloads ...QueryWorkloadDefinition) ScopedResourceOption {
	return func(opts *scopedResourceOptions) {
		opts.queryWorkloads = append(opts.queryWorkloads, workloads...)
		opts.indexPolicy = IndexPolicyWorkload
	}
}

// WithScopeIdentityUnique adds the composite identity key required by
// scope-joined foreign keys without changing existing module schemas.
func WithScopeIdentityUnique() ScopedResourceOption {
	return func(opts *scopedResourceOptions) { opts.scopeIdentityUnique = true }
}

// WithScopeParentIdentityUnique adds a unique (id, parent, scope) key so a
// parent's active-version reference can prove that the selected version
// belongs to that exact parent, not merely to the same scope.
func WithScopeParentIdentityUnique(parentColumn, indexName string) ScopedResourceOption {
	return func(opts *scopedResourceOptions) {
		parentColumn = strings.TrimSpace(parentColumn)
		indexName = strings.TrimSpace(indexName)
		if parentColumn == "" || indexName == "" {
			return
		}
		opts.identityGORMOptions = append(opts.identityGORMOptions, "uniqueIndex:"+indexName+",priority:1")
		opts.scopeGORMOptions = append(opts.scopeGORMOptions, "uniqueIndex:"+indexName+",priority:3")
	}
}

// WithWorkloadIndexes opts a resource into query-shaped indexing. Unnamed
// single-field indexes are not generated; named, unique, scope, foreign-key,
// and vector indexes remain governed by metadata.
func WithWorkloadIndexes() ScopedResourceOption {
	return func(opts *scopedResourceOptions) { opts.indexPolicy = IndexPolicyWorkload }
}

// WithDeletedAtResponseable controls whether the generated deleted_at metadata
// is exposed in API responses.
func WithDeletedAtResponseable(value bool) ScopedResourceOption {
	return func(opts *scopedResourceOptions) {
		opts.deletedAtResponseable = value
	}
}

// WithScopeGORMOptions appends persistence options to the standard internal
// scope field. Use it when a scoped resource needs the scope column to
// participate in a compound index without exposing scope ownership to API
// request contracts.
func WithScopeGORMOptions(options ...string) ScopedResourceOption {
	return func(opts *scopedResourceOptions) {
		for _, option := range options {
			if option = strings.TrimSpace(option); option != "" {
				opts.scopeGORMOptions = append(opts.scopeGORMOptions, option)
			}
		}
	}
}

// BaseScopedResource builds the standard scope-owned, soft-deleted resource
// shape used by metadata-driven modules. The scope (for example tenant
// isolation) is described entirely by the scope definition: column, header,
// and field name. Tenant-specific authority enforcement lives in the
// enterprise basemetadata_tenant decorators.
//
// FRAMEWORK-EXTENSION-POINT:
// Business modules should compose this helper instead of copying scope,
// soft-delete, audit, and cursor pagination metadata locally.
func BaseScopedResource(name, table string, scope TenantDefinition, fields map[string]FieldDefinition, opts ...ScopedResourceOption) ResourceDefinition {
	cfg := scopedResourceOptions{deletedAtResponseable: true, indexPolicy: IndexPolicyWorkload}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	scopeColumn := strings.TrimSpace(scope.Column)
	if scopeColumn == "" {
		scopeColumn = "scope_id"
	}
	scopeField := ScopeField(scopeColumn, table, scope.FieldName)
	idField := IDField(table)
	if len(cfg.identityGORMOptions) > 0 {
		idField.GORMOptions += ";" + strings.Join(cfg.identityGORMOptions, ";")
	}
	if cfg.scopeIdentityUnique && scope.Enabled {
		indexName := "ux_" + table + "_id_scope"
		idField.GORMOptions += ";uniqueIndex:" + indexName + ",priority:1"
		scopeField.GORMOptions += ";uniqueIndex:" + indexName + ",priority:2"
	}
	if len(cfg.scopeGORMOptions) > 0 {
		scopeField.GORMOptions += ";" + strings.Join(cfg.scopeGORMOptions, ";")
	}
	all := map[string]FieldDefinition{
		"id":         idField,
		"created_at": AuditTimeField("CreatedAt", "created_at", false),
		"updated_at": AuditTimeField("UpdatedAt", "updated_at", false),
		"created_by": AuditActorField("CreatedBy", "created_by"),
		"updated_by": AuditActorField("UpdatedBy", "updated_by"),
		"deleted_at": NullableTimeField("DeletedAt", "deleted_at", false, cfg.deletedAtResponseable, false, "index"),
	}
	if scope.Enabled {
		all[scopeColumn] = scopeField
	}
	for key, field := range fields {
		all[key] = field
	}
	for _, workload := range cfg.queryWorkloads {
		for _, order := range workload.Order {
			field, ok := all[order.Field]
			if ok {
				field.Sortable = true
				all[order.Field] = field
			}
		}
	}
	definition := ResourceDefinition{
		Name:           name,
		TableName:      table,
		PrimaryKey:     "id",
		IndexPolicy:    cfg.indexPolicy,
		QueryWorkloads: append([]QueryWorkloadDefinition{{Name: "crud.list.by_id", Purpose: "stable UUIDv7 newest-first list", Order: []SortDefinition{{Field: "id", Direction: DESC}}, Predicate: "deleted_at IS NULL", UsesPrimaryKey: true}}, cfg.queryWorkloads...),
		Fields:         all,
		SoftDelete: &SoftDeleteDefinition{
			Enabled:      true,
			Column:       "deleted_at",
			Mode:         "timestamp",
			IncludeParam: "include_deleted",
		},
		Pagination: &PaginationDefinition{Mode: "cursor", CursorCol: "id", CursorDesc: true},
		Frontend: FrontendDefinition{
			Ownership: FrontendStandard,
			Visible:   true,
		},
	}
	if scope.Enabled {
		tenant := scope
		definition.Tenant = &tenant
	}
	return definition
}

// BaseGlobalResource builds a non-scoped, soft-deleted catalog with the
// platform-standard identity, audit, and cursor contracts. It is the canonical
// generic builder; scoped ownership is added via BaseScopedResource or the
// enterprise tenant decorators.
func BaseGlobalResource(name, table string, fields map[string]FieldDefinition) ResourceDefinition {
	all := map[string]FieldDefinition{
		"id": IDField(table), "created_at": AuditTimeField("CreatedAt", "created_at", false), "updated_at": AuditTimeField("UpdatedAt", "updated_at", false),
		"created_by": AuditActorField("CreatedBy", "created_by"), "updated_by": AuditActorField("UpdatedBy", "updated_by"), "deleted_at": NullableTimeField("DeletedAt", "deleted_at", false, true, false, "index"),
	}
	for key, field := range fields {
		all[key] = field
	}
	return ResourceDefinition{Name: name, TableName: table, PrimaryKey: "id", IndexPolicy: IndexPolicyWorkload, QueryWorkloads: []QueryWorkloadDefinition{{Name: "crud.list.by_id", Purpose: "stable UUIDv7 newest-first list", Order: []SortDefinition{{Field: "id", Direction: DESC}}, Predicate: "deleted_at IS NULL", UsesPrimaryKey: true}}, Fields: all, SoftDelete: &SoftDeleteDefinition{Enabled: true, Column: "deleted_at", Mode: "timestamp", IncludeParam: "include_deleted"}, Pagination: &PaginationDefinition{Mode: "cursor", CursorCol: "id", CursorDesc: true}, Frontend: FrontendDefinition{Ownership: FrontendStandard, Visible: true}}
}

// WithAccess returns a resource with an explicit organizational row-access
// contract. Scope isolation remains independently mandatory.

// WithFrontend returns a copy with explicit frontend ownership metadata.
func WithFrontend(resource ResourceDefinition, frontend FrontendDefinition) ResourceDefinition {
	resource.Frontend = frontend
	return resource
}

// WithAPICollectionPath returns a resource with one canonical versioned API
// collection path. Use this only when preserving a public short path or when a
// module-qualified path is required to resolve a deployment-pack collision.
func WithAPICollectionPath(resource ResourceDefinition, collectionPath string) ResourceDefinition {
	resource.API.CollectionPath = strings.TrimSpace(collectionPath)
	return resource
}

// WithExactCRUDPermissions requires exact Auth grants for every generated CRUD
// operation. Namespace and resource wildcard grants remain valid only for
// compatibility resources that do not opt into this production boundary.
func WithExactCRUDPermissions(resource ResourceDefinition) ResourceDefinition {
	resource.ExactCRUDPermissions = true
	return resource
}

// WithExactCRUDReadPermission requires an exact Auth grant for generated CRUD
// read operations while retaining compatibility permission matching for writes
// and deletes. Use this when only the read authority is published.
func WithExactCRUDReadPermission(resource ResourceDefinition) ResourceDefinition {
	resource.ExactCRUDReadPermission = true
	return resource
}

// ResourceAPICollectionPath resolves the canonical full API collection path.
// Existing explicit frontend endpoints remain a compatibility input while
// modules migrate them to APIDefinition; new definitions should use API only.
func ResourceAPICollectionPath(resource ResourceDefinition) string {
	if collectionPath := strings.TrimSpace(resource.API.CollectionPath); collectionPath != "" {
		return collectionPath
	}
	if endpoint := strings.TrimSpace(resource.Frontend.Endpoint); endpoint != "" {
		return endpoint
	}
	return "/v1/" + strings.ReplaceAll(resource.TableName, "_", "-")
}

// ResourceAPIRoutePath returns the collection path relative to the versioned
// /v1 router group used by generated CRUD registrars.
func ResourceAPIRoutePath(resource ResourceDefinition) string {
	return strings.TrimPrefix(ResourceAPICollectionPath(resource), "/v1")
}

// WithAccess returns a resource with an explicit organizational row-access
// contract. Tenant isolation remains independently mandatory.
func WithAccess(resource ResourceDefinition, access AccessDefinition) ResourceDefinition {
	resource.Access = &access
	return resource
}

func FixedScopeAccess(scopeType, idField string, sensitivity AccessSensitivity, sharePermissions ...string) AccessDefinition {
	return AccessDefinition{
		Scope:       ScopeDefinition{Mode: ScopeFixed, Type: scopeType, IDField: idField},
		Sharing:     SharingDefinition{Enabled: len(sharePermissions) > 0, Permissions: append([]string(nil), sharePermissions...)},
		Sensitivity: sensitivity,
	}
}

func PolymorphicScopeAccess(typeField, idField string, sensitivity AccessSensitivity, sharePermissions ...string) AccessDefinition {
	return AccessDefinition{
		Scope:       ScopeDefinition{Mode: ScopePolymorphic, TypeField: typeField, IDField: idField},
		Sharing:     SharingDefinition{Enabled: len(sharePermissions) > 0, Permissions: append([]string(nil), sharePermissions...)},
		Sensitivity: sensitivity,
	}
}

// AsReadOnly marks a resource as query-only and removes every request/write
// capability. Persistence code may still create and update it through explicit
// workflow repositories.
func AsReadOnly(resource ResourceDefinition) ResourceDefinition {
	resource.ReadOnly = true
	for key, field := range resource.Fields {
		field.Requestable = false
		field.Creatable = false
		field.Updatable = false
		field.Patchable = false
		field.Required = false
		resource.Fields[key] = field
	}
	return resource
}

// AsCommandControlled suppresses public CRUD mutation routes while preserving
// request projections for explicit application commands. Command handlers are
// responsible for lifecycle validation, locking, auditing, and atomic writes.
func AsCommandControlled(resource ResourceDefinition) ResourceDefinition {
	resource.CommandControlled = true
	return resource
}

// IsPublicReadOnly reports whether generic HTTP and frontend mutation surfaces
// must be suppressed for a resource.
func IsPublicReadOnly(resource ResourceDefinition) bool {
	return resource.ReadOnly || resource.CommandControlled
}

// WithoutDelete preserves standard create/read/update routes while suppressing
// generic deletion. Governed lifecycle transitions must use explicit commands.
func WithoutDelete(resource ResourceDefinition) ResourceDefinition {
	resource.DeleteDisabled = true
	return resource
}

// AsAppendOnly exposes create/list/get while suppressing update, patch, delete,
// archive, and restore routes. Corrections must be represented by new records.
func AsAppendOnly(resource ResourceDefinition) ResourceDefinition {
	resource.AppendOnly = true
	for key, field := range resource.Fields {
		field.Updatable = false
		field.Patchable = false
		resource.Fields[key] = field
	}
	return resource
}

// CreateOnlyField allows a field to participate in initial creation while
// reserving subsequent changes for an explicit command workflow.
func CreateOnlyField(field FieldDefinition) FieldDefinition {
	field.Updatable = false
	field.Patchable = false
	return field
}

// IDField builds the platform-standard UUID primary-key metadata.
func IDField(table string) FieldDefinition {
	return FieldDefinition{
		Name:         "ID",
		JSONName:     "id",
		DBColumn:     "id",
		DataType:     UUID,
		GoType:       "string",
		GORMOptions:  "type:uuid;primaryKey",
		Responseable: true,
		Selectable:   true,
		Sortable:     true,
	}
}

// StringIDField builds string primary-key metadata with caller-supplied GORM
// options.
func StringIDField(gorm string) FieldDefinition {
	return FieldDefinition{
		Name:         "ID",
		JSONName:     "id",
		DBColumn:     "id",
		DataType:     STRING,
		GoType:       "string",
		GORMOptions:  gorm,
		Responseable: true,
		Selectable:   true,
	}
}

// ScopeField builds the standard internal scope-ownership metadata. The scope
// column carries the owning scope (for example a tenant) and is never part
// of client request contracts. Enterprise tenant deployments use the
// basemetadata_tenant decorator for the canonical tenant_id shape.
func ScopeField(column, table, fieldName string) FieldDefinition {
	column = strings.TrimSpace(column)
	if column == "" {
		column = "scope_id"
	}
	name := strings.TrimSpace(fieldName)
	if name == "" {
		name = "ScopeID"
	}
	return FieldDefinition{
		Name:         name,
		JSONName:     column,
		DBColumn:     column,
		DataType:     UUID,
		GoType:       "string",
		GORMOptions:  "type:uuid;not null;index:idx_" + table + "_scope",
		Responseable: true,
		Filterable:   true,
		Selectable:   true,
	}
}

// ScopeReferenceField builds internal scope reference metadata for modules
// that model the owning scope as a reference while keeping it out of client
// payloads.
func ScopeReferenceField(name, json, scopeResource, gorm string) FieldDefinition {
	return FieldDefinition{
		Name:         name,
		JSONName:     json,
		DBColumn:     json,
		DataType:     REFERENCE,
		GoType:       "string",
		GORMOptions:  ensureGORMType(gorm, "uuid"),
		Responseable: false,
		Filterable:   true,
		Reference:    &ReferenceDefinition{Resource: scopeResource, ValueField: "id", LabelField: "id"},
	}
}

// UUIDField builds an internal UUID value. Internal references should normally
// use ReferenceField so ownership and lookup metadata remain explicit.
func UUIDField(name, json, gorm string, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	return Field(name, json, UUID, "string", ensureNullableUUIDDefault(ensureGORMType(gorm, "uuid"), required), !required, required, requestable, responseable, filterable, sortable)
}

// NullableUUIDField builds a nullable internal UUID value.
func NullableUUIDField(name, json, gorm string, requestable, responseable, filterable, sortable bool) FieldDefinition {
	return Field(name, json, UUID, "string", ensureNullableUUIDDefault(ensureGORMType(gorm, "uuid"), false), true, false, requestable, responseable, filterable, sortable)
}

// NullableUUIDPointerField preserves absent-versus-present UUID state in the
// generated domain projection.
func NullableUUIDPointerField(name, json, gorm string, requestable, responseable, filterable, sortable bool) FieldDefinition {
	return Field(name, json, UUID, "*string", ensureNullableUUIDDefault(ensureGORMType(gorm, "uuid"), false), true, false, requestable, responseable, filterable, sortable)
}

// SystemUUIDField builds a platform UUID populated by authenticated or
// governed server-side workflows rather than accepted from a request body.
func SystemUUIDField(name, json, gorm string, nullable, responseable, filterable, sortable bool) FieldDefinition {
	return Field(name, json, UUID, "string", ensureNullableUUIDDefault(ensureGORMType(gorm, "uuid"), !nullable), nullable, false, false, responseable, filterable, sortable)
}

// ExternalReferenceField explicitly models a non-UUID identifier owned by an
// external system. It prevents *_id naming from silently weakening the UUID
// contract for platform-owned references.
func ExternalReferenceField(name, json, gorm string, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	return Field(name, json, STRING, "string", gorm, false, required, requestable, responseable, filterable, sortable)
}

// DomainNameField models a DNS name or WebAuthn relying-party identifier.
// Such identifiers may conventionally end in "_id", but they are strings,
// never platform UUID references.
func DomainNameField(name, json, gorm string, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	field := Field(name, json, STRING, "string", gorm, false, required, requestable, responseable, filterable, sortable)
	field.Validation = append(field.Validation, ValidationRule{Type: "hostname"})
	return field
}

// NullableExternalReferenceField models an optional identifier owned by an
// external system without applying the platform UUID convention for *_id.
func NullableExternalReferenceField(name, json, gorm string, requestable, responseable, filterable, sortable bool) FieldDefinition {
	return Field(name, json, STRING, "string", gorm, true, false, requestable, responseable, filterable, sortable)
}

// StringField builds string metadata with standard CRUD capability flags.
func StringField(name, json, gorm string, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(json)), "_id") {
		return UUIDField(name, json, gorm, required, requestable, responseable, filterable, sortable)
	}
	return Field(name, json, STRING, "string", gorm, false, required, requestable, responseable, filterable, sortable)
}

// NullableStringField builds string metadata when nil and empty string have
// different domain meaning.
func NullableStringField(name, json, gorm string, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(json)), "_id") {
		return UUIDField(name, json, gorm, required, requestable, responseable, filterable, sortable)
	}
	return Field(name, json, STRING, "string", gorm, !required, required, requestable, responseable, filterable, sortable)
}

// TextField builds text metadata that is not sortable by default.
func TextField(name, json string, requestable, responseable, filterable bool) FieldDefinition {
	return Field(name, json, STRING, "string", "type:text", false, false, requestable, responseable, filterable, false)
}

// EnumField builds enum metadata with value labels equal to stored values.
func EnumField(name, json, enumName, gorm string, values []string, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	field := Field(name, json, ENUM, "string", gorm, false, required, requestable, responseable, filterable, sortable)
	enumValues := make([]EnumValue, 0, len(values))
	for _, value := range values {
		enumValues = append(enumValues, EnumValue{Value: value, Label: value})
	}
	field.Enum = &EnumDefinition{Name: enumName, Values: enumValues}
	return field
}

// LongField builds int64 metadata with a non-negative validation rule.
func LongField(name, json, gorm string, requestable, responseable, filterable, sortable bool) FieldDefinition {
	field := Field(name, json, LONG, "int64", gorm, false, false, requestable, responseable, filterable, sortable)
	field.Validation = []ValidationRule{{Type: "min", Value: 0}}
	return field
}

// IntField builds int metadata with a non-negative validation rule.
func IntField(name, json, gorm string, requestable, responseable, filterable, sortable bool) FieldDefinition {
	field := Field(name, json, INTEGER, "int", gorm, false, false, requestable, responseable, filterable, sortable)
	field.Validation = []ValidationRule{{Type: "min", Value: 0}}
	return field
}

// IntegerField builds int metadata with explicit nullable and required
// semantics plus a configurable minimum validation.
func IntegerField(name, json, gorm string, nullable, required, requestable, responseable, filterable, sortable bool, min int) FieldDefinition {
	field := Field(name, json, INTEGER, "int", gorm, nullable, required, requestable, responseable, filterable, sortable)
	if nullable {
		field.GoType = "*int"
	}
	field.Validation = []ValidationRule{{Type: "min", Value: min}}
	return field
}

// FloatField builds float64 decimal metadata.
func FloatField(name, json, gorm string, requestable, responseable, filterable, sortable bool) FieldDefinition {
	return Field(name, json, DECIMAL, "float64", gorm, false, false, requestable, responseable, filterable, sortable)
}

// SignedDecimalField builds decimal metadata without non-negative validation.
func SignedDecimalField(name, json, gorm string, nullable, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	field := Field(name, json, DECIMAL, "float64", gorm, nullable, required, requestable, responseable, filterable, sortable)
	if nullable {
		field.GoType = "*float64"
	}
	return field
}

// ExactDecimalField builds arbitrary-precision decimal metadata backed by
// shopspring/decimal for money, rates, balances, tax, and exact quantities.
func ExactDecimalField(name, json, gorm string, nullable, required, requestable, responseable, filterable, sortable, nonNegative bool) FieldDefinition {
	field := Field(name, json, DECIMAL, "decimal.Decimal", gorm, nullable, required, requestable, responseable, filterable, sortable)
	if nullable {
		field.GoType = "*decimal.Decimal"
	}
	if nonNegative {
		field.Validation = []ValidationRule{{Type: "min", Value: 0}}
	}
	return field
}

// DecimalField builds decimal metadata with a non-negative validation rule.
func DecimalField(name, json, gorm string, nullable, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	field := SignedDecimalField(name, json, gorm, nullable, required, requestable, responseable, filterable, sortable)
	field.Validation = []ValidationRule{{Type: "min", Value: 0}}
	return field
}

// PercentField builds decimal percentage metadata constrained to [0, 1].
func PercentField(name, json, gorm string, nullable, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	field := DecimalField(name, json, gorm, nullable, required, requestable, responseable, filterable, sortable)
	field.Validation = []ValidationRule{{Type: "min", Value: 0}, {Type: "max", Value: 1}}
	return field
}

// BoolField builds boolean metadata.
func BoolField(name, json, gorm string, requestable, responseable, filterable bool) FieldDefinition {
	return Field(name, json, BOOLEAN, "bool", gorm, false, false, requestable, responseable, filterable, false)
}

// BooleanField builds boolean metadata with explicit sortable behavior.
func BooleanField(name, json, gorm string, requestable, responseable, filterable, sortable bool) FieldDefinition {
	return Field(name, json, BOOLEAN, "bool", gorm, false, false, requestable, responseable, filterable, sortable)
}

// NullableBooleanField builds a tri-state boolean for contextual overrides
// where nil means inherit the definition-level behavior.
func NullableBooleanField(name, json, gorm string, requestable, responseable, filterable bool) FieldDefinition {
	return Field(name, json, BOOLEAN, "*bool", gorm, true, false, requestable, responseable, filterable, false)
}

// JSONField builds JSON object metadata.
func JSONField(name, json, gorm string, requestable, responseable, filterable bool) FieldDefinition {
	return Field(name, json, JSON, "map[string]any", gorm, false, false, requestable, responseable, filterable, false)
}

// NullableJSONField builds an optional structured snapshot. It is intended for
// lifecycle output that does not exist until a governed transition completes.
func NullableJSONField(name, json, gorm string, requestable, responseable, filterable bool) FieldDefinition {
	return Field(name, json, JSON, "map[string]any", gorm, true, false, requestable, responseable, filterable, false)
}

// AccrualPolicyField builds the versioned structured policy field shared by
// leave-capable modules. Clients render this through the policy builder rather
// than exposing implementation JSON to administrators.
func AccrualPolicyField(name, json, gorm string, requestable, responseable bool) FieldDefinition {
	return WithPresentation(
		JSONField(name, json, gorm, requestable, responseable, false),
		FieldPresentationDefinition{Control: ControlAccrualPolicyBuilder},
	)
}

// StringListJSONField builds JSON array metadata whose API contract is []string.
func StringListJSONField(name, json, gorm string, requestable, responseable, filterable bool) FieldDefinition {
	return Field(name, json, JSON, "[]string", gorm, false, false, requestable, responseable, filterable, false)
}

// VectorField builds an internal fixed-dimension pgvector field with an HNSW index.
func VectorField(name, json string, dimensions int, distance string) FieldDefinition {
	field := Field(name, json, VECTOR, "*pgvector.Vector", fmt.Sprintf("type:vector(%d)", dimensions), true, false, false, false, false, false)
	field.Vector = &VectorDefinition{Dimensions: dimensions, Distance: distance, Index: "hnsw"}
	return field
}

// VariableVectorField builds a governed variable-dimension pgvector field.
func VariableVectorField(name, json string, allowedDimensions []int, distance string) FieldDefinition {
	field := Field(name, json, VECTOR, "*pgvector.Vector", "type:vector", true, false, false, false, false, false)
	field.Vector = &VectorDefinition{AllowedDimensions: append([]int(nil), allowedDimensions...), Distance: distance, Index: "hnsw_partial"}
	return field
}

// RefField builds UUID reference metadata using id as the value and label.
func RefField(name, json, resource, gorm string, requestable, responseable, filterable bool) FieldDefinition {
	field := Field(name, json, REFERENCE, "string", ensureGORMType(gorm, "uuid"), false, false, requestable, responseable, filterable, false)
	field.Reference = &ReferenceDefinition{Resource: resource, ValueField: "id", LabelField: "id"}
	return field
}

// ReferenceField builds reference metadata with explicit CRUD visibility and
// required semantics.
func ReferenceField(name, json, resource, label, gorm string, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	field := Field(name, json, REFERENCE, "string", ensureNullableUUIDDefault(ensureGORMType(gorm, "uuid"), required), !required, required, requestable, responseable, filterable, sortable)
	field.Reference = &ReferenceDefinition{Resource: resource, ValueField: "id", LabelField: label}
	return field
}

// StringReferenceField builds reference metadata for legacy or external
// resources whose authoritative primary key is an opaque string rather than a
// PostgreSQL UUID. New UUID-keyed resources should use ReferenceField.
func StringReferenceField(name, json, resource, label, gorm string, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	field := Field(name, json, STRING, "string", ensureNullableUUIDDefault(gorm, required), !required, required, requestable, responseable, filterable, sortable)
	field.Reference = &ReferenceDefinition{Resource: resource, ValueField: "id", LabelField: label}
	return field
}

// ScopedReferenceField builds a UUID reference whose database foreign key
// includes the owning scope column on both child and parent sides.
func ScopedReferenceField(name, json, resource, label, table, scopeColumn, gorm string, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	localColumn := strings.TrimSpace(json)
	scopeColumn = strings.TrimSpace(scopeColumn)
	gorm = strings.TrimSpace(gorm)
	if gorm != "" {
		gorm += ";"
	}
	gorm += "fk_columns:" + localColumn + "," + scopeColumn + ";fk:" + table + "(id," + scopeColumn + ");on_delete:restrict;on_update:restrict"
	return ReferenceField(name, json, resource, label, gorm, required, requestable, responseable, filterable, sortable)
}

// ScopedParentReferenceField builds a scope-safe reference whose target
// includes a parent identity. It is used by stable/version pairs and other
// child selections that must be bound to the exact owning parent.
func ScopedParentReferenceField(name, json, resource, label, table, scopeColumn, localParentColumn, targetParentColumn, gorm string, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	localColumn := strings.TrimSpace(json)
	gorm = strings.TrimSpace(gorm)
	if gorm != "" {
		gorm += ";"
	}
	gorm += "fk_columns:" + localColumn + "," + strings.TrimSpace(localParentColumn) + "," + strings.TrimSpace(scopeColumn) + ";fk:" + table + "(id," + strings.TrimSpace(targetParentColumn) + "," + strings.TrimSpace(scopeColumn) + ");on_delete:restrict;on_update:restrict"
	return ReferenceField(name, json, resource, label, gorm, required, requestable, responseable, filterable, sortable)
}

// WithScopeParentIdentity marks the parent column as the middle member of the
// canonical (id, parent_id, scope) identity used by parent-aware FKs.
func WithScopeParentIdentity(field FieldDefinition, indexName string) FieldDefinition {
	indexName = strings.TrimSpace(indexName)
	if indexName != "" {
		field.GORMOptions += ";uniqueIndex:" + indexName + ",priority:2"
	}
	return field
}

// WithReferenceLookup applies generated lookup UI behavior to a reference
// field while keeping ReferenceField as the canonical reference builder.
func WithReferenceLookup(field FieldDefinition, lookup ReferenceLookupDefinition) FieldDefinition {
	if field.Reference != nil {
		field.Reference.Lookup = &lookup
	}
	return field
}

// WithPresentation returns a field with declarative client presentation.
func WithPresentation(field FieldDefinition, presentation FieldPresentationDefinition) FieldDefinition {
	field.Presentation = &presentation
	return field
}

// WithRuleParameterSource attaches a permission-governed parameter catalog to
// a rule-builder field without replacing its existing presentation metadata.
func WithRuleParameterSource(field FieldDefinition, moduleKey, endpoint, permission string) FieldDefinition {
	if field.Presentation == nil {
		field.Presentation = &FieldPresentationDefinition{}
	}
	field.Presentation.RuleParameters = &RuleParameterSourceDefinition{
		ModuleKey:  strings.TrimSpace(moduleKey),
		Endpoint:   strings.TrimSpace(endpoint),
		Permission: strings.TrimSpace(permission),
	}
	return field
}

// WithSystemCatalog presents a field through a Base-owned immutable catalog.
func WithSystemCatalog(field FieldDefinition, control FieldControl, catalog string) FieldDefinition {
	return WithPresentation(field, FieldPresentationDefinition{
		Control: control,
		Options: &OptionSourceDefinition{Kind: OptionSourceSystemCatalog, Catalog: strings.TrimSpace(catalog)},
	})
}

// WithResourceOptions presents a field through a permission-governed resource
// catalog. Explicit resource options override any lookup inferred from the
// persistence reference, which is required for cross-module relationships.
func WithResourceOptions(field FieldDefinition, control FieldControl, source OptionSourceDefinition) FieldDefinition {
	source.Kind = OptionSourceResource
	source.ModuleKey = strings.TrimSpace(source.ModuleKey)
	source.Endpoint = strings.TrimSpace(source.Endpoint)
	source.Route = strings.TrimSpace(source.Route)
	source.ValueField = strings.TrimSpace(source.ValueField)
	source.LabelField = strings.TrimSpace(source.LabelField)
	source.Mode = strings.TrimSpace(source.Mode)
	source.Permission = strings.TrimSpace(source.Permission)
	source.SearchFields = append([]string(nil), source.SearchFields...)
	if source.Filters != nil {
		filters := make(map[string]any, len(source.Filters))
		for key, value := range source.Filters {
			filters[key] = value
		}
		source.Filters = filters
	}
	return WithPresentation(field, FieldPresentationDefinition{Control: control, Options: &source})
}

// WithRuleEligibility opts a field into governed filter and rule builders.
func WithRuleEligibility(field FieldDefinition, indexed bool, operators ...string) FieldDefinition {
	field.Rule = &RuleFieldDefinition{Eligible: true, Indexed: indexed, Operators: append([]string(nil), operators...)}
	return field
}

// WithEAV enables the Base-owned dynamic field envelope for a resource.
func WithEAV(resource ResourceDefinition, entityName string) ResourceDefinition {
	resource.EAV = &EAVDefinition{Enabled: true, EntityName: strings.TrimSpace(entityName), IdentityColumn: "entity_id", IncludeEntityType: true}
	return resource
}

// WithEntitySpecificEAV enables per-resource value tables whose parent key is
// named for the owning resource (for example employee_id) and therefore does
// not require a redundant entity_type discriminator.
func WithEntitySpecificEAV(resource ResourceDefinition, entityName, identityColumn string) ResourceDefinition {
	resource.EAV = &EAVDefinition{Enabled: true, EntityName: strings.TrimSpace(entityName), IdentityColumn: strings.TrimSpace(identityColumn), IncludeEntityType: false}
	return resource
}

// WithSubmissionCustomFields opts a custom-field-enabled resource into the
// optional questionnaire transaction tables. Definitions remain in Master
// Data; submissions, repeatable section instances, and values stay local.
func WithSubmissionCustomFields(resource ResourceDefinition) ResourceDefinition {
	if resource.EAV == nil {
		panic("submission custom fields require custom-field storage")
	}
	resource.EAV.EnableSubmissions = true
	return resource
}

// DateTimeField builds timestamp metadata with explicit nullable, filter,
// sort, and select behavior.
func DateTimeField(name, json, gorm string, nullable, requestable, responseable, filterable, sortable, selectable bool) FieldDefinition {
	field := Field(name, json, DATETIME, "time.Time", gorm, nullable, false, requestable, responseable, filterable, sortable)
	if nullable {
		field.GoType = "*time.Time"
	}
	field.Selectable = selectable
	return field
}

// DateField builds date-only metadata with explicit nullable and CRUD behavior.
func DateField(name, json, gorm string, nullable, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	field := Field(name, json, DATE, "time.Time", ensureGORMType(gorm, "date"), nullable, required, requestable, responseable, filterable, sortable)
	if nullable {
		field.GoType = "*time.Time"
	}
	return field
}

// TimeField builds time-of-day metadata backed by PostgreSQL TIME.
func TimeField(name, json, gorm string, nullable, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	field := Field(name, json, TIME, "string", ensureGORMType(gorm, "time"), nullable, required, requestable, responseable, filterable, sortable)
	if nullable {
		field.GoType = "*string"
	}
	return field
}

func ensureGORMType(gorm, typ string) string {
	for _, option := range strings.Split(gorm, ";") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(option)), "type:") {
			return gorm
		}
	}
	if strings.TrimSpace(gorm) == "" {
		return "type:" + typ
	}
	return "type:" + typ + ";" + gorm
}

func ensureNullableUUIDDefault(gorm string, required bool) string {
	if required {
		return gorm
	}
	for _, option := range strings.Split(gorm, ";") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(option)), "default:") {
			return gorm
		}
	}
	if strings.TrimSpace(gorm) == "" {
		return "default:null"
	}
	return gorm + ";default:null"
}

// AuditActorField builds internal audit actor metadata.
func AuditActorField(name, json string) FieldDefinition {
	return FieldDefinition{
		Name:        name,
		JSONName:    json,
		DBColumn:    json,
		DataType:    UUID,
		GoType:      "string",
		GORMOptions: "type:uuid;not null",
		Selectable:  false,
	}
}

// OwnerAuditActorField builds an internal audit actor field that can also be
// used by server-controlled ownership filters. It remains non-selectable and
// cannot be supplied by clients in create or update payloads.
func OwnerAuditActorField(name, json string) FieldDefinition {
	field := AuditActorField(name, json)
	field.Filterable = true
	return field
}

// SensitiveStringField builds a client-writable string field that is never
// emitted by response/select contracts.
func SensitiveStringField(name, json, gorm string, required bool) FieldDefinition {
	field := StringField(name, json, gorm, required, true, false, false, false)
	field.Sensitive = true
	return field
}

// InternalSensitiveStringField builds server-controlled secret, ciphertext,
// hash, or key-reference metadata. It is never accepted from generic CRUD
// requests and never emitted by response/select contracts. Governed commands
// may still persist it through repository APIs.
func InternalSensitiveStringField(name, json, gorm string) FieldDefinition {
	field := StringField(name, json, gorm, false, false, false, false, false)
	field.Sensitive = true
	return field
}

// SensitiveNullableStringField builds a client-writable sensitive string field
// that is nullable when not required and never emitted by response contracts.
func SensitiveNullableStringField(name, json, gorm string, required bool) FieldDefinition {
	field := NullableStringField(name, json, gorm, required, true, false, false, false)
	field.Sensitive = true
	return field
}

// AuditTimeField builds non-null audit timestamp metadata.
func AuditTimeField(name, json string, sortable bool) FieldDefinition {
	return FieldDefinition{
		Name:         name,
		JSONName:     json,
		DBColumn:     json,
		DataType:     DATETIME,
		GoType:       "time.Time",
		GORMOptions:  "not null",
		Responseable: true,
		Selectable:   true,
		Sortable:     sortable,
	}
}

// NullableTimeField builds nullable timestamp metadata.
func NullableTimeField(name, json string, requestable, responseable, sortable bool, gorm string) FieldDefinition {
	return Field(name, json, DATETIME, "*time.Time", gorm, true, false, requestable, responseable, false, sortable)
}

// Field builds generic metadata and derives create, update, patch, and select
// behavior from request and response visibility.
func Field(name, json string, dataType FieldType, goType, gorm string, nullable, required, requestable, responseable, filterable, sortable bool) FieldDefinition {
	return FieldDefinition{
		Name:         name,
		JSONName:     json,
		DBColumn:     json,
		DataType:     dataType,
		GoType:       goType,
		GORMOptions:  gorm,
		Nullable:     nullable,
		Required:     required,
		Requestable:  requestable,
		Creatable:    requestable,
		Updatable:    requestable,
		Patchable:    requestable,
		Responseable: responseable,
		Filterable:   filterable,
		Sortable:     sortable,
		Selectable:   responseable,
	}
}
