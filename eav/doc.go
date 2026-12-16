// Package eav contains shared entity-attribute-value marker interfaces and
// value-table shapes.
//
// Architecture role:
//   - Documents the optional EAV extension model used by metadata and
//     generators.
//   - Keeps dynamic attributes separate from fixed resource fields so normal
//     filter, sort, validation, tenant, and soft-delete contracts remain
//     explicit.
//
// Restrictions:
//   - Do not use EAV as a shortcut for undocumented API fields.
//   - Product modules must document which dynamic attributes are business
//     supported and how they are validated.
package eav
