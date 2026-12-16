// Package governed orchestrates mechanics shared by module-owned lifecycle
// commands without defining module business states or transitions.
package governed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/irovee/starter-base/moduleops"
)

type Identity struct{ TenantID, ActorID string }
type IdentityDeriver interface {
	DeriveIdentity(context.Context) (Identity, error)
}
type Authorizer interface {
	AuthorizeTransition(context.Context, Identity, string, string) error
}
type Locker interface {
	LockAggregate(context.Context, string, string) error
}
type TransactionManager interface {
	WithinTransaction(context.Context, func(context.Context) error) error
}

type Request struct {
	Permission, Operation, AggregateID, IdempotencyKey, RequestHash string
	ExpectedVersion                                                 int64
	ExpiresAt                                                       time.Time
}

type Command interface {
	ValidateTransition(context.Context, Identity, int64) error
	Mutate(context.Context, Identity) (int, json.RawMessage, error)
	AppendHistory(context.Context, Identity) error
	AppendOutbox(context.Context, Identity) error
}

type Orchestrator struct {
	identities   IdentityDeriver
	authorizer   Authorizer
	idempotency  moduleops.IdempotencyStore
	locker       Locker
	transactions TransactionManager
}

func NewOrchestrator(identities IdentityDeriver, authorizer Authorizer, idempotency moduleops.IdempotencyStore, locker Locker, transactions TransactionManager) (*Orchestrator, error) {
	if identities == nil || authorizer == nil || idempotency == nil || locker == nil || transactions == nil {
		return nil, errors.New("governed transition dependencies are required")
	}
	return &Orchestrator{identities: identities, authorizer: authorizer, idempotency: idempotency, locker: locker, transactions: transactions}, nil
}

func (orchestrator *Orchestrator) Execute(ctx context.Context, request Request, command Command) (moduleops.IdempotencyResult, error) {
	if command == nil || strings.TrimSpace(request.Permission) == "" || strings.TrimSpace(request.Operation) == "" || strings.TrimSpace(request.AggregateID) == "" || request.ExpectedVersion < 0 {
		return moduleops.IdempotencyResult{}, errors.New("governed transition command, permission, operation, aggregate, and non-negative expected version are required")
	}
	identity, err := orchestrator.identities.DeriveIdentity(ctx)
	if err != nil || strings.TrimSpace(identity.TenantID) == "" || strings.TrimSpace(identity.ActorID) == "" {
		return moduleops.IdempotencyResult{}, fmt.Errorf("derive governed transition identity: %w", err)
	}
	if err := orchestrator.authorizer.AuthorizeTransition(ctx, identity, request.Permission, request.AggregateID); err != nil {
		return moduleops.IdempotencyResult{}, fmt.Errorf("authorize governed transition: %w", err)
	}
	return orchestrator.idempotency.ExecuteIdempotent(ctx, moduleops.IdempotencyRequest{TenantID: identity.TenantID, Operation: request.Operation, Key: request.IdempotencyKey, RequestHash: request.RequestHash, ExpiresAt: request.ExpiresAt}, func(operationContext context.Context) (status int, body json.RawMessage, resultErr error) {
		resultErr = orchestrator.transactions.WithinTransaction(operationContext, func(txContext context.Context) error {
			if err := orchestrator.locker.LockAggregate(txContext, identity.TenantID, request.AggregateID); err != nil {
				return err
			}
			if err := command.ValidateTransition(txContext, identity, request.ExpectedVersion); err != nil {
				return err
			}
			status, body, err = command.Mutate(txContext, identity)
			if err != nil {
				return err
			}
			if err := command.AppendHistory(txContext, identity); err != nil {
				return err
			}
			return command.AppendOutbox(txContext, identity)
		})
		return status, body, resultErr
	})
}
