package main

import "go/ast"

type fieldInfo struct {
	Name           string
	Column         string
	API            string
	DataType       string
	GoType         string
	Nullable       bool
	NullableSet    bool
	EnumValues     []string
	BindingRules   string
	Required       bool
	RequiredSet    bool
	Search         bool
	Root           bool
	Patch          bool
	InputCreate    bool
	InputUpdate    bool
	Sensitive      bool
	Resp           bool
	RespSet        bool
	MapFunc        string
	TypeExpr       ast.Expr
	Relation       bool
	GormType       string
	GormSize       string
	GormNotNull    bool
	GormPrimaryKey bool
	GormDefault    string
	Checks         []checkConstraint
	Index          bool
	IndexName      string
	IndexPriority  int
	IndexSpecs     []indexSpec
	UniqueIndex    string
	UniquePriority int
	UniqueSpecs    []indexSpec
	Unique         bool
	FKTable        string
	FKColumn       string
	FKColumns      []string
	FKRefColumns   []string
	FKOnDelete     string
	FKOnUpdate     string
	Vector         *metadataVectorDefinition
}

type indexSpec struct {
	Scope     string
	Name      string
	Priority  int
	Where     string
	Direction string
}

type relationInfo struct {
	FieldName       string
	Alias           string
	Kind            string
	JoinTable       string
	JoinAlias       string
	JoinParent      string
	JoinRemote      string
	Distinct        string
	SelectAll       bool
	SelectColumns   []string
	Filter          string
	PkgName         string
	TypeName        string
	IsSlice         bool
	ExcludeProfiles []string
}

type paginationInfo struct {
	Mode       string
	CursorCol  string
	CursorDesc bool
}

type tenantInfo struct {
	Enabled     bool
	Column      string
	Required    bool
	AllowGlobal bool
	Header      string
	FieldName   string
}

type softDeleteInfo struct {
	Enabled      bool
	Column       string
	Mode         string
	IncludeParam string
}

type eavInfo struct {
	Enabled           bool
	EntityName        string
	IdentityColumn    string
	IdentifierSQLType string
	ActorSQLType      string
	IncludeEntityType bool
	EnableSubmissions bool
}

type fieldLoadResult struct {
	PackageName                 string
	TableName                   string
	Fields                      []fieldInfo
	Relations                   []relationInfo
	Pagination                  paginationInfo
	Tenant                      tenantInfo
	SoftDelete                  softDeleteInfo
	EAV                         eavInfo
	HasManualResourceDefinition bool
	HasTableNameConst           bool
}

type resourceDefinitionInput struct {
	PackageName string
	ModulePath  string
	Resource    metadataResourceDefinition
}

type metadataResourceDefinition struct {
	Name           string                                    `json:"name"`
	TableName      string                                    `json:"tableName"`
	PrimaryKey     string                                    `json:"primaryKey"`
	AppendOnly     bool                                      `json:"appendOnly"`
	IndexPolicy    string                                    `json:"indexPolicy"`
	QueryWorkloads []metadataQueryWorkloadDefinition         `json:"queryWorkloads"`
	Fields         map[string]metadataFieldDefinition        `json:"fields"`
	Relationships  map[string]metadataRelationshipDefinition `json:"relationships"`
	AllowedPaths   map[string]metadataPathDefinition         `json:"allowedPaths"`
	Tenant         *metadataTenantDefinition                 `json:"tenant"`
	SoftDelete     *metadataSoftDeleteDefinition             `json:"softDelete"`
	Pagination     *metadataPaginationDefinition             `json:"pagination"`
	EAV            *metadataEAVDefinition                    `json:"eav"`
}

type metadataQueryWorkloadDefinition struct {
	Name           string                           `json:"name"`
	Purpose        string                           `json:"purpose"`
	EqualityFields []string                         `json:"equalityFields"`
	RangeFields    []string                         `json:"rangeFields"`
	Order          []metadataSortDefinition         `json:"order"`
	Predicate      string                           `json:"predicate"`
	UsesPrimaryKey bool                             `json:"usesPrimaryKey"`
	Index          *metadataWorkloadIndexDefinition `json:"index"`
}

type metadataWorkloadIndexDefinition struct {
	Name      string                   `json:"name"`
	Columns   []metadataSortDefinition `json:"columns"`
	Predicate string                   `json:"predicate"`
	Unique    bool                     `json:"unique"`
	Method    string                   `json:"method"`
}

type metadataSortDefinition struct {
	Field     string `json:"field"`
	Direction string `json:"direction"`
}

type metadataFieldDefinition struct {
	Name         string                    `json:"name"`
	JSONName     string                    `json:"jsonName"`
	DBColumn     string                    `json:"dbColumn"`
	DataType     string                    `json:"dataType"`
	GoType       string                    `json:"goType"`
	GORMOptions  string                    `json:"gormOptions"`
	Nullable     bool                      `json:"nullable"`
	Requestable  bool                      `json:"requestable"`
	Responseable bool                      `json:"responseable"`
	Creatable    bool                      `json:"creatable"`
	Updatable    bool                      `json:"updatable"`
	Patchable    bool                      `json:"patchable"`
	Filterable   bool                      `json:"filterable"`
	Sortable     bool                      `json:"sortable"`
	Selectable   bool                      `json:"selectable"`
	Required     bool                      `json:"required"`
	Default      bool                      `json:"default"`
	Sensitive    bool                      `json:"sensitive"`
	Enum         *metadataEnumDefinition   `json:"enum"`
	Reference    *metadataReference        `json:"reference"`
	Vector       *metadataVectorDefinition `json:"vector"`
	Validation   []metadataValidationRule  `json:"validation"`
}

