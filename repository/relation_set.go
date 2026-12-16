package repository

import "github.com/irovee/starter-base/query"

// RelationMeta defines the query registry metadata for a relation.
//
// Ownership:
//   - Alias is the public API relation name.
//   - RelationName is the internal ORM relation alias.
//   - Providers define filter and select allowlists.
type RelationMeta struct {
	Alias          string
	RelationName   string
	Provider       query.FieldProvider
	SelectProvider query.FieldProvider
}

// RelationDef connects query metadata with repository config builders.
//
// FRAMEWORK-EXTENSION-POINT:
// Generated relation files should define relations once with RelationDef so HTTP
// query parsing and repository include loading cannot drift apart.
type RelationDef[T any, ID comparable, K ~string] struct {
	Meta   RelationMeta
	Config func(query.RelationRegistry) RelationConfig[T, K]
}

// RelationSet groups query and repository registries built from shared defs.
//
// Architecture role:
//   - Query registry validates public relation fields.
//   - Repository registry builds joins and include loaders from the same source.
type RelationSet[T any, ID comparable, K ~string] struct {
	Query query.RelationRegistry
	Repo  *RelationRegistry[T, ID, K]
}

// BuildRelationSet builds both query and repository registries from one
// definition.
//
// AI-MAINTENANCE-NOTE:
// Do not construct query and repository relation maps separately in generated
// modules. Separate maps are easy to drift and can expose fields that repository
// code cannot safely load.
func BuildRelationSet[T any, ID comparable, K ~string](
	rootAlias string,
	rootProvider query.FieldProvider,
	defs []RelationDef[T, ID, K],
) RelationSet[T, ID, K] {
	relationships := make([]query.Relationship, 0, len(defs))
	providers := make(map[string]query.FieldProvider, len(defs)+1)
	selectProviders := make(map[string]query.FieldProvider, len(defs)+1)
	if rootAlias != "" && rootProvider != nil {
		providers[rootAlias] = rootProvider
		selectProviders[rootAlias] = rootProvider
	}

	for _, def := range defs {
		if def.Meta.Alias != "" && def.Meta.RelationName != "" {
			relationships = append(relationships, query.Relationship{
				Alias:        def.Meta.Alias,
				RelationName: def.Meta.RelationName,
			})
		}
		if def.Meta.Alias != "" && def.Meta.Provider != nil {
			providers[def.Meta.Alias] = def.Meta.Provider
		}
		if def.Meta.Alias != "" {
			if def.Meta.SelectProvider != nil {
				selectProviders[def.Meta.Alias] = def.Meta.SelectProvider
			} else if def.Meta.Provider != nil {
				selectProviders[def.Meta.Alias] = def.Meta.Provider
			}
		}
	}

	registry := query.RelationRegistry{
		Relationships:   relationships,
		Providers:       providers,
		SelectProviders: selectProviders,
	}

	configs := make([]RelationConfig[T, K], 0, len(defs))
	for _, def := range defs {
		if def.Config == nil {
			continue
		}
		configs = append(configs, def.Config(registry))
	}

	return RelationSet[T, ID, K]{
		Query: registry,
		Repo:  NewRelationRegistryFromConfigs[T, ID, K](configs),
	}
}
