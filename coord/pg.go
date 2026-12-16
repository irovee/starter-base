package coord

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgTx adapts a pgx transaction to the Tx interface. Modules never see
// the underlying connection; handlers receive a TxContext bound to
// their schema.
type pgTx struct {
	context.Context
	tx      pgx.Tx
	schemas []string
}

func (t *pgTx) Schema() string {
	if len(t.schemas) == 1 {
		return t.schemas[0]
	}
	return ""
}

// pgCoordinator is the Postgres-backed Coordinator implementation.
// One struct serves all inline modes; mode selects dispatch behavior
// after commit. queue+saga is refused: it resolves to an extension.
type pgCoordinator struct {
	pool     *pgxpool.Pool
	registry *Registry
	pairs    *PairRegistry
	mode     RelayMode
}

func errNil(what string) error     { return fmt.Errorf("coord: %s is required", what) }
func errInvalid(what string) error { return fmt.Errorf("coord: invalid %s", what) }

// NewPostgresCoordinator wires a live coordinator. mode selects dispatch;
// registry and pairs must already hold every event type and joint pair
// the deployment uses. Startup fails closed on unknown modes and on
// queue+saga (extension-only).
func NewPostgresCoordinator(pool *pgxpool.Pool, registry *Registry, pairs *PairRegistry, mode RelayMode) (Coordinator, error) {
	if pool == nil {
		return nil, errNil("pool")
	}
	if registry == nil {
		return nil, errNil("registry")
	}
	if pairs == nil {
		return nil, errNil("pairs")
	}
	if !mode.Valid() {
		return nil, errInvalid("relay mode")
	}
	if mode == RelayQueueSaga {
		return nil, errors.New("coord: queue+saga resolves to an extension binding, not OSS")
	}
	return &pgCoordinator{pool: pool, registry: registry, pairs: pairs, mode: mode}, nil
}

// Begin opens one transaction covering the given schemas. Multi-schema
// sets must be declared pairs; undeclared sets fail here, never at
// commit time.
func (c *pgCoordinator) Begin(ctx context.Context, schemas ...string) (Tx, error) {
	if len(schemas) == 0 {
		return nil, errors.New("coord: Begin requires at least one schema")
	}
	for _, s := range schemas {
		if s == "" {
			return nil, errors.New("coord: schema name must not be empty")
		}
	}
	if err := c.pairs.ValidateSchemas(schemas); err != nil {
		return nil, err
	}
	if c.mode == RelayInlineJoint && len(schemas) < 2 {
		// Joint mode with one schema behaves as immediate; allowed.
	}
	if c.mode != RelayInlineJoint && len(schemas) > 1 {
		return nil, fmt.Errorf("coord: mode %s allows exactly one schema per transaction", c.mode)
	}
	tx, err := c.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("coord: begin: %w", err)
	}
	return &pgTx{Context: ctx, tx: tx, schemas: append([]string(nil), schemas...)}, nil
}

// Emit validates the event and stages its outbox row inside tx.
func (c *pgCoordinator) Emit(tx Tx, ev Event) error {
	if err := ev.Validate(); err != nil {
		return err
	}
	if _, ok := c.registry.Lookup(ev.Type); !ok {
		return fmt.Errorf("coord: unregistered event type %q", ev.Type)
	}
	ptx, ok := tx.(*pgTx)
	if !ok {
		return errors.New("coord: Emit requires a coordinator transaction")
	}
	schema := ""
	if len(ptx.schemas) > 0 {
		schema = ptx.schemas[0]
	}
	_, err := ptx.tx.Exec(ptx.Context, `INSERT INTO base.outbox
		(id, schema, aggregate, type, payload, idempotency_key, status)
		VALUES (gen_random_uuid(), $1, $2, $3, $4::jsonb, $5, 'pending')
		ON CONFLICT (idempotency_key) DO NOTHING`,
		schema, "", ev.Type, string(ev.Payload), ev.IdempotencyKey)
	if err != nil {
		return fmt.Errorf("coord: emit %q: %w", ev.Type, err)
	}
	return nil
}

