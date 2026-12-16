// Package env provides strict environment parsing helpers for service config.
//
// Ownership:
//   - Small environment accessors for primitive service settings.
//   - Explicit errors for missing or malformed required values.
//
// Extension:
//   - Prefer adding typed parsers here only when multiple packages need the same
//     environment behavior.
//   - Product-specific configuration schemas belong in product modules or the
//     config package field declarations.
package env
