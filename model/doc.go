// Package model contains shared persistence model fields.
//
// Architecture role:
//   - Provides small embeddable structs for model-level concerns shared across
//     generated and hand-written modules.
//   - Keeps audit columns consistent without forcing tenant, authorization, or
//     relation behavior into every model.
//
// Restrictions:
//   - Do not place HTTP, service, repository, or policy logic in this package.
//   - Do not infer tenant ownership from embedded model fields; tenant behavior
//     is configured by metadata and repository scope.
package model
