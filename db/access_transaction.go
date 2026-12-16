package db

import (
	"context"
	"fmt"

	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

// AccessTransactionManager applies verified request access as transaction-local
// PostgreSQL settings before repositories execute under the shared context.
// It is Base infrastructure; HTTP middleware never receives a database handle.
type AccessTransactionManager struct {
	transactions GORMTxManager
}

// NewAccessTransactionManager constructs the canonical HTTP-to-repository
// transaction boundary.
func NewAccessTransactionManager(database *gorm.DB) *AccessTransactionManager {
	return &AccessTransactionManager{transactions: GORMTxManager{DB: database}}
}

// WithinAccessTransaction applies a fixed allowlist of RLS settings inside one
// transaction and invokes operation with the transaction-bearing context.
func (manager *AccessTransactionManager) WithinAccessTransaction(ctx context.Context, settings map[string]string, operation func(context.Context) error) error {
	if manager == nil || operation == nil {
		return fmt.Errorf("access transaction manager and operation are required")
	}
	return manager.transactions.WithinTx(ctx, func(txContext context.Context) error {
		if err := repository.ApplyAccessTransactionSettings(txContext, settings); err != nil {
			return err
		}
		return operation(txContext)
	})
}
