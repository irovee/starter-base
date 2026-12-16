package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/events/deterministic"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/scope"
)

func TestDeterministicRedrivePersistsAuditAtomicallyAndIdempotently(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "billing"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	tenantID := scope.New().String()
	envelope := events.Envelope{EventID: uuid.Must(uuid.NewV7()).String(), SourceModule: "sales", EventType: "sales.order.billing_requested", Version: 1, OccurredAt: now, TenantID: tenantID, CorrelationID: uuid.Must(uuid.NewV7()).String(), Data: map[string]any{"order_ref": "order-1"}}
	crash := true
	auditCalls := 0
	auditWriter := moduleops.DeadLetterRedriveAuditWriterFunc(func(txctx context.Context, evidence moduleops.DeadLetterRedriveAuditEvidence) (string, error) {
		auditCalls++
		auditID, err := deterministicUUIDv7(evidence.FailedAt, "billing/"+evidence.DeadLetterID+"/redrive-audit")
		if err != nil {
			return "", err
		}
		auditEnvelope := events.Envelope{EventID: auditID.String(), SourceModule: "billing", EventType: "billing.delivery.reconciliation_required", Version: 1, OccurredAt: evidence.FailedAt, TenantID: evidence.TenantID.String(), CorrelationID: evidence.CorrelationID, CausationID: evidence.EventID, Data: map[string]any{"dead_letter_id": evidence.DeadLetterID, "attempts": evidence.Attempts, "queue_family": evidence.QueueFamily, "error_digest": evidence.ErrorDigest}}
		if err := store.AddOutbox(txctx, moduleops.OutboxRecord{ID: auditID.String(), AggregateID: evidence.DeadLetterID, Envelope: auditEnvelope}); err != nil {
			return "", err
		}
		if crash {
			crash = false
			return "", errors.New("simulated crash after Audit write")
		}
		return auditID.String(), nil
	})
	adapter, err := moduleops.NewDeterministicRedriveAdapter(moduleops.DeterministicRedriveConfig{ModuleName: "billing", ConsumerGroup: "billing-sales-orders", QueueFamily: "billing-sales-orders-v1", Store: store, AuditWriter: auditWriter})
	if err != nil {
		t.Fatal(err)
	}
	evidence := deterministic.RedriveEvidence{QueueFamily: "billing-sales-orders-v1", Envelope: envelope, ReceiveCount: 3, LastError: "owner unavailable", FailedAt: now.Add(time.Second)}
	if err := adapter.RecordRedrive(context.Background(), evidence); err == nil {
		t.Fatal("expected transaction rollback")
	}
	var deadLetters, audits int64
	pg.DB.Table("event_dead_letters").Count(&deadLetters)
	pg.DB.Table("event_outbox").Where("event_type = ?", "billing.delivery.reconciliation_required").Count(&audits)
	if deadLetters != 0 || audits != 0 {
		t.Fatalf("rollback dead_letters=%d audits=%d", deadLetters, audits)
	}
	if err := adapter.RecordRedrive(context.Background(), evidence); err != nil {
		t.Fatal(err)
	}
	if err := adapter.RecordRedrive(context.Background(), evidence); err != nil {
		t.Fatalf("idempotent redrive: %v", err)
	}
	pg.DB.Table("event_dead_letters").Count(&deadLetters)
	pg.DB.Table("event_outbox").Where("event_type = ?", "billing.delivery.reconciliation_required").Count(&audits)
	if deadLetters != 1 || audits != 1 || auditCalls != 2 {
		t.Fatalf("committed dead_letters=%d audits=%d audit_calls=%d", deadLetters, audits, auditCalls)
	}
	rows, err := store.InspectDeadLetters(context.Background(), moduleops.DeadLetterQuery{ModuleName: "billing", TenantID: tenantID})
	if err != nil || len(rows) != 1 || rows[0].Attempts != 3 || rows[0].QueueFamily != evidence.QueueFamily || rows[0].ErrorDigest != moduleops.DigestTerminalError(evidence.LastError) {
		t.Fatalf("persisted redrive rows=%#v err=%v", rows, err)
	}
	conflict := evidence
	conflict.LastError = "changed failure"
	if err := adapter.RecordRedrive(context.Background(), conflict); !errors.Is(err, moduleops.ErrRecoveryConflict) {
		t.Fatalf("changed redrive error=%v", err)
	}
}
