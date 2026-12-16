package basemetadata

import (
	"sort"
	"strings"

	"github.com/irovee/starter-base/auditcontract"
)

// ResourceDefinition is the canonical metadata document for a REST resource.
//
// It drives query validation, Swagger defaults, relation loading, DTO
// generation, migration generation, and the /metadata endpoint. Field and path
// permissions are intentionally explicit so public API behavior is not inferred
// from database schema alone.
//
// ARCHITECTURE-CONTRACT:
// ResourceDefinition is the source of truth for generated base composition.
// Business modules may add custom behavior around it, but must not duplicate
// filter, sort, include, projection, tenant, or soft-delete contracts by hand.
type ResourceDefinition struct {
	Name                    string                            `json:"name"`
	TableName               string                            `json:"tableName"`
	PrimaryKey              string                            `json:"primaryKey"`
	ReadOnly                bool                              `json:"readOnly,omitempty"`
	AppendOnly              bool                              `json:"appendOnly,omitempty"`
	Evidence                *EvidenceDefinition               `json:"evidence,omitempty"`
	AsyncOperation          *AsyncOperationDefinition         `json:"asyncOperation,omitempty"`
	CommandControlled       bool                              `json:"commandControlled,omitempty"`
	ExactCRUDPermissions    bool                              `json:"exactCrudPermissions,omitempty"`
	ExactCRUDReadPermission bool                              `json:"exactCrudReadPermission,omitempty"`
	DeleteDisabled          bool                              `json:"deleteDisabled,omitempty"`
	IndexPolicy             IndexPolicy                       `json:"indexPolicy,omitempty"`
	QueryWorkloads          []QueryWorkloadDefinition         `json:"queryWorkloads,omitempty"`
	Audit                   *auditcontract.Definition         `json:"audit,omitempty"`
	Fields                  map[string]FieldDefinition        `json:"fields"`
	Relationships           map[string]RelationshipDefinition `json:"relationships"`
	AllowedPaths            map[string]PathDefinition         `json:"allowedPaths"`
	Tenant                  *TenantDefinition                 `json:"tenant,omitempty"`
	SoftDelete              *SoftDeleteDefinition             `json:"softDelete,omitempty"`
	Pagination              *PaginationDefinition             `json:"pagination,omitempty"`
	EAV                     *EAVDefinition                    `json:"eav,omitempty"`
	Access                  *AccessDefinition                 `json:"access,omitempty"`
	API                     APIDefinition                     `json:"api"`
	Frontend                FrontendDefinition                `json:"frontend"`
}

type EvidenceDefinition struct {
	SourceEventField string    `json:"sourceEventField"`
	SourceEventType  FieldType `json:"sourceEventType"`
	ContentHashField string    `json:"contentHashField"`
	SupersedesField  string    `json:"supersedesField"`
}

type AsyncOperationDefinition struct {
	StatusField  string            `json:"statusField"`
	VersionField string            `json:"versionField"`
	StateMapping map[string]string `json:"stateMapping"`
}

// QueryWorkloadDefinition keeps a table's supported query shape and its
// required access path together. Generated catalogs and schema validation use
// this contract instead of inferring index requirements from sortable fields.
type QueryWorkloadDefinition struct {
	Name           string                   `json:"name" yaml:"name"`
	Purpose        string                   `json:"purpose" yaml:"purpose"`
	EqualityFields []string                 `json:"equalityFields,omitempty" yaml:"equality_fields,omitempty"`
	RangeFields    []string                 `json:"rangeFields,omitempty" yaml:"range_fields,omitempty"`
	Order          []SortDefinition         `json:"order,omitempty" yaml:"order,omitempty"`
	Predicate      string                   `json:"predicate,omitempty" yaml:"predicate,omitempty"`
	UsesPrimaryKey bool                     `json:"usesPrimaryKey,omitempty" yaml:"uses_primary_key,omitempty"`
	Index          *WorkloadIndexDefinition `json:"index,omitempty" yaml:"index,omitempty"`
}

