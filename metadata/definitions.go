// Package metadata is the OSS resource-definition shape. It mirrors the
// field model modules already author (ResourceDefinition with Fields),
// minus everything tenant: no tenant builders, no tenant helpers, no
// tenant auto-detection, no tenant validation branches. A resource
// definition that mentions tenancy does not compile against this
// package — there is simply no symbol for it.
package metadata

// FieldType is the closed set of OSS column types.
type FieldType string

const (
	String   FieldType = "STRING"
	UUID     FieldType = "UUID"
	Long     FieldType = "LONG"
	BigInt   FieldType = "BIGINT"
	Boolean  FieldType = "BOOLEAN"
	Datetime FieldType = "DATETIME"
	Text     FieldType = "TEXT"
	JSON     FieldType = "JSON"
	Enum     FieldType = "ENUM"
	// Numeric maps PostgreSQL numeric/decimal: exact, arbitrary
	// precision (money, rates). Go type is string; SQL renders
	// col::text on read and $n::numeric on write so values cross
	// the boundary with zero precision loss (float64 would round).
	Numeric FieldType = "NUMERIC"
	// Float maps PostgreSQL double precision: Go float64.
	Float FieldType = "FLOAT"
	// Bytes maps PostgreSQL bytea: Go []byte (nil slice holds NULL).
	// Used for opaque binary payloads (e.g. ciphertext blobs).
	Bytes FieldType = "BYTES"
	// Vector maps pgvector vector/halfvec: Go string carrying the
	// text form ("[1,2,3]"). Reads cast col::text; numeric ops belong
	// in application code, not the pilot store. Requires the vector
	// extension wherever the table lives.
	Vector FieldType = "VECTOR"
)

// FieldDefinition describes one business column. No scoping fields
// exist: any tenant- or partner-named field fails validation.
type FieldDefinition struct {
	Name         string
	JSONName     string
	DBColumn     string
	DataType     FieldType
	GoType       string
	Nullable     bool
	Requestable  bool
	Responseable bool
	Creatable    bool
	Updatable    bool
	Patchable    bool
	Filterable   bool
	Sortable     bool
	Required     bool
	Default      string
	Sensitive    bool
	EnumValues   []string
	// Unique marks a column with a single-column UNIQUE constraint.
	// The OSS emitter generates uq_<table>_<column>. The EE overlay
	// generator rescopes it per the module EE spec (tenant first,
	// then partner). Only single-column uniqueness lives here;
	// composite uniqueness is declared at the resource level when
	// needed (not yet implemented — add on first use, not before).
	Unique bool
	// LegacyTenant marks a carried-over legacy tenant_id column.
	// Migrated tables that already have tenant_id keep it: the EE
	// overlay skips ADD COLUMN for thema (see OverlaySpec.TenantPresent)
	// and only adds indexes/rescopes. Only the exact column name
	// "tenant_id" may carry this flag; every partner-named variant
	// stays banned unconditionally, and new tenant scoping still
	// belongs to the EE tier, never to authored OSS fields.
	LegacyTenant bool
	// LegacyCarry marks a carried-over legacy column whose name contains
	// a tenant/partner substring but is NOT a scope discriminator
	// (descriptors like tenant_slug, references like partner_ref,
	// behavior enums like tenant_resolution). The OSS substring ban is
	// bypassed for the exact legacy name only; the generated code never
	// branches on these columns (scoping stays EE-owned). Exact
	// partner_id can never carry this flag (fail closed, no exception
	// path); exact tenant_id must use LegacyTenantField instead.
	LegacyCarry bool
}

// ResourceDefinition is the authored source of truth for one table.
// Name is PascalCase, TableName is schema-unqualified (the generator
// qualifies with the module schema).
type ResourceDefinition struct {
	Name      string
	TableName string
	Fields    map[string]FieldDefinition
	// UniqueTogether declares composite uniqueness over 2+ columns.
	// Columns are sorted alphabetically at generation time, so author
	// order never affects output bytes. The emitter generates
	// uq_<table>_<c1>_<c2>... UNIQUE (<c1>, <c2>, ...). The EE tenant
	// tier prepends tenant_id, the partner tier prepends partner_id
	// after it (tenant-first ordering, always).
	UniqueTogether [][]string
}
