// Package migration validates SQL migration file sets before deployment.
//
// Responsibilities:
//   - Validate golang-migrate file naming and up/down pairing.
//   - Check migration safety constraints that are visible from SQL text.
//   - Cross-check resource metadata against migration tables, columns, tenant
//     constraints, and supporting indexes.
//
// AI-MAINTENANCE-NOTE:
// This package is a release gate, not a migration generator. Do not make it
// rewrite migrations or silently repair product-specific schema choices.
package migration
