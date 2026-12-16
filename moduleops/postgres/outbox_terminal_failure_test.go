package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/scope"
)

func terminalFailureStore(t *testing.T) (*Store, *dbtest.PostgresDB) {
	t.Helper()
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "sales", LeaseDuration: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	return store, pg
}

func addAndClaimTerminalEvent(t *testing.T, store *Store, tenantID string, eventType, aggregateID string, at time.Time) moduleops.OutboxLease {
	t.Helper()
	eventID := uuid.Must(uuid.NewV7()).String()
	err := store.AddOutbox(context.Background(), moduleops.OutboxRecord{ID: eventID, AggregateID: aggregateID, AvailableAt: at, Envelope: events.Envelope{EventID: eventID, EventType: eventType, Version: 1, OccurredAt: at, TenantID: tenantID, SourceModule: "sales"}})
	if err != nil {
		t.Fatal(err)
	}
	leases, err := store.ClaimOutbox(context.Background(), "worker-1", at.Add(time.Second), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(leases) != 1 {
		t.Fatalf("claimed %d outbox leases, want 1", len(leases))
	}
	return leases[0]
}

func terminalEventHandler(eventType string) moduleops.OutboxTerminalFailureHandler {
	return moduleops.OutboxTerminalFailureHandlerFunc(func(_ context.Context, failure moduleops.OutboxTerminalFailure) (moduleops.OutboxRecord, error) {
		eventID, err := deterministicUUIDv7(failure.FailedAt, "test/"+failure.OutboxID+"/terminal")
		if err != nil {
			return moduleops.OutboxRecord{}, err
		}
		return moduleops.OutboxRecord{ID: eventID.String(), AggregateID: failure.AggregateID, AvailableAt: failure.FailedAt, Envelope: events.Envelope{EventID: eventID.String(), EventType: eventType, Version: 1, OccurredAt: failure.FailedAt, TenantID: failure.TenantID.String(), CausationID: failure.EventID, SourceModule: "sales", Data: map[string]any{"evidence_id": failure.EvidenceID, "error_digest": failure.ErrorDigest}}}, nil
	})
}

func TestTerminalFailurePersistsEvidenceAndReconciliationAtomically(t *testing.T) {
	store, pg := terminalFailureStore(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	tenantID := scope.New().String()
	lease := addAndClaimTerminalEvent(t, store, tenantID, "sales.order.confirmed", "order-1", now)
	if err := store.MarkOutboxTerminalFailure(context.Background(), lease, now.Add(2*time.Second), "provider unavailable", terminalEventHandler("sales.order.reconciliation_failed")); err != nil {
		t.Fatal(err)
	}
	var dead, evidence, reconciliation int64
	pg.DB.Table("event_outbox").Where("id = ? AND tenant_id = ? AND status = 'dead_lettered'", lease.ID, tenantID).Count(&dead)
	pg.DB.Table("outbox_terminal_failures").Where("outbox_id = ? AND tenant_id = ? AND error_digest = ?", lease.ID, tenantID, moduleops.DigestTerminalError("provider unavailable")).Count(&evidence)
	pg.DB.Table("event_outbox").Where("event_type = ? AND tenant_id = ? AND status = 'pending'", "sales.order.reconciliation_failed", tenantID).Count(&reconciliation)
	if dead != 1 || evidence != 1 || reconciliation != 1 {
		t.Fatalf("dead=%d evidence=%d reconciliation=%d", dead, evidence, reconciliation)
	}
	if err := store.MarkOutboxTerminalFailure(context.Background(), lease, now.Add(2*time.Second), "provider unavailable", terminalEventHandler("sales.order.reconciliation_failed")); err != nil {
		t.Fatalf("idempotent duplicate failed: %v", err)
	}
	pg.DB.Table("outbox_terminal_failures").Where("outbox_id = ?", lease.ID).Count(&evidence)
	pg.DB.Table("event_outbox").Where("event_type = ?", "sales.order.reconciliation_failed").Count(&reconciliation)
	if evidence != 1 || reconciliation != 1 {
		t.Fatalf("duplicate created rows: evidence=%d reconciliation=%d", evidence, reconciliation)
	}
}

func TestTerminalFailureCallbackErrorRollsBackAndTenantConflictFails(t *testing.T) {
	store, pg := terminalFailureStore(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	tenantID := scope.New().String()
	lease := addAndClaimTerminalEvent(t, store, tenantID, "sales.order.confirmed", "order-2", now)
	crash := moduleops.OutboxTerminalFailureHandlerFunc(func(context.Context, moduleops.OutboxTerminalFailure) (moduleops.OutboxRecord, error) {
		return moduleops.OutboxRecord{}, errors.New("callback crash")
	})
	if err := store.MarkOutboxTerminalFailure(context.Background(), lease, now.Add(2*time.Second), "provider unavailable", crash); err == nil {
		t.Fatal("expected callback crash")
	}
	var publishing, evidence, reconciliation int64
	pg.DB.Table("event_outbox").Where("id = ? AND status = 'publishing'", lease.ID).Count(&publishing)
	pg.DB.Table("outbox_terminal_failures").Where("outbox_id = ?", lease.ID).Count(&evidence)
	pg.DB.Table("event_outbox").Where("event_type = ?", "sales.order.reconciliation_failed").Count(&reconciliation)
	if publishing != 1 || evidence != 0 || reconciliation != 0 {
		t.Fatalf("callback rollback failed: publishing=%d evidence=%d reconciliation=%d", publishing, evidence, reconciliation)
	}
	if err := store.MarkOutboxTerminalFailure(context.Background(), lease, now.Add(2*time.Second), "provider unavailable", terminalEventHandler("sales.order.reconciliation_failed")); err != nil {
		t.Fatal(err)
	}
	conflict := lease
	conflict.Envelope.TenantID = scope.New().String()
	if err := store.MarkOutboxTerminalFailure(context.Background(), conflict, now.Add(2*time.Second), "provider unavailable", terminalEventHandler("sales.order.reconciliation_failed")); err == nil {
		t.Fatal("expected tenant-conflicting terminal replay to fail")
	}
}