// WorkloadIndexDefinition declares the one query-shaped index supporting a
// workload. Columns use resource field keys, not raw SQL fragments.
type WorkloadIndexDefinition struct {
	Name      string           `json:"name" yaml:"name"`
	Columns   []SortDefinition `json:"columns" yaml:"columns"`
	Predicate string           `json:"predicate,omitempty" yaml:"predicate,omitempty"`
	Unique    bool             `json:"unique,omitempty" yaml:"unique,omitempty"`
	Method    string           `json:"method,omitempty" yaml:"method,omitempty"`
}

// IndexPolicy controls generated non-unique indexes. The default policy keeps
// the legacy field-oriented behavior. Workload indexing keeps tenant, foreign
// key, unique, vector, and explicitly named indexes while allowing modules to
// define query-shaped composite indexes in authored schema projections.
type IndexPolicy string

const (
	IndexPolicyField    IndexPolicy = "field"
	IndexPolicyWorkload IndexPolicy = "workload"
)

// APIDefinition owns the stable HTTP collection path for a resource. The same
// path is projected into runtime CRUD registration, Swagger, and generated UI
// contracts; frontend navigation remains independently configurable.
type APIDefinition struct {
	CollectionPath string `json:"collectionPath,omitempty"`
}

// FrontendOwnership declares which layer owns the user-facing resource page.
// Generated frontend contracts are metadata only and never overwrite custom
// React components.
type FrontendOwnership string

const (
	FrontendStandard FrontendOwnership = "standard"
	FrontendCustom   FrontendOwnership = "custom"
	FrontendHidden   FrontendOwnership = "hidden"
)

// FrontendDefinition controls standard UI projection and navigation. Canonical
// resources default to standard ownership when Ownership is omitted. Custom
// ownership reserves the resource for an authored page; hidden resources are
// intentionally excluded from user-facing catalogs.
type FrontendDefinition struct {
	Ownership          FrontendOwnership           `json:"ownership"`
	Visible            bool                        `json:"visible"`
	Group              string                      `json:"group,omitempty"`
	Order              int                         `json:"order,omitempty"`
	Title              string                      `json:"title,omitempty"`
	Route              string                      `json:"route,omitempty"`
	Endpoint           string                      `json:"endpoint,omitempty"`
	PermissionResource string                      `json:"permissionResource,omitempty"`
	Settings           *FrontendSettingsDefinition `json:"settings,omitempty"`
}

// FrontendSettingsDefinition opts a resource into the module settings catalog.
// Settings placement is explicit so operational resources are never inferred
// as configuration from their names or routes.
type FrontendSettingsDefinition struct {
	Category    string   `json:"category,omitempty"`
	Description string   `json:"description,omitempty"`
	Order       int      `json:"order,omitempty"`
	Keywords    []string `json:"keywords,omitempty"`
}

// FieldDefinition describes one API field and its persistence/query behavior.
//
// Security:
//   - Requestable, responseable, creatable, updatable, patchable, filterable,
//     sortable, and selectable flags are allowlists.
//   - Sensitive fields must not be emitted through selectable path helpers or
//     generated response contracts.
type FieldDefinition struct {
	Name         string                       `json:"name"`
	JSONName     string                       `json:"jsonName"`
	DBColumn     string                       `json:"dbColumn"`
	DataType     FieldType                    `json:"dataType"`
	GoType       string                       `json:"goType,omitempty"`
	GORMOptions  string                       `json:"gormOptions,omitempty"`
	Nullable     bool                         `json:"nullable"`
	Requestable  bool                         `json:"requestable"`
	Responseable bool                         `json:"responseable"`
	Creatable    bool                         `json:"creatable"`
	Updatable    bool                         `json:"updatable"`
	Patchable    bool                         `json:"patchable"`
	Filterable   bool                         `json:"filterable"`
	Sortable     bool                         `json:"sortable"`
	Selectable   bool                         `json:"selectable"`
	Required     bool                         `json:"required"`
	Default      bool                         `json:"default"`
	Sensitive    bool                         `json:"sensitive"`
	Enum         *EnumDefinition              `json:"enum,omitempty"`
	Reference    *ReferenceDefinition         `json:"reference,omitempty"`
	Vector       *VectorDefinition            `json:"vector,omitempty"`
	Presentation *FieldPresentationDefinition `json:"presentation,omitempty"`
	Rule         *RuleFieldDefinition         `json:"rule,omitempty"`
	Validation   []ValidationRule             `json:"validation,omitempty"`
}

