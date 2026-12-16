package governed

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/irovee/starter-base/moduleops"
)

type transitionFixture struct{ order []string }

func (f *transitionFixture) DeriveIdentity(context.Context) (Identity, error) {
	f.order = append(f.order, "identity")
	return Identity{TenantID: "tenant", ActorID: "actor"}, nil
}
func (f *transitionFixture) AuthorizeTransition(context.Context, Identity, string, string) error {
	f.order = append(f.order, "authorize")
	return nil
}
func (f *transitionFixture) ExecuteIdempotent(ctx context.Context, _ moduleops.IdempotencyRequest, operation moduleops.IdempotencyOperation) (moduleops.IdempotencyResult, error) {
	f.order = append(f.order, "idempotency")
	status, body, err := operation(ctx)
	return moduleops.IdempotencyResult{Status: status, Body: body}, err
}
func (f *transitionFixture) LockAggregate(context.Context, string, string) error {
	f.order = append(f.order, "lock")
	return nil
}
func (f *transitionFixture) WithinTransaction(ctx context.Context, operation func(context.Context) error) error {
	f.order = append(f.order, "transaction")
	return operation(ctx)
}
func (f *transitionFixture) ValidateTransition(context.Context, Identity, int64) error {
	f.order = append(f.order, "validate")
	return nil
}
func (f *transitionFixture) Mutate(context.Context, Identity) (int, json.RawMessage, error) {
	f.order = append(f.order, "mutate")
	return 200, json.RawMessage(`{"ok":true}`), nil
}
func (f *transitionFixture) AppendHistory(context.Context, Identity) error {
	f.order = append(f.order, "history")
	return nil
}
func (f *transitionFixture) AppendOutbox(context.Context, Identity) error {
	f.order = append(f.order, "outbox")
	return nil
}

func TestGovernedTransitionOrder(t *testing.T) {
	f := &transitionFixture{}
	orchestrator, err := NewOrchestrator(f, f, f, f, f)
	if err != nil {
		t.Fatal(err)
	}
	_, err = orchestrator.Execute(context.Background(), Request{Permission: "order.approve", Operation: "order.approve", AggregateID: "order", IdempotencyKey: "key", RequestHash: "hash", ExpectedVersion: 1, ExpiresAt: time.Now().Add(time.Hour)}, f)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"identity", "authorize", "idempotency", "transaction", "lock", "validate", "mutate", "history", "outbox"}
	if len(f.order) != len(want) {
		t.Fatalf("order=%v", f.order)
	}
	for i := range want {
		if f.order[i] != want[i] {
			t.Fatalf("order=%v", f.order)
		}
	}
}
