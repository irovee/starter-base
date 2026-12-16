package db

import "context"

// TxManager is the service-layer transaction boundary abstraction.
//
// Architecture role:
//   - Use cases depend on this interface when multiple repository operations
//     must commit together.
//   - Handlers must not start transactions directly.
//
// Expected implementations:
//   - GORM, pgx, database/sql, or product-specific transaction managers.
type TxManager interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}