// FieldControl identifies reusable client behavior without coupling metadata
// to a particular frontend framework.
type FieldControl string

const (
	ControlText                 FieldControl = "text"
	ControlTextarea             FieldControl = "textarea"
	ControlSelect               FieldControl = "select"
	ControlAutocomplete         FieldControl = "autocomplete"
	ControlMultiSelect          FieldControl = "multi_select"
	ControlTimeOfDay            FieldControl = "time_of_day"
	ControlHolidayEditor        FieldControl = "holiday_editor"
	ControlRuleBuilder          FieldControl = "rule_builder"
	ControlAccrualPolicyBuilder FieldControl = "accrual_policy_builder"
)

type OptionSourceKind string

const (
	OptionSourceStatic        OptionSourceKind = "static"
	OptionSourceSystemCatalog OptionSourceKind = "system_catalog"
	OptionSourceResource      OptionSourceKind = "resource"
)

type FieldPresentationDefinition struct {
	Control        FieldControl                   `json:"control,omitempty"`
	Options        *OptionSourceDefinition        `json:"options,omitempty"`
	VisibleWhen    *FieldVisibilityDefinition     `json:"visibleWhen,omitempty"`
	RuleParameters *RuleParameterSourceDefinition `json:"ruleParameters,omitempty"`
}

// RuleParameterSourceDefinition identifies a permission-governed API that
// publishes fields available to a rule builder.
type RuleParameterSourceDefinition struct {
	ModuleKey  string `json:"moduleKey"`
	Endpoint   string `json:"endpoint"`
	Permission string `json:"permission"`
}

type FieldVisibilityDefinition struct {
	Field  string `json:"field"`
	Equals any    `json:"equals"`
}

type OptionSourceDefinition struct {
	Kind                OptionSourceKind `json:"kind"`
	Catalog             string           `json:"catalog,omitempty"`
	ModuleKey           string           `json:"moduleKey,omitempty"`
	Endpoint            string           `json:"endpoint,omitempty"`
	Route               string           `json:"route,omitempty"`
	ValueField          string           `json:"valueField,omitempty"`
	LabelField          string           `json:"labelField,omitempty"`
	SearchFields        []string         `json:"searchFields,omitempty"`
	Mode                string           `json:"mode,omitempty"`
	SelectThreshold     int              `json:"selectThreshold,omitempty"`
	QuickCreateDisabled bool             `json:"quickCreateDisabled,omitempty"`
	Permission          string           `json:"permission,omitempty"`
	Filters             map[string]any   `json:"filters,omitempty"`
}

// RuleFieldDefinition explicitly opts a persisted field into governed rule
// and advanced-filter builders.
type RuleFieldDefinition struct {
	Eligible  bool     `json:"eligible"`
	Indexed   bool     `json:"indexed"`
	Operators []string `json:"operators,omitempty"`
}

// FieldType is the normalized data type vocabulary used by metadata,
// migrations, and generated DTO bindings.
type FieldType string

