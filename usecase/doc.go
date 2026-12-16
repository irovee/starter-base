// Package usecase contains reusable application-layer contracts and generic
// CRUD orchestration.
//
// The package sits between HTTP handlers and repositories. It owns operation
// ordering for policy checks, DTO mapping, domain validation, repository calls,
// and response mapping.
//
// Restrictions:
//   - Use cases must not bind HTTP requests or write HTTP responses.
//   - Use cases must not build SQL directly.
//   - Product modules own business rules and may compose the generic CRUD use
//     case through callbacks, interfaces, and small service wrappers.
package usecase
