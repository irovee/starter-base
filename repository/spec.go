package repository

import (
	"github.com/irovee/starter-base/query"
	"gorm.io/gorm"
)

// SpecDatabase is an opaque bootstrap-owned database capability. Transport and
// use-case packages can request spec-backed repository construction without
// importing or owning a concrete GORM handle.
type SpecDatabase struct{ database *gorm.DB }

// NewSpecDatabase wraps a database handle at the persistence/bootstrap edge.
func NewSpecDatabase(database *gorm.DB) SpecDatabase { return SpecDatabase{database: database} }

// NewRepositoryPortFromSpecDatabaseChecked constructs a repository from the
// opaque bootstrap capability.
func NewRepositoryPortFromSpecDatabaseChecked[T any, ID comparable, K comparable](database SpecDatabase, spec Spec[T, ID, K]) (BaseRepositoryPort[T, ID, K], error) {
	return NewRepositoryPortFromSpecChecked(database.database, spec)
}

// Spec defines reusable repository metadata for a domain model.
//
// Generated domains use Spec to keep repository construction declarative while
// still letting application wiring supply the concrete *gorm.DB.
//
// ARCHITECTURE-CONTRACT:
// Spec is the repository specification-as-code boundary. Generated modules
// should update this declaration when fields or relations change instead of
// spreading repository wiring across bootstrap code.
type Spec[T any, ID comparable, K comparable] struct {
	Model          any
	Table          string
	IDColumn       string
	Fields         query.FieldResolver[K]
	Relations      *RelationRegistry[T, ID, K]
	DefaultSort    []query.Sort[K]
	Tenant         TenantConfig
	SoftDelete     SoftDeleteConfig
	OptimisticLock OptimisticLockConfig
	Access         AccessConfig
}

// Config converts the spec into a DomainConfig for the supplied database.
//
// Side effects:
//   - None. This method only translates declarative metadata into constructor
//     configuration.
func (s Spec[T, ID, K]) Config(db *gorm.DB) DomainConfig[T, ID, K] {
	var relations []RelationConfig[T, K]
	var includes query.IncludeRegistry
	if s.Relations != nil {
		relations = s.Relations.Configs()
		includes = s.Relations.IncludeRegistry()
	}
	return DomainConfig[T, ID, K]{
		DB:             db,
		Model:          s.Model,
		Table:          s.Table,
		IDColumn:       s.IDColumn,
		Fields:         s.Fields,
		Includes:       includes,
		Relations:      relations,
		DefaultSort:    s.DefaultSort,
		Tenant:         s.Tenant,
		SoftDelete:     s.SoftDelete,
		OptimisticLock: s.OptimisticLock,
		Access:         s.Access,
	}
}

// NewRepositoryFromSpecChecked constructs a BaseRepository from a declarative
// spec and returns configuration errors instead of panicking.
//
// Extension:
//   - Use this in bootstrap code when the service wants startup errors to be
//     returned and logged by the caller.
func NewRepositoryFromSpecChecked[T any, ID comparable, K comparable](db *gorm.DB, spec Spec[T, ID, K]) (*BaseRepository[T, ID, K], error) {
	return NewRepositoryFromDomain(spec.Config(db))
}

// NewRepositoryPortFromSpecChecked constructs a BaseRepositoryPort from a
// declarative spec and returns configuration errors instead of panicking.
//
// Extension:
//   - Use this in bootstrap or authored route-registration code when callers
//     depend only on the repository port and should not restate local adapter
//     helpers around NewRepositoryFromSpecChecked.
func NewRepositoryPortFromSpecChecked[T any, ID comparable, K comparable](db *gorm.DB, spec Spec[T, ID, K]) (BaseRepositoryPort[T, ID, K], error) {
	return NewRepositoryFromSpecChecked(db, spec)
}

// ValidateSpecContract validates the declarative spec without requiring a
// database. It is intended for generated domain tests and catches missing
// model/table/id/field/default-sort metadata before bootstrap code runs.
func ValidateSpecContract[T any, ID comparable, K comparable](spec Spec[T, ID, K]) error {
	cfg := spec.Config(nil)
	return validateRepositoryConfigContract(BaseRepositoryConfig[T, ID, K]{
		Model:          cfg.Model,
		IDColumn:       cfg.IDColumn,
		Table:          cfg.Table,
		Fields:         cfg.Fields,
		Includes:       cfg.Includes,
		IncludeLoaders: BuildIncludeLoaders(cfg.Relations),
		Joins:          BuildJoinRules(cfg.Relations),
		DefaultSort:    cfg.DefaultSort,
		Tenant:         cfg.Tenant,
		SoftDelete:     cfg.SoftDelete,
		OptimisticLock: cfg.OptimisticLock,
		Access:         cfg.Access,
	})
}

// ValidateSpec validates a declarative repository spec for the supplied
// database without constructing a repository instance.
//
// Failure scenarios:
//   - Missing DB handle.
//   - Incomplete base repository contract.
//   - Invalid tenant, soft-delete, relation, or default-sort configuration.
func ValidateSpec[T any, ID comparable, K comparable](db *gorm.DB, spec Spec[T, ID, K]) error {
	cfg := spec.Config(db)
	return validateBaseRepositoryConfig(BaseRepositoryConfig[T, ID, K]{
		DB:             cfg.DB,
		Model:          cfg.Model,
		IDColumn:       cfg.IDColumn,
		Table:          cfg.Table,
		Fields:         cfg.Fields,
		Includes:       cfg.Includes,
		IncludeLoaders: BuildIncludeLoaders(cfg.Relations),
		Joins:          BuildJoinRules(cfg.Relations),
		DefaultSort:    cfg.DefaultSort,
		Tenant:         cfg.Tenant,
		SoftDelete:     cfg.SoftDelete,
		OptimisticLock: cfg.OptimisticLock,
		Access:         cfg.Access,
	})
}
