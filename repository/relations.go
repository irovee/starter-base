package repository

import (
	"github.com/irovee/starter-base/query"
	"gorm.io/gorm"
)

// RelationConfig defines a relation once and derives join rules/loaders.
//
// FRAMEWORK-EXTENSION-POINT:
// New modules should describe belongs-to and has-many relationships with this
// config instead of hand-writing separate join, select, filter, and include
// rules.
//
// Query-count contract:
//   - Row-multiplying relations should prefer deferred include loaders and
//     filter subqueries so root list counts remain accurate.
type RelationConfig[T any, K comparable] struct {
	Name           string
	JoinSQL        string
	DistinctOn     string
	FilterSubquery *FilterSubqueryRule
	JoinOnInclude  bool
	JoinOnSelect   bool
	SelectInMain   bool
	SelectAll      []string
	UsesField      func(K) bool
	SelectColumn   func(string) string
	IncludeLoader  IncludeLoader[T]
}

// RelationRegistry collects relation configs with builder helpers.
//
// Ownership:
//   - Keeps relation definitions in registration order.
//   - Produces include validation, join rules, and deferred include loaders for
//     BaseRepository construction.
type RelationRegistry[T any, ID comparable, K comparable] struct {
	configs []RelationConfig[T, K]
}

// NewRelationRegistry creates an empty relation registry.
func NewRelationRegistry[T any, ID comparable, K comparable]() *RelationRegistry[T, ID, K] {
	return &RelationRegistry[T, ID, K]{}
}

// NewRelationRegistryFromConfigs creates a registry initialized with relation
// configs.
func NewRelationRegistryFromConfigs[T any, ID comparable, K comparable](
	configs []RelationConfig[T, K],
) *RelationRegistry[T, ID, K] {
	reg := NewRelationRegistry[T, ID, K]()
	reg.configs = append(reg.configs, configs...)
	return reg
}

// Add registers one relation config.
func (r *RelationRegistry[T, ID, K]) Add(config RelationConfig[T, K]) {
	r.configs = append(r.configs, config)
}

// Configs returns the registered relation configs in registration order.
func (r *RelationRegistry[T, ID, K]) Configs() []RelationConfig[T, K] {
	return r.configs
}

// IncludeRegistry returns a query.IncludeRegistry that validates include names.
//
// The repository applies deferred include loaders separately; these handlers
// exist so query.Apply can reject unknown include aliases early.
func (r *RelationRegistry[T, ID, K]) IncludeRegistry() query.IncludeRegistry {
	includes := make(query.IncludeRegistry, len(r.configs))
	for _, cfg := range r.configs {
		name := cfg.Name
		if name == "" {
			continue
		}
		includes[name] = func(tx *gorm.DB, _ query.Include) (*gorm.DB, error) {
			return tx, nil
		}
	}
	return includes
}

// RelationSpecBase contains behavior shared by belongs-to and has-many relation
// builders.
type RelationSpecBase[K comparable] struct {
	Name          string
	JoinOnInclude bool
	JoinOnSelect  bool
	SelectInMain  bool
	SelectAll     []string
	UsesField     func(K) bool
	SelectColumn  func(string) string
}

// JoinSpec describes the SQL join or subquery columns for a relation.
type JoinSpec struct {
	JoinSQL    string
	JoinTable  string
	JoinAlias  string
	JoinParent string
	JoinRemote string
	DistinctOn string
	FilterSQL  string
}

// BelongsToSpec describes a many-to-one or one-to-one relation loader.
//
// Extension:
//   - Use for author, owner, role, parent, or other single-object relations.
//   - ChildIncludeLoaders allow nested include paths without loading nested
//     relations inside handlers.
type BelongsToSpec[T any, ID comparable, K comparable, R any] struct {
	RelationSpecBase[K]
	JoinSpec
	ParentID            func(*T) ID
	RelID               func(*R) ID
	Set                 func(*T, R)
	Model               any
	IDColumn            string
	Table               string
	Tenant              TenantConfig
	SoftDelete          SoftDeleteConfig
	SkipOnFields        bool
	ShouldLoad          func(*T) bool
	ChildIncludeLoaders map[string]IncludeLoader[R]
}

// HasManySpec describes a one-to-many relation loader.
//
// Extension:
//   - Use for comments, replies, items, events, and other collection relations.
//   - Keep root queries count-safe by loading collections after root rows are
//     selected.
type HasManySpec[T any, ID comparable, K comparable, C any] struct {
	RelationSpecBase[K]
	JoinSpec
	ParentID            func(*T) ID
	ChildFK             func(*C) ID
	Set                 func(*T, []C)
	Model               any
	FKColumn            string
	SelectColumns       func(query.Include) []string
	Tenant              TenantConfig
	SoftDelete          SoftDeleteConfig
	ChildIncludeLoaders map[string]IncludeLoader[C]
	ChildTable          string
	ChildJoins          []JoinRuleAny
}

// BuildJoinRules converts relation configs into typed join rules for root
// repositories.
//
// AI-MAINTENANCE-NOTE:
// Do not derive joins directly from request include values. Include values must
// be validated against registered relation configs first.
func BuildJoinRules[T any, K comparable](configs []RelationConfig[T, K]) []JoinRule[K] {
	rules := make([]JoinRule[K], 0, len(configs))
	for _, cfg := range configs {
		rules = append(rules, JoinRule[K]{
			Name:           cfg.Name,
			JoinSQL:        cfg.JoinSQL,
			DistinctOn:     cfg.DistinctOn,
			FilterSubquery: cfg.FilterSubquery,
			JoinOnInclude:  cfg.JoinOnInclude,
			JoinOnSelect:   cfg.JoinOnSelect,
			UsesField:      cfg.UsesField,
			SelectColumn:   cfg.SelectColumn,
			SelectAll:      func() []string { return cfg.SelectAll },
			SelectInMain:   cfg.SelectInMain,
		})
	}
	return rules
}