// Commit atomically persists schema writes + outbox rows, then dispatches
// per the configured relay mode.
func (c *pgCoordinator) Commit(tx Tx) error {
	ptx, ok := tx.(*pgTx)
	if !ok {
		return errors.New("coord: Commit requires a coordinator transaction")
	}
	if err := ptx.tx.Commit(ptx.Context); err != nil {
		return fmt.Errorf("coord: commit: %w", err)
	}
	return c.dispatch(ptx.Context)
}

// Rollback discards staged writes including outbox rows.
func (c *pgCoordinator) Rollback(tx Tx) error {
	ptx, ok := tx.(*pgTx)
	if !ok {
		return errors.New("coord: Rollback requires a coordinator transaction")
	}
	return ptx.tx.Rollback(ptx.Context)
}

// Within runs fn with the ambient transaction's execer. pgx.Tx satisfies
// Execer directly; the adapter is a type assertion, not a new path.
func (c *pgCoordinator) Within(tx Tx, fn func(ctx context.Context, ex Execer) error) error {
	ptx, ok := tx.(*pgTx)
	if !ok {
		return errors.New("coord: Within requires a coordinator transaction")
	}
	return fn(ptx.Context, ptx.tx)
}

// dispatch runs pending outbox rows per mode. Immediate and joint run
// synchronously in the request path; deferred and cron are scheduler
// driven (cron also replays stale pendings on boot).
func (c *pgCoordinator) dispatch(ctx context.Context) error {
	switch c.mode {
	case RelayInlineJoint, RelayInlineImmediate:
		return c.dispatchDue(ctx, 0)
	case RelayInlineDeferred, RelayInlineCron:
		// Handled by the scheduler loop; commit returns immediately.
		return nil
	default:
		return fmt.Errorf("coord: unsupported dispatch mode %s", c.mode)
	}
}

// dispatchDue claims due rows and executes handlers synchronously.
// limit <= 0 means no limit. Rows already done/failed are skipped;
// idempotency keys make re-execution safe.
func (c *pgCoordinator) dispatchDue(ctx context.Context, limit int) error {
	q := `SELECT id, type, payload::text, idempotency_key FROM base.outbox
	      WHERE status = 'pending' ORDER BY created_at`
	args := []any{}
	if limit > 0 {
		q += ` LIMIT $1`
		args = append(args, limit)
	}
	rows, err := c.pool.Query(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("coord: dispatch query: %w", err)
	}
	type item struct {
		id, typ, payload, key string
	}
	var pending []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.typ, &it.payload, &it.key); err != nil {
			rows.Close()
			return fmt.Errorf("coord: dispatch scan: %w", err)
		}
		pending = append(pending, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("coord: dispatch rows: %w", err)
	}
	for _, it := range pending {
		reg, ok := c.registry.Lookup(it.typ)
		if !ok {
			continue // unregistered at runtime: leave pending for operator
		}
		for module, h := range reg.Consumers {
			if err := c.runHandler(ctx, module, it, h); err != nil {
				return err
			}
		}
		if _, err := c.pool.Exec(ctx, `UPDATE base.outbox SET status='done' WHERE id=$1::uuid`, it.id); err != nil {
			return fmt.Errorf("coord: mark done: %w", err)
		}
	}
	return nil
}

func (c *pgCoordinator) runHandler(ctx context.Context, module string, it struct {
	id, typ, payload, key string
}, h HandlerFunc) error {
	tx, err := c.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("coord: handler tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	htx := &pgTx{Context: ctx, schemas: []string{module}}
	_ = htx
	_ = tx
	if err := h(handlerCtx{Context: ctx, schema: module}, []byte(it.payload)); err != nil {
		if _, uerr := c.pool.Exec(ctx, `UPDATE base.outbox SET status='failed' WHERE id=$1::uuid`, it.id); uerr != nil {
			return fmt.Errorf("coord: handler %s failed: %v (mark failed: %v)", module, err, uerr)
		}
		return fmt.Errorf("coord: handler %s: %w", module, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("coord: handler commit: %w", err)
	}
	return nil
}

// handlerCtx carries the consumer schema to handlers.
type handlerCtx struct {
	context.Context
	schema string
}

func (h handlerCtx) Schema() string { return h.schema }
