package eav

import (
	"context"
	"fmt"

	"github.com/irovee/starter-base/query"
	baserepository "github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

// Repository decorates a standard repository with transactional EAV writes and
// hydrated reads. Generated EAV entities implement Entity on their pointer type.
type Repository[T any, ID comparable, K comparable] struct {
	db    *gorm.DB
	base  *baserepository.BaseRepository[T, ID, K]
	store Store
}

func NewRepository[T any, ID comparable, K comparable](db *gorm.DB, base *baserepository.BaseRepository[T, ID, K], entityName string) (*Repository[T, ID, K], error) {
	return NewConfiguredRepository(db, base, entityName, "entity_id", true)
}

func NewConfiguredRepository[T any, ID comparable, K comparable](db *gorm.DB, base *baserepository.BaseRepository[T, ID, K], entityName, identityColumn string, includeEntityType bool) (*Repository[T, ID, K], error) {
	if db == nil || base == nil || entityName == "" {
		return nil, fmt.Errorf("eav: database, repository, and entity name are required")
	}
	return &Repository[T, ID, K]{db: db, base: base, store: NewConfiguredStore(entityName, identityColumn, includeEntityType)}, nil
}

func eavEntity[T any](entity *T) (Entity, error) {
	value, ok := any(entity).(Entity)
	if !ok {
		return nil, fmt.Errorf("eav: generated entity does not implement eav.Entity")
	}
	return value, nil
}

func (r *Repository[T, ID, K]) Create(ctx context.Context, entity *T) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := r.base.WithTx(tx).Create(ctx, entity); err != nil {
			return err
		}
		value, err := eavEntity(entity)
		if err != nil {
			return err
		}
		return r.store.Replace(ctx, tx, value)
	})
}

func (r *Repository[T, ID, K]) Update(ctx context.Context, entity *T) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := r.base.WithTx(tx).Update(ctx, entity); err != nil {
			return err
		}
		value, err := eavEntity(entity)
		if err != nil {
			return err
		}
		return r.store.Replace(ctx, tx, value)
	})
}

func (r *Repository[T, ID, K]) Patch(ctx context.Context, entity *T, fields []K) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := r.base.WithTx(tx).Patch(ctx, entity, fields); err != nil {
			return err
		}
		value, err := eavEntity(entity)
		if err != nil {
			return err
		}
		return r.store.Replace(ctx, tx, value)
	})
}

func (r *Repository[T, ID, K]) hydrate(ctx context.Context, entity *T) error {
	value, err := eavEntity(entity)
	if err != nil {
		return err
	}
	return r.store.Load(ctx, r.db, value)
}

func (r *Repository[T, ID, K]) GetByID(ctx context.Context, id ID) (*T, error) {
	entity, err := r.base.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := r.hydrate(ctx, entity); err != nil {
		return nil, err
	}
	return entity, nil
}
func (r *Repository[T, ID, K]) GetOne(ctx context.Context, q query.Query[K]) (*T, error) {
	entity, err := r.base.GetOne(ctx, q)
	if err != nil {
		return nil, err
	}
	if err := r.hydrate(ctx, entity); err != nil {
		return nil, err
	}
	return entity, nil
}
func (r *Repository[T, ID, K]) List(ctx context.Context, q query.Query[K]) ([]T, error) {
	items, err := r.base.List(ctx, q)
	if err != nil {
		return nil, err
	}
	entities := make([]Entity, 0, len(items))
	for i := range items {
		value, err := eavEntity(&items[i])
		if err != nil {
			return nil, err
		}
		entities = append(entities, value)
	}
	if err := r.store.LoadMany(ctx, r.db, entities); err != nil {
		return nil, err
	}
	return items, nil
}
func (r *Repository[T, ID, K]) Count(ctx context.Context, q query.Query[K]) (int64, error) {
	return r.base.Count(ctx, q)
}
func (r *Repository[T, ID, K]) Delete(ctx context.Context, id ID) error {
	return r.base.Delete(ctx, id)
}
