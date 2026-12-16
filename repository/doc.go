// Package repository provides metadata-driven GORM repositories with typed
// filtering, projection, relation loading, tenant scoping, soft-delete scoping,
// transaction support, and count queries.
//
// Repositories consume typed query fields rather than raw user input. Joins,
// projections, include loaders, tenant filters, and soft-delete filters should
// be derived from metadata or generated specs so SQL construction stays
// auditable and repeatable.
package repository