const (
	// STRING maps to textual API and database values.
	STRING FieldType = "STRING"
	// UUID maps to RFC 4122 identifiers stored as PostgreSQL uuid values.
	UUID FieldType = "UUID"
	// INTEGER maps to int-sized numeric values.
	INTEGER FieldType = "INTEGER"
	// LONG maps to int64-sized numeric values.
	LONG FieldType = "LONG"
	// DECIMAL maps to arbitrary precision database numerics.
	DECIMAL FieldType = "DECIMAL"
	// BOOLEAN maps to bool values.
	BOOLEAN FieldType = "BOOLEAN"
	// DATE maps to date-only values.
	DATE FieldType = "DATE"
	// TIME maps to time-of-day values without a date or timezone.
	TIME FieldType = "TIME"
	// DATETIME maps to timestamp values.
	DATETIME FieldType = "DATETIME"
	// ENUM maps to string values constrained by EnumDefinition.
	ENUM FieldType = "ENUM"
	// REFERENCE maps to internal UUID references.
	REFERENCE FieldType = "REFERENCE"
	// JSON maps to structured JSON values.
	JSON FieldType = "JSON"
	// VECTOR maps to a fixed-dimension PostgreSQL pgvector value.
	VECTOR FieldType = "VECTOR"
)

type VectorDefinition struct {
	Dimensions        int    `json:"dimensions"`
	AllowedDimensions []int  `json:"allowedDimensions,omitempty"`
	Distance          string `json:"distance"`
	Index             string `json:"index"`
}

// DefaultGORMType returns the default SQL column type for a metadata field type.
func DefaultGORMType(t FieldType) string {
	switch t {
	case UUID, REFERENCE:
		return "uuid"
	case STRING:
		return "text"
	case INTEGER:
		return "integer"
	case LONG:
		return "bigint"
	case DECIMAL:
		return "numeric"
	case BOOLEAN:
		return "boolean"
	case DATE:
		return "date"
	case TIME:
		return "time"
	case DATETIME:
		return "timestamp"
	case ENUM:
		return "text"
	case JSON:
		return "jsonb"
	case VECTOR:
		return "vector"
	default:
		return "text"
	}
}

// DefaultGoType returns the default Go type emitted by generators.
func DefaultGoType(t FieldType, nullable bool) string {
	base := "string"
	switch t {
	case STRING, ENUM:
		base = "string"
	case UUID, REFERENCE:
		base = "uuid.UUID"
	case INTEGER:
		base = "int"
	case LONG:
		base = "int64"
	case DECIMAL:
		base = "float64"
	case BOOLEAN:
		base = "bool"
	case DATE, DATETIME:
		base = "time.Time"
	case TIME:
		base = "string"
	case JSON:
		base = "map[string]any"
	case VECTOR:
		base = "pgvector.Vector"
	}
	if nullable && base != "" && !strings.HasPrefix(base, "*") {
		return "*" + base
	}
	return base
}

// EnumDefinition describes the allowed values for an enum field.
type EnumDefinition struct {
	Name   string      `json:"name"`
	Values []EnumValue `json:"values"`
}

// EnumValue is one allowed enum value and its display label.
type EnumValue struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// RelationshipDefinition describes an allowed relationship path for includes,
// nested select fields, and relation filters.
type RelationshipDefinition struct {
	Name           string       `json:"name"`
	FieldName      string       `json:"fieldName,omitempty"`
	TargetResource string       `json:"targetResource"`
	TargetPackage  string       `json:"targetPackage,omitempty"`
	ResponseMapper string       `json:"responseMapper,omitempty"`
	Collection     bool         `json:"collection,omitempty"`
	RelationType   RelationType `json:"relationType"`
	JoinType       JoinType     `json:"joinType"`
	JoinConfig     JoinConfig   `json:"joinConfig"`
	Selectable     bool         `json:"selectable"`
	Filterable     bool         `json:"filterable"`
	Sortable       bool         `json:"sortable"`
}

// RelationType classifies relationship cardinality.
type RelationType string

