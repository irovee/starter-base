package moduleops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrIdempotencyConflict   = errors.New("idempotency key was reused with a different request")
	ErrIdempotencyInProgress = errors.New("idempotent operation is already in progress")
)

type IdempotencyRequest struct {
	TenantID    string
	Operation   string
	Key         string
	RequestHash string
	ExpiresAt   time.Time
}

type IdempotencyResult struct {
	Status   int
	Body     json.RawMessage
	Replayed bool
}

type IdempotencyOperation func(context.Context) (int, json.RawMessage, error)

type IdempotencyStore interface {
	ExecuteIdempotent(context.Context, IdempotencyRequest, IdempotencyOperation) (IdempotencyResult, error)
}

func (request IdempotencyRequest) Validate(now time.Time) error {
	if strings.TrimSpace(request.Operation) == "" {
		return fmt.Errorf("idempotency operation is required")
	}
	if strings.TrimSpace(request.Key) == "" {
		return fmt.Errorf("idempotency key is required")
	}
	if strings.TrimSpace(request.RequestHash) == "" {
		return fmt.Errorf("idempotency request hash is required")
	}
	if !request.ExpiresAt.After(now) {
		return fmt.Errorf("idempotency expiry must be in the future")
	}
	return nil
}
