package postgres

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
)

func TestDeadLetterInspectAndGovernedReplay(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "billing"})
	if err != nil {
		t.Fatal(err)
	}
	tenantID := "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"
	envelope := events.Envelope{EventID: "event-1", SourceModule: "sales", EventType: "sales.order.accepted", Version: 1, OccurredAt: time.Now().UTC(), TenantID: tenantID, Data: map[string]any{"order_id": "order-1"}}
	ed, _ := events.Digest(envelope)
	pd, _ := events.PayloadDigest(envelope)
	record := moduleops.DeadLetterRecord{ID: "dead-1", ModuleName: "billing", ConsumerGroup: "billing-orders", QueueFamily: "billing-orders-v1", TenantID: tenantID, Envelope: envelope, EnvelopeDigest: ed, PayloadDigest: pd, Attempts: 8, ErrorDigest: strings.Repeat("a", 64), ReconciliationEventID: "reconcile-1", FailedAt: time.Now().UTC()}
	if err := store.RecordDeadLetter(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	rows, err := store.InspectDeadLetters(context.Background(), moduleops.DeadLetterQuery{ModuleName: "billing", TenantID: tenantID})
	if err != nil || len(rows) != 1 || rows[0].Envelope.EventID != "event-1" {
		t.Fatalf("rows=%#v err=%v", rows, err)
	}
	called := 0
	cmd := moduleops.DeadLetterReplay{ID: "dead-1", ModuleName: "billing", TenantID: tenantID, ActorID: "operator", Reason: "verified consumer correction", CorrelationID: "corr-1", ExpectedEnvelopeDigest: ed, CommandID: "command-1"}
	h := events.HandlerFunc(func(_ context.Context, e events.Envelope) error {
		called++
		if e.EventID != "event-1" {
			t.Fatalf("event=%#v", e)
		}
		return nil
	})
	if err := store.ReplayDeadLetter(context.Background(), cmd, h); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplayDeadLetter(context.Background(), cmd, h); err != nil {
		t.Fatal(err)
	}
	if called != 1 {
		t.Fatalf("replay calls=%d", called)
	}
	cmd.CommandID = "command-2"
	if err := store.ReplayDeadLetter(context.Background(), cmd, h); err == nil {
		t.Fatal("expected changed replay command rejection")
	}
}