const (
	// ONE_TO_ONE describes a single related row on both sides.
	ONE_TO_ONE RelationType = "ONE_TO_ONE"
	// MANY_TO_ONE describes many source rows pointing at one target row.
	MANY_TO_ONE RelationType = "MANY_TO_ONE"
	// ONE_TO_MANY describes one source row owning many target rows.
	ONE_TO_MANY RelationType = "ONE_TO_MANY"
	// MANY_TO_MANY describes relationships through a join table.
	MANY_TO_MANY RelationType = "MANY_TO_MANY"
)

// JoinType identifies the SQL join style used for relation metadata.
type JoinType string

const (
	// INNER represents an inner join.
	INNER JoinType = "INNER"
	// LEFT represents a left join.
	LEFT JoinType = "LEFT"
)

// JoinConfig describes the columns and optional join table used to connect two
// resource tables.
type JoinConfig struct {
	SourceColumn          string `json:"sourceColumn"`
	TargetColumn          string `json:"targetColumn"`
	JoinTable             string `json:"joinTable,omitempty"`
	JoinTableSourceColumn string `json:"joinTableSourceColumn,omitempty"`
	JoinTableTargetColumn string `json:"joinTableTargetColumn,omitempty"`
}

// PathDefinition controls which nested relation paths are visible to public
// select, filter, and sort APIs.
type PathDefinition struct {
	Path       string `json:"path"`
	Selectable bool   `json:"selectable"`
	Filterable bool   `json:"filterable"`
	Sortable   bool   `json:"sortable"`
}

// FilterDefinition is a metadata-level filter representation used by clients
// and tooling.
type FilterDefinition struct {
	Field    string         `json:"field"`
	Operator FilterOperator `json:"operator"`
	Value    any            `json:"value"`
}

// FilterOperator is the metadata vocabulary for filter operators.
type FilterOperator string

const (
	// EQ represents equality.
	EQ FilterOperator = "EQ"
	// NE represents inequality.
	NE FilterOperator = "NE"
	// GT represents greater-than.
	GT FilterOperator = "GT"
	// GTE represents greater-than-or-equal.
	GTE FilterOperator = "GTE"
	// LT represents less-than.
	LT FilterOperator = "LT"
	// LTE represents less-than-or-equal.
	LTE FilterOperator = "LTE"
	// LIKE represents pattern matching.
	LIKE FilterOperator = "LIKE"
	// IN represents membership in a list.
	IN FilterOperator = "IN"
	// IS_NULL represents null checks.
	IS_NULL FilterOperator = "IS_NULL"
)

// SortDefinition describes one metadata-level sort instruction.
type SortDefinition struct {
	Field     string        `json:"field" yaml:"field"`
	Direction SortDirection `json:"direction" yaml:"direction"`
}

// SortDirection identifies ascending or descending order.
type SortDirection string

const (
	// ASC sorts from low to high.
	ASC SortDirection = "ASC"
	// DESC sorts from high to low.
	DESC SortDirection = "DESC"
)

// ValidationRule describes an additional validation constraint for generated
// request DTOs and metadata consumers.
type ValidationRule struct {
	Type  string `json:"type"`
	Value any    `json:"value,omitempty"`
}

// ReferenceDefinition describes a foreign resource used for lookup/display
// behavior in clients.
type ReferenceDefinition struct {
	Resource   string                     `json:"resource"`
	ValueField string                     `json:"valueField"`
	LabelField string                     `json:"labelField"`
	Lookup     *ReferenceLookupDefinition `json:"lookup,omitempty"`
}

// ReferenceLookupDefinition controls how generated clients select a referenced
// record. Empty values use the standard same-module resource contract.
type ReferenceLookupDefinition struct {
	Mode                string   `json:"mode,omitempty"`
	SelectThreshold     int      `json:"selectThreshold,omitempty"`
	ModuleKey           string   `json:"moduleKey,omitempty"`
	Endpoint            string   `json:"endpoint,omitempty"`
	Route               string   `json:"route,omitempty"`
	SearchFields        []string `json:"searchFields,omitempty"`
	QuickCreateDisabled bool     `json:"quickCreateDisabled,omitempty"`
}