// BuildJoinRulesAny converts relation configs into untyped join rules for
// nested include loaders.
func BuildJoinRulesAny[T any, K comparable](configs []RelationConfig[T, K]) []JoinRuleAny {
	rules := make([]JoinRuleAny, 0, len(configs))
	for _, cfg := range configs {
		rules = append(rules, JoinRuleAny{
			Name:           cfg.Name,
			JoinSQL:        cfg.JoinSQL,
			DistinctOn:     cfg.DistinctOn,
			FilterSubquery: cfg.FilterSubquery,
			JoinOnInclude:  cfg.JoinOnInclude,
			JoinOnSelect:   cfg.JoinOnSelect,
			SelectColumn:   cfg.SelectColumn,
			SelectAll:      func() []string { return cfg.SelectAll },
			SelectInMain:   cfg.SelectInMain,
		})
	}
	return rules
}

// BuildIncludeLoaders extracts deferred include loaders from relation configs.
//
// FRAMEWORK-EXTENSION-POINT:
// Generated repositories should pass this map to BaseRepository so relation
// loading remains metadata-driven and handler-independent.
func BuildIncludeLoaders[T any, K comparable](configs []RelationConfig[T, K]) map[string]IncludeLoader[T] {
	loaders := make(map[string]IncludeLoader[T], len(configs))
	for _, cfg := range configs {
		if cfg.IncludeLoader == nil || cfg.Name == "" {
			continue
		}
		loaders[cfg.Name] = cfg.IncludeLoader
	}
	return loaders
}

// BuildBelongsTo builds relation config for a belongs-to relation.
func BuildBelongsTo[T any, ID comparable, K comparable, R any](spec BelongsToSpec[T, ID, K, R]) RelationConfig[T, K] {
	joinSQL := spec.JoinSQL
	if joinSQL == "" {
		joinSQL = JoinSQL(spec.JoinTable, spec.JoinAlias, spec.JoinParent, spec.JoinRemote)
	}
	return RelationConfig[T, K]{
		Name:          spec.Name,
		JoinSQL:       joinSQL,
		JoinOnInclude: spec.JoinOnInclude,
		JoinOnSelect:  spec.JoinOnSelect,
		SelectInMain:  spec.SelectInMain,
		SelectAll:     spec.SelectAll,
		UsesField:     spec.UsesField,
		SelectColumn:  spec.SelectColumn,
		IncludeLoader: LoadBelongsTo(BelongsToConfig[T, ID, R]{
			ParentID:            spec.ParentID,
			RelID:               spec.RelID,
			Set:                 spec.Set,
			Model:               spec.Model,
			IDColumn:            spec.IDColumn,
			Table:               spec.Table,
			Tenant:              spec.Tenant,
			SoftDelete:          spec.SoftDelete,
			SkipOnFields:        spec.SkipOnFields,
			ShouldLoad:          spec.ShouldLoad,
			FilterSQL:           spec.FilterSQL,
			ChildIncludeLoaders: spec.ChildIncludeLoaders,
		}),
	}
}

// BuildHasMany builds relation config for a has-many relation.
func BuildHasMany[T any, ID comparable, K comparable, C any](spec HasManySpec[T, ID, K, C]) RelationConfig[T, K] {
	joinSQL := spec.JoinSQL
	if joinSQL == "" {
		joinSQL = JoinSQL(spec.JoinTable, spec.JoinAlias, spec.JoinParent, spec.JoinRemote)
	}
	return RelationConfig[T, K]{
		Name:           spec.Name,
		JoinSQL:        joinSQL,
		DistinctOn:     spec.DistinctOn,
		FilterSubquery: hasManyFilterSubquery(spec),
		JoinOnInclude:  spec.JoinOnInclude,
		JoinOnSelect:   spec.JoinOnSelect,
		SelectInMain:   spec.SelectInMain,
		UsesField:      spec.UsesField,
		SelectColumn:   spec.SelectColumn,
		IncludeLoader: LoadHasMany(HasManyConfig[T, ID, C]{
			ParentID:            spec.ParentID,
			ChildFK:             spec.ChildFK,
			Set:                 spec.Set,
			Model:               spec.Model,
			FKColumn:            spec.FKColumn,
			SelectColumns:       spec.SelectColumns,
			FilterSQL:           spec.FilterSQL,
			Tenant:              spec.Tenant,
			SoftDelete:          spec.SoftDelete,
			ChildIncludeLoaders: spec.ChildIncludeLoaders,
			ChildTable:          spec.ChildTable,
			ChildJoins:          spec.ChildJoins,
		}),
	}
}

func hasManyFilterSubquery[T any, ID comparable, K comparable, C any](spec HasManySpec[T, ID, K, C]) *FilterSubqueryRule {
	parentColumn := spec.JoinParent
	childTable := spec.ChildTable
	if childTable == "" {
		childTable = spec.JoinTable
	}
	childFKColumn := spec.FKColumn
	if childFKColumn == "" {
		childFKColumn = spec.JoinRemote
	}
	if parentColumn == "" || childTable == "" || childFKColumn == "" {
		return nil
	}
	return &FilterSubqueryRule{
		ParentColumn:    parentColumn,
		ChildTable:      childTable,
		ChildFKColumn:   childFKColumn,
		StaticFilterSQL: spec.FilterSQL,
	}
}
