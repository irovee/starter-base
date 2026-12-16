package repository

import (
	"github.com/irovee/starter-base/query"
	"gorm.io/gorm"
)

// DomainConfig captures the repository wiring for a domain model.
//
// Architecture role:
//   - Bridges generated domain metadata into BaseRepositoryConfig.
//   - Keeps bootstrap code declarative instead of hand-building joins, include
//     loaders, tenant scope, and soft-delete scope.
type DomainConfig[T any, ID comparable, K comparable] struct {
	DB             *gorm.DB
	Model          any
	Table          string
	IDColumn       string
	Fields         query.FieldResolver[K]
	Includes       query.IncludeRegistry
	Relations      []RelationConfig[T, K]
	DefaultSort    []query.Sort[K]
	Tenant         TenantConfig
	SoftDelete     SoftDeleteConfig
	OptimisticLock OptimisticLockConfig
	Access         AccessConfig
}

// NewRepositoryFromDomain builds a BaseRepository using domain metadata.
//
// FRAMEWORK-EXTENSION-POINT:
// Generated modules should prefer this constructor so repository behavior stays
// aligned with metadata and relation configs.
func NewRepositoryFromDomain[T any, ID comparable, K comparable](cfg DomainConfig[T, ID, K]) (*BaseRepository[T, ID, K], error) {
	return NewBaseRepository(BaseRepositoryConfig[T, ID, K]{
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
