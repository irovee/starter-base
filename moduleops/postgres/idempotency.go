package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/moduleops"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type idempotencyRow struct {
	ID             string
	RequestHash    string
	ResponseStatus *int
	ResponseJSON   []byte
	State          string
	ExpiresAt      time.Time
}

func (store *Store) ExecuteIdempotent(ctx context.Context, request moduleops.IdempotencyRequest, operation moduleops.IdempotencyOperation) (moduleops.IdempotencyResult, error) {
	if operation == nil {
		return moduleops.IdempotencyResult{}, fmt.Errorf("idempotency operation callback is required")
	}
	now := store.now().UTC()
	if err := request.Validate(now); err != nil {
		return moduleops.IdempotencyResult{}, err
	}
	request.Operation = strings.TrimSpace(request.Operation)
	request.Key = strings.TrimSpace(request.Key)
	request.RequestHash = strings.TrimSpace(request.RequestHash)
	request.TenantID = strings.TrimSpace(request.TenantID)
	var result moduleops.IdempotencyResult
	err := store.withTx(ctx, func(txContext context.Context, tx *gorm.DB) error {
		lockNamespace := store.module + ":" + request.TenantID
		lockKey := request.Operation + ":" + request.Key
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?), hashtext(?))", lockNamespace, lockKey).Error; err != nil {
			return fmt.Errorf("lock idempotency key: %w", err)
		}
		var row idempotencyRow
		err := tx.Table("idempotency_keys").Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("module_name = ? AND tenant_id = ? AND operation = ? AND idempotency_key = ?", store.module, request.TenantID, request.Operation, request.Key).
			Take(&row).Error
		switch {
		case err == nil:
			if row.RequestHash != request.RequestHash {
				return moduleops.ErrIdempotencyConflict
			}
			if row.ExpiresAt.After(now) && row.State == "complete" && row.ResponseStatus != nil {
				result = moduleops.IdempotencyResult{Status: *row.ResponseStatus, Body: append(json.RawMessage(nil), row.ResponseJSON...), Replayed: true}
				return nil
			}
			if row.ExpiresAt.After(now) && row.State == "pending" {
				return moduleops.ErrIdempotencyInProgress
			}
			if err := tx.Table("idempotency_keys").Where("id = ?", row.ID).Delete(nil).Error; err != nil {
				return fmt.Errorf("delete expired idempotency key: %w", err)
			}
		case errors.Is(err, gorm.ErrRecordNotFound):
		case err != nil:
			return fmt.Errorf("load idempotency key: %w", err)
		}
		row.ID = uuid.Must(uuid.NewV7()).String()
		if err := tx.Exec(`
			INSERT INTO idempotency_keys (
				id, module_name, tenant_id, operation, idempotency_key, request_hash,
				state, expires_at, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?)`,
			row.ID, store.module, request.TenantID, request.Operation, request.Key, request.RequestHash,
			request.ExpiresAt.UTC(), now, now,
		).Error; err != nil {
			return fmt.Errorf("reserve idempotency key: %w", err)
		}
		status, body, err := operation(txContext)
		if err != nil {
			return err
		}
		if status < 100 || status > 599 {
			return fmt.Errorf("idempotency response status must be a valid HTTP status")
		}
		if len(body) > 0 && !json.Valid(body) {
			return fmt.Errorf("idempotency response body must be valid JSON")
		}
		bodyValue := any(nil)
		if len(body) > 0 {
			bodyValue = string(body)
		}
		update := tx.Table("idempotency_keys").Where("id = ? AND state = 'pending'", row.ID).Updates(map[string]any{
			"response_status": status, "response_json": bodyValue, "state": "complete", "updated_at": store.now().UTC(),
		})
		if update.Error != nil {
			return fmt.Errorf("complete idempotency key: %w", update.Error)
		}
		if update.RowsAffected != 1 {
			return fmt.Errorf("complete idempotency key: reservation is no longer owned")
		}
		result = moduleops.IdempotencyResult{Status: status, Body: append(json.RawMessage(nil), body...)}
		return nil
	})
	return result, err
}