// ProjectionRequest is the public shape for metadata-driven field projection.
type ProjectionRequest struct {
	Fields []string `json:"fields"`
}

// TenantDefinition configures tenant scoping for repository and HTTP layers.
type TenantDefinition struct {
	Enabled     bool   `json:"enabled"`
	Column      string `json:"column"`
	Required    bool   `json:"required"`
	AllowGlobal bool   `json:"allowGlobal,omitempty"`
	Header      string `json:"header"`
	FieldName   string `json:"fieldName,omitempty"`
}

// SoftDeleteDefinition configures soft-delete filtering for repository and HTTP
// query parsing.
type SoftDeleteDefinition struct {
	Enabled      bool   `json:"enabled"`
	Column       string `json:"column"`
	Mode         string `json:"mode"`
	IncludeParam string `json:"includeParam"`
}

// PaginationDefinition configures the public pagination mode for a resource.
type PaginationDefinition struct {
	Mode       string `json:"mode"`
	CursorCol  string `json:"cursorCol"`
	CursorDesc bool   `json:"cursorDesc"`
}

// EAVDefinition enables generated entity-attribute-value storage for a resource.
type EAVDefinition struct {
	Enabled           bool   `json:"enabled"`
	EntityName        string `json:"entityName"`
	IdentityColumn    string `json:"identityColumn,omitempty"`
	IdentifierSQLType string `json:"identifierSqlType,omitempty"`
	ActorSQLType      string `json:"actorSqlType,omitempty"`
	IncludeEntityType bool   `json:"includeEntityType"`
	EnableSubmissions bool   `json:"enableSubmissions,omitempty"`
}

// AccessDefinition declares row visibility below the mandatory tenant
// boundary. Repositories combine it with authenticated effective access.
type AccessDefinition struct {
	Scope        ScopeDefinition   `json:"scope"`
	Owner        *OwnerDefinition  `json:"owner,omitempty"`
	Sharing      SharingDefinition `json:"sharing"`
	Sensitivity  AccessSensitivity `json:"sensitivity"`
	Restrictions []string          `json:"restrictions,omitempty"`
}

type ScopeMode string

const (
	ScopeTenant      ScopeMode = "tenant"
	ScopeFixed       ScopeMode = "fixed"
	ScopePolymorphic ScopeMode = "polymorphic"
	ScopeInherited   ScopeMode = "inherited"
	ScopeDerived     ScopeMode = "derived"
)

type ScopeDefinition struct {
	Mode           ScopeMode `json:"mode"`
	Type           string    `json:"type,omitempty"`
	TypeField      string    `json:"typeField,omitempty"`
	IDField        string    `json:"idField,omitempty"`
	ParentResource string    `json:"parentResource,omitempty"`
	ParentField    string    `json:"parentField,omitempty"`
	Resolver       string    `json:"resolver,omitempty"`
}

type OwnerDefinition struct {
	Type      string `json:"type,omitempty"`
	TypeField string `json:"typeField,omitempty"`
	IDField   string `json:"idField"`
}

