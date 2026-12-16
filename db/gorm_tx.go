package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/irovee/starter-base/observability"
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

// TxPolicy controls transaction timeout and retry behavior.
//
// Ownership:
//   - Timeout bounds each transaction attempt.
//   - Retries applies only to retryable serialization/deadlock failures.
//   - DryRun executes the callback without opening a database transaction for
//     tests and validation.
type TxPolicy struct {
	Timeout time.Duration
	Retries int
	DryRun  bool
}

// GORMTxManager runs callbacks inside GORM transactions.
//
// FRAMEWORK-EXTENSION-POINT:
// Services can compose this manager when they need transactional use-case
// workflows while repositories continue to read the transaction from context.
type GORMTxManager struct {
	DB            *gorm.DB
	Policy        TxPolicy
	Observability observability.Provider
}

// WithinTx executes fn inside a transaction with the configured policy.
//
// Transaction boundaries:
//   - Stores the active *gorm.DB in context for repository code.
//   - Converts callback panics into errors so callers can report stable startup
//     or request failures.
//
// Failure scenarios:
//   - Nil callback.
//   - Missing DB outside dry-run mode.
//   - Context cancellation or deadline.
//   - Non-retryable database transaction error.
func (m GORMTxManager) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	start := time.Now()
	obs := observability.NormalizeProvider(m.Observability)
	retries := 0
	outcome := "success"
	defer func() {
		fields := map[string]any{
			observability.FieldOutcome:  outcome,
			observability.FieldRetries:  retries,
			observability.FieldDuration: time.Since(start),
		}
		obs.Metrics.Count(ctx, observability.MetricDBTransactionsTotal, 1, fields)
		obs.Metrics.ObserveDuration(ctx, observability.MetricDBTransactionDuration, time.Since(start), fields)
	}()
	if err := ctx.Err(); err != nil {
		outcome = "error"
		return err
	}
	if fn == nil {
		outcome = "error"
		return fmt.Errorf("transaction function is required")
	}
	if m.Policy.DryRun {
		if err := safeTxCallback(func() error { return fn(ctx) }); err != nil {
			outcome = "error"
			return err
		}
		return nil
	}
	if m.DB == nil {
		outcome = "error"
		return fmt.Errorf("transaction db is required")
	}
	attempts := m.Policy.Retries + 1
	if attempts < 1 {
		attempts = 1
	}
	var last error
	for attempt := 0; attempt < attempts; attempt++ {
		txCtx := ctx
		cancel := func() {}
		if m.Policy.Timeout > 0 {
			txCtx, cancel = context.WithTimeout(ctx, m.Policy.Timeout)
		}
		// base:allow-direct-transaction
		last = m.DB.WithContext(txCtx).Transaction(func(tx *gorm.DB) error {
			return safeTxCallback(func() error {
				return fn(repository.ContextWithGORMTx(txCtx, tx))
			})
		})
		cancel()
		if last == nil || !retryableTxError(last) {
			if last != nil {
				outcome = "error"
			}
			return last
		}
		retries++
	}
	if last != nil {
		outcome = "error"
	}
	return last
}

func safeTxCallback(fn func() error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("transaction panic: %v", recovered)
		}
	}()
	return fn()
}

// GORMTxFromContext returns the transaction stored by GORMTxManager.
//
// Extension:
//   - Repository adapters may use this to bind operations to an existing
//     service-layer transaction.
func GORMTxFromContext(ctx context.Context) (*gorm.DB, bool) {
	return repository.GORMTxFromContext(ctx)
}

func retryableTxError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "serialization") ||
		strings.Contains(msg, "deadlock") ||
		strings.Contains(msg, "40001") ||
		strings.Contains(msg, "40p01")
}
