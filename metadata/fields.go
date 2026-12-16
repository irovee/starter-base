package metadata

// StringField builds a required text column.
func StringField(name, json, dbColumn string, opts ...string) FieldDefinition {
	f := FieldDefinition{Name: name, JSONName: json, DBColumn: db(dbColumn, json), DataType: String, GoType: "string", Required: true, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
	for _, o := range opts {
		if o == "unique" {
			f.Unique = true
		}
	}
	return f
}

// NullableStringField builds an optional text column.
func NullableStringField(name, json string) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: String, GoType: "string", Nullable: true, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// NullableTimeField builds an optional timestamp column (soft-delete
// markers, verification timestamps). Scannable as *time.Time.
func NullableTimeField(name, json string) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: Datetime, GoType: "*time.Time", Nullable: true, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// IntField builds an integer column with the given default ("0"/"").
// Go type is int; use for counters and small integral states.
func IntField(name, json, def string) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: Long, GoType: "int", Requestable: true, Responseable: true, Creatable: true, Updatable: true, Default: def}
}

// TimeField builds a required timestamp column.
func TimeField(name, json string) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: Datetime, GoType: "time.Time", Required: true, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// BigIntField builds a 64-bit integer column.
func BigIntField(name, json string, nullable bool) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: BigInt, GoType: "int64", Nullable: nullable, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// BoolField builds a boolean column with the given default ("true"/"false"/"").
func BoolField(name, json, def string) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: Boolean, GoType: "bool", Requestable: true, Responseable: true, Creatable: true, Updatable: true, Default: def}
}

// EnumField builds a constrained string column.
func EnumField(name, json string, values []string) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: Enum, GoType: "string", Required: true, Requestable: true, Responseable: true, Creatable: true, Updatable: true, EnumValues: values}
}

// UUIDField builds a uuid column (logical reference, no FK).
func UUIDField(name, json string, nullable bool) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: UUID, GoType: "string", Nullable: nullable, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// LegacyTenantField declares a carried-over legacy tenant_id column.
// Grandfathered, never precedent: it exists so migrated tables keep
// their tenant scoping through the move, and the EE overlay skips ADD
// COLUMN for tables that declare it (see OverlaySpec.TenantPresent).
// Only the exact column "tenant_id", only UUID-typed; every other
// scoping name stays banned, and new tenant scoping belongs to the EE
// tier, never to authored OSS fields.
func LegacyTenantField(nullable bool) FieldDefinition {
	return FieldDefinition{Name: "TenantID", JSONName: "tenant_id", DBColumn: "tenant_id", DataType: UUID, GoType: "string", Nullable: nullable, Requestable: true, Responseable: true, Creatable: true, Updatable: true, LegacyTenant: true}
}

// JSONField builds a jsonb column.
func JSONField(name, json string) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: JSON, GoType: "map[string]any", Nullable: true, Requestable: true, Responseable: true, Creatable: true}
}

// TextField builds a long text column.
func TextField(name, json string) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: Text, GoType: "string", Nullable: true, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// NumericField builds an exact numeric/decimal column (money, rates).
// Go type is string: reads render col::text, writes cast $n::numeric,
// so values cross with zero precision loss. Nullable numerics read ""
// for NULL and write NULLIF($n,”)::numeric on create.
func NumericField(name, json string, nullable bool) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: Numeric, GoType: "string", Nullable: nullable, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// FloatField builds a double-precision column. Go type is float64;
// nullable floats COALESCE to 0 on read (uniform with nullable ints).
func FloatField(name, json string, nullable bool) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: Float, GoType: "float64", Nullable: nullable, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// NullableIntField builds an optional integer column. Go type is int;
// NULL reads as 0 (uniform with the other nullable scalars).
func NullableIntField(name, json string) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: Long, GoType: "int", Nullable: true, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// NullableBigIntField builds an optional 64-bit integer column.
func NullableBigIntField(name, json string) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: BigInt, GoType: "int64", Nullable: true, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// BytesField builds a bytea column. Go type is []byte; a nil slice
// holds NULL, so no COALESCE is emitted (unlike nullable scalars).
// API JSON encodes values base64 (standard for opaque blobs).
func BytesField(name, json string, nullable bool) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: Bytes, GoType: "[]byte", Nullable: nullable, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// VectorField builds a pgvector column. Go type is string holding
// the text form; reads cast col::text (nullable COALESCE to ”).
// The vector extension must exist wherever the table lives.
func VectorField(name, json string, nullable bool) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: Vector, GoType: "string", Nullable: nullable, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// NullableBoolField builds an optional boolean column. NULL reads as
// false (uniform with the other nullable scalars).
func NullableBoolField(name, json string) FieldDefinition {
	return FieldDefinition{Name: name, JSONName: json, DBColumn: json, DataType: Boolean, GoType: "bool", Nullable: true, Requestable: true, Responseable: true, Creatable: true, Updatable: true}
}

// WithUnique marks a single-column field UNIQUE. The StringField
// builder takes a "unique" opt; every other scalar builder composes
// with this wrapper instead (translator-emitted defs use it for
// carried-over single-column uniques on uuid/int/bool columns).
func WithUnique(f FieldDefinition) FieldDefinition {
	f.Unique = true
	return f
}

// LegacyCarried marks a carried-over legacy descriptor/reference column
// whose name contains a tenant/partner substring (tenant_slug,
// partner_ref, tenant_resolution...). Exact scope names are rejected:
// partner_id fails closed unconditionally, tenant_id must use
// LegacyTenantField. Rationale lives in the module translation report.
func LegacyCarried(f FieldDefinition) FieldDefinition {
	f.LegacyCarry = true
	return f
}

func db(explicit, fallback string) string {
	if explicit != "" {
		return explicit
	}
	return fallback
}
