package coord

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// Event is a cross-module intent declared by a use-case. The coordinator
// validates it, persists it to base.outbox inside the origin transaction,
// and dispatches it per the configured relay mode.
type Event struct {
	// Type is the registered event type, e.g. "sales.order.placed".
	Type string
	// Payload is the event body. It must carry everything handlers need;
	// handlers may not join back across schemas.
	Payload []byte
	// IdempotencyKey makes re-delivery a no-op. Mandatory, never empty.
	IdempotencyKey string
	// Saga declares steps + compensations for closed queue+saga execution.
	// Inert in OSS inline modes but always validated.
	Saga *SagaDefinition
}

// SagaStep is one step of a cross-module saga with its compensation.
type SagaStep struct {
	// Key uniquely identifies the step within the saga.
	Key string
	// Handler is the registered handler name that executes the step.
	Handler string
	// Compensate is the registered handler name that undoes the step.
	// Empty means the step is not compensatable and the saga is invalid.
	Compensate string
}

// SagaDefinition versions with the use-case that declares it.
type SagaDefinition struct {
	// Version of the saga definition. Handlers resolve against it.
	Version int
	// Steps in execution order.
	Steps []SagaStep
}

// Validate enforces coordinator invariants on an event before it may be
// emitted. A use-case with an uncompensatable step is not shippable.
func (e Event) Validate() error {
	if e.Type == "" {
		return fmt.Errorf("coord: event type is required")
	}
	if len(e.Payload) == 0 {
		return fmt.Errorf("coord: event %q payload is required", e.Type)
	}
	if e.IdempotencyKey == "" {
		return fmt.Errorf("coord: event %q idempotency key is required", e.Type)
	}
	if e.Saga != nil {
		if e.Saga.Version <= 0 {
			return fmt.Errorf("coord: event %q saga version must be positive", e.Type)
		}
		if len(e.Saga.Steps) == 0 {
			return fmt.Errorf("coord: event %q saga must declare at least one step", e.Type)
		}
		for _, s := range e.Saga.Steps {
			if s.Key == "" || s.Handler == "" {
				return fmt.Errorf("coord: event %q saga step requires key and handler", e.Type)
			}
			if s.Compensate == "" {
				return fmt.Errorf("coord: event %q saga step %q is uncompensatable: not shippable", e.Type, s.Key)
			}
		}
	}
	return nil
}

// Tx is the coordinator transaction handle. Implementations wrap the
// underlying database transaction; modules never touch it directly.
type Tx interface {
	context.Context
}

// TxRunner runs fn inside the ambient transaction. The coordinator
// passes a pgx-compatible handle; modules use it only through the
// generated store's Execer parameter. This is the sole sanctioned
// path for writes: Begin → Within (store calls) + Emit → Commit.
type TxRunner interface {
	Within(tx Tx, fn func(ctx context.Context, ex Execer) error) error
}

// Execer abstracts tx and pool for INSERTs/UPDATEs inside the ambient
// transaction. pgx.Tx and pgxpool.Pool satisfy it directly; the
// generated store programs to this interface, never to pgx.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Coordinator is the sole owner of cross-module transactions. Modules
// call Begin → Emit → Commit and nothing else.
type Coordinator interface {
	// Begin opens one transaction covering the given schemas. Every
	// schema pair must be declared; undeclared pairs fail here.
	Begin(ctx context.Context, schemas ...string) (Tx, error)
	// Emit validates the event and stages its outbox row in tx.
	Emit(tx Tx, ev Event) error
	// Commit atomically persists schema writes + outbox rows, then
	// dispatches per the configured relay mode.
	Commit(tx Tx) error
	// Rollback discards staged writes including outbox rows.
	Rollback(tx Tx) error
}