type SharingDefinition struct {
	Enabled     bool     `json:"enabled"`
	PolicyField string   `json:"policyField,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
}

type AccessSensitivity string

const (
	AccessStandard   AccessSensitivity = "standard"
	AccessFinancial  AccessSensitivity = "financial"
	AccessRestricted AccessSensitivity = "restricted"
)

// ResourceMetadataResponse is the stable response returned by metadata
// endpoints.
type ResourceMetadataResponse struct {
	Resource      string                   `json:"resource"`
	TableName     string                   `json:"tableName"`
	PrimaryKey    string                   `json:"primaryKey"`
	API           APIDefinition            `json:"api"`
	Fields        []FieldDefinition        `json:"fields"`
	Relationships []RelationshipDefinition `json:"relationships"`
	AllowedPaths  []PathDefinition         `json:"allowedPaths"`
	Enums         []EnumDefinition         `json:"enums"`
	QueryLimits   *QueryLimitsDefinition   `json:"queryLimits,omitempty"`
	EAV           *EAVDefinition           `json:"eav,omitempty"`
	Access        *AccessDefinition        `json:"access,omitempty"`
}

type QueryLimitsDefinition struct {
	MaxLimit            int `json:"maxLimit,omitempty"`
	MaxOffset           int `json:"maxOffset,omitempty"`
	MaxIncludeDepth     int `json:"maxIncludeDepth,omitempty"`
	MaxIncludeCount     int `json:"maxIncludeCount,omitempty"`
	MaxSelectFields     int `json:"maxSelectFields,omitempty"`
	MaxSortFields       int `json:"maxSortFields,omitempty"`
	MaxFilterConditions int `json:"maxFilterConditions,omitempty"`
	MaxFilterDepth      int `json:"maxFilterDepth,omitempty"`
	MaxInValues         int `json:"maxInValues,omitempty"`
	MaxCost             int `json:"maxCost,omitempty"`
}

// Field returns a field definition by public field name.
func (r ResourceDefinition) Field(name string) (FieldDefinition, bool) {
	f, ok := r.Fields[name]
	return f, ok
}

// Relationship returns a relationship definition by public relation alias.
func (r ResourceDefinition) Relationship(name string) (RelationshipDefinition, bool) {
	rel, ok := r.Relationships[name]
	return rel, ok
}

func (r ResourceDefinition) AllowedPath(path string) (PathDefinition, bool) {
	def, ok := r.AllowedPaths[path]
	return def, ok
}

func (r ResourceDefinition) Enums() []EnumDefinition {
	if len(r.Fields) == 0 {
		return nil
	}
	seen := map[string]EnumDefinition{}
	for _, field := range r.Fields {
		if field.Enum == nil || field.Enum.Name == "" {
			continue
		}
		seen[field.Enum.Name] = *field.Enum
	}
	out := make([]EnumDefinition, 0, len(seen))
	for _, enum := range seen {
		out = append(out, enum)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

func (r ResourceDefinition) MetadataResponse() ResourceMetadataResponse {
	return r.MetadataResponseWithQueryLimits(nil)
}

func (r ResourceDefinition) MetadataResponseWithQueryLimits(limits *QueryLimitsDefinition) ResourceMetadataResponse {
	fields := make([]FieldDefinition, 0, len(r.Fields))
	for _, field := range r.Fields {
		fields = append(fields, field)
	}
	sort.Slice(fields, func(i, j int) bool {
		return fields[i].JSONName < fields[j].JSONName
	})
	rels := make([]RelationshipDefinition, 0, len(r.Relationships))
	for _, rel := range r.Relationships {
		rels = append(rels, rel)
	}
	sort.Slice(rels, func(i, j int) bool {
		return rels[i].Name < rels[j].Name
	})
	paths := make([]PathDefinition, 0, len(r.AllowedPaths))
	for _, path := range r.AllowedPaths {
		paths = append(paths, path)
	}
	sort.Slice(paths, func(i, j int) bool {
		return paths[i].Path < paths[j].Path
	})
	return ResourceMetadataResponse{
		Resource:      r.Name,
		TableName:     r.TableName,
		PrimaryKey:    r.PrimaryKey,
		API:           APIDefinition{CollectionPath: ResourceAPICollectionPath(r)},
		Fields:        fields,
		Relationships: rels,
		AllowedPaths:  paths,
		Enums:         r.Enums(),
		QueryLimits:   limits,
		EAV:           r.EAV,
		Access:        r.Access,
	}
}
