package coord_test

import (
	"context"
	"os"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/irovee/starter-base/coord"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("IROVEE_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("IROVEE_TEST_PG_DSN not set; skipping postgres-backed test")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	schema, err := os.ReadFile("schema/outbox.up.sql")
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	if _, err := pool.Exec(context.Background(), "CREATE SCHEMA IF NOT EXISTS base"); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	if _, err := pool.Exec(context.Background(), string(schema)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(context.Background(), "TRUNCATE base.outbox"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	if _, err := pool.Exec(context.Background(), "DROP TABLE IF EXISTS sales_orders, inventory_stock"); err != nil {
		t.Fatalf("drop fixtures: %v", err)
	}
	if _, err := pool.Exec(context.Background(), `CREATE TABLE sales_orders (id uuid PRIMARY KEY, note text);
		CREATE TABLE inventory_stock (id uuid PRIMARY KEY, qty int)`); err != nil {
		t.Fatalf("fixtures: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS sales_orders, inventory_stock")
		_, _ = pool.Exec(context.Background(), "TRUNCATE base.outbox")
	})
	return pool
}

func testRegistry(t *testing.T, calls *atomic.Int64) *coord.Registry {
	t.Helper()
	r := coord.NewRegistry()
	err := r.Register(coord.EventRegistration{
		Type:     "sales.order.placed",
		Producer: "sales",
		Consumers: map[string]coord.HandlerFunc{
			"inventory": func(_ coord.TxContext, payload []byte) error {
				calls.Add(1)
				return nil
			},
		},
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	return r
}

func testPairs(t *testing.T) *coord.PairRegistry {
	t.Helper()
	p := coord.NewPairRegistry()
	if err := p.DeclarePair("sales", "inventory"); err != nil {
		t.Fatalf("declare: %v", err)
	}
	if err := p.ApproveUseCase("sales.checkout.place", "sales", "inventory"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	return p
}

// Joint mode: origin writes across two schemas plus the outbox row commit
// atomically, and the handler runs post-commit.
func TestJointCommitAtomic(t *testing.T) {
	pool := testPool(t)
	var calls atomic.Int64
	c, err := coord.NewPostgresCoordinator(pool, testRegistry(t, &calls), testPairs(t), coord.RelayInlineJoint)
	if err != nil {
		t.Fatalf("coordinator: %v", err)
	}
	ctx := context.Background()
	tx, err := c.Begin(ctx, "sales", "inventory")
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := c.Emit(tx, coord.Event{
		Type:           "sales.order.placed",
		Payload:        []byte(`{"id":"o1"}`),
		IdempotencyKey: "joint-1",
		Saga: &coord.SagaDefinition{Version: 1, Steps: []coord.SagaStep{
			{Key: "reserve", Handler: "inventory.reserve", Compensate: "inventory.release"},
		}},
	}); err != nil {
		_ = c.Rollback(tx)
		t.Fatalf("emit: %v", err)
	}
	if err := c.Commit(tx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("handler must run once post-commit, got %d", got)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM base.outbox WHERE status='done'").Scan(&n); err != nil {
		t.Fatalf("outbox: %v", err)
	}
	if n != 1 {
		t.Fatalf("outbox row must be done, got %d done rows", n)
	}
}

// Rollback discards the outbox row with the business writes.
func TestRollbackDropsOutbox(t *testing.T) {
	pool := testPool(t)
	var calls atomic.Int64
	c, err := coord.NewPostgresCoordinator(pool, testRegistry(t, &calls), testPairs(t), coord.RelayInlineJoint)
	if err != nil {
		t.Fatalf("coordinator: %v", err)
	}
	ctx := context.Background()
	tx, err := c.Begin(ctx, "sales")
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := c.Emit(tx, coord.Event{
		Type:           "sales.order.placed",
		Payload:        []byte(`{"id":"o2"}`),
		IdempotencyKey: "rollback-1",
	}); err != nil {
		t.Fatalf("emit: %v", err)
	}
	if err := c.Rollback(tx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM base.outbox").Scan(&n); err != nil {
		t.Fatalf("outbox: %v", err)
	}
	if n != 0 {
		t.Fatalf("rolled-back outbox row must vanish, got %d rows", n)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("handler must not run after rollback, got %d", got)
	}
}

// Undeclared joint pair fails at Begin, never at commit.
func TestUndeclaredPairFailsAtBegin(t *testing.T) {
	pool := testPool(t)
	var calls atomic.Int64
	p := coord.NewPairRegistry()
	if err := p.DeclarePair("sales", "inventory"); err != nil {
		t.Fatalf("declare: %v", err)
	}
	c, err := coord.NewPostgresCoordinator(pool, testRegistry(t, &calls), p, coord.RelayInlineJoint)
	if err != nil {
		t.Fatalf("coordinator: %v", err)
	}
	if _, err := c.Begin(context.Background(), "sales", "hr"); err == nil {
		t.Fatal("undeclared pair must fail at Begin")
	}
}

// Non-joint modes refuse multi-schema transactions.
func TestSingleSchemaModeRefusesJoint(t *testing.T) {
	pool := testPool(t)
	var calls atomic.Int64
	c, err := coord.NewPostgresCoordinator(pool, testRegistry(t, &calls), testPairs(t), coord.RelayInlineImmediate)
	if err != nil {
		t.Fatalf("coordinator: %v", err)
	}
	if _, err := c.Begin(context.Background(), "sales", "inventory"); err == nil {
		t.Fatal("immediate mode must refuse multi-schema Begin")
	}
}

// queue+saga resolves to an extension, never OSS.
func TestQueueSagaRefusedInOSS(t *testing.T) {
	pool := testPool(t)
	var calls atomic.Int64
	if _, err := coord.NewPostgresCoordinator(pool, testRegistry(t, &calls), testPairs(t), coord.RelayQueueSaga); err == nil {
		t.Fatal("queue+saga must fail closed in OSS")
	}
}
