package repository

import (
	"context"

	"gorm.io/gorm"
)

type gormTxContextKey struct{}

// ContextWithGORMTx stores a transaction handle for base repositories.
func ContextWithGORMTx(ctx context.Context, tx *gorm.DB) context.Context {
	if tx == nil {
		return ctx
	}
	return context.WithValue(ctx, gormTxContextKey{}, tx)
}

// GORMTxFromContext returns the transaction stored for base repositories.
func GORMTxFromContext(ctx context.Context) (*gorm.DB, bool) {
	tx, ok := ctx.Value(gormTxContextKey{}).(*gorm.DB)
	return tx, ok && tx != nil
}