type metadataVectorDefinition struct {
	Dimensions        int    `json:"dimensions"`
	AllowedDimensions []int  `json:"allowedDimensions"`
	Distance          string `json:"distance"`
	Index             string `json:"index"`
}

type metadataReference struct {
	Resource   string `json:"resource"`
	ValueField string `json:"valueField"`
	LabelField string `json:"labelField"`
}

type metadataValidationRule struct {
	Type  string `json:"type"`
	Value any    `json:"value"`
}

type metadataEnumDefinition struct {
	Name   string              `json:"name"`
	Values []metadataEnumValue `json:"values"`
}

type metadataEnumValue struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type metadataRelationshipDefinition struct {
	Name           string             `json:"name"`
	FieldName      string             `json:"fieldName"`
	TargetResource string             `json:"targetResource"`
	TargetPackage  string             `json:"targetPackage"`
	ResponseMapper string             `json:"responseMapper"`
	Collection     bool               `json:"collection"`
	RelationType   string             `json:"relationType"`
	JoinType       string             `json:"joinType"`
	JoinConfig     metadataJoinConfig `json:"joinConfig"`
	Selectable     bool               `json:"selectable"`
	Filterable     bool               `json:"filterable"`
	Sortable       bool               `json:"sortable"`
}

type metadataJoinConfig struct {
	SourceColumn          string `json:"sourceColumn"`
	TargetColumn          string `json:"targetColumn"`
	JoinTable             string `json:"joinTable"`
	JoinTableSourceColumn string `json:"joinTableSourceColumn"`
	JoinTableTargetColumn string `json:"joinTableTargetColumn"`
}

type metadataPathDefinition struct {
	Path       string `json:"path"`
	Selectable bool   `json:"selectable"`
	Filterable bool   `json:"filterable"`
	Sortable   bool   `json:"sortable"`
}

type metadataTenantDefinition struct {
	Enabled     bool   `json:"enabled"`
	Column      string `json:"column"`
	Required    bool   `json:"required"`
	AllowGlobal bool   `json:"allowGlobal"`
	Header      string `json:"header"`
	FieldName   string `json:"fieldName"`
}

type metadataSoftDeleteDefinition struct {
	Enabled      bool   `json:"enabled"`
	Column       string `json:"column"`
	Mode         string `json:"mode"`
	IncludeParam string `json:"includeParam"`
}

type metadataPaginationDefinition struct {
	Mode       string `json:"mode"`
	CursorCol  string `json:"cursorCol"`
	CursorDesc bool   `json:"cursorDesc"`
}

type metadataEAVDefinition struct {
	Enabled           bool   `json:"enabled"`
	EntityName        string `json:"entityName"`
	IdentityColumn    string `json:"identityColumn"`
	IdentifierSQLType string `json:"identifierSqlType"`
	ActorSQLType      string `json:"actorSqlType"`
	IncludeEntityType bool   `json:"includeEntityType"`
	EnableSubmissions bool   `json:"enableSubmissions"`
}

type manualFieldDefinition struct {
	Name         string
	JSONName     string
	DBColumn     string
	DataType     string
	GoType       string
	GORMOptions  string
	Nullable     bool
	NullableSet  bool
	Requestable  bool
	Responseable bool
	Creatable    bool
	Updatable    bool
	Patchable    bool
	Filterable   bool
	Sortable     bool
	Selectable   bool
	Required     bool
	Default      bool
	Sensitive    bool
	Vector       *metadataVectorDefinition
}

type manualRelationshipDefinition struct {
	Name           string
	FieldName      string
	TargetResource string
	TargetPackage  string
	ResponseMapper string
	Collection     bool
	RelationType   string
	SourceColumn   string
	TargetColumn   string
}

type gormAttrs struct {
	Checks         []checkConstraint
	Column         string
	Type           string
	Size           string
	NotNull        bool
	PrimaryKey     bool
	Default        string
	Index          bool
	IndexName      string
	IndexPriority  int
	IndexSpecs     []indexSpec
	UniqueIndex    string
	UniquePriority int
	UniqueSpecs    []indexSpec
	Unique         bool
	FKTable        string
	FKColumn       string
	FKColumns      []string
	FKLocalColumns []string
	FKOnDelete     string
	FKOnUpdate     string
}

type validationRuleSpec struct {
	Type  string
	Value string
}

type existingTableSchema struct {
	Columns     map[string]struct{}
	Indexes     map[string]struct{}
	Constraints map[string]struct{}
}

type fkConstraint struct {
	Name       string
	Column     string
	Columns    []string
	RefTable   string
	RefColumn  string
	RefColumns []string
	OnDelete   string
	OnUpdate   string
}

type sqlIndex struct {
	Scope   string
	Name    string
	Columns []string
	Where   string
}

type checkConstraint struct {
	Name       string
	Expression string
}
