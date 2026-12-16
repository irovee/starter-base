// Package db defines database transaction abstractions shared by base services.
//
// Architecture role:
//   - Allows use cases to coordinate transaction boundaries without depending on
//     raw GORM transaction APIs.
//   - Keeps handlers out of transaction management.
//
// Extension:
//   - Product modules may adapt their database client into TxManager.
//   - Repository implementations should read transaction state from context only
//     through documented base helpers.
package db
