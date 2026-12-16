package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
)

// CWR-092: poison input reaches a governed dead letter.
// CWR-093: replay is exact, audited, and preserves command idempotency.
func TestGovernedDeadLetterReplayIsExactAuditedAndAtomic(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "billing"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	tenantID := "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"
	envelope := events.Envelope{EventID: "event-1", SourceModule: "sales", EventType: "sales.order.accepted", Version: 1, OccurredAt: now, TenantID: tenantID, Data: map[string]any{"order_id": "order-1"}}
	ed, _ := events.Digest(envelope)
	pd, _ := events.PayloadDigest(envelope)
	record := moduleops.DeadLetterRecord{ID: "dead-governed", ModuleName: "billing", ConsumerGroup: "billing-orders", QueueFamily: "billing-orders-v1", TenantID: tenantID, Envelope: envelope, EnvelopeDigest: ed, PayloadDigest: pd, Attempts: 8, ErrorDigest: strings.Repeat("a", 64), ReconciliationEventID: "reconcile-1", FailedAt: now}
	if err := store.RecordDeadLetter(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	command := moduleops.GovernedDeadLetterReplay{DeadLetterReplay: moduleops.DeadLetterReplay{ID: record.ID, ModuleName: "billing", TenantID: tenantID, ActorID: "operator-service", Reason: "verified correction", CorrelationID: "corr-1", ExpectedEnvelopeDigest: ed, CommandID: "command-1"}, ActorType: "service", SourceEvidenceID: "audit-source-1", ExpectedPayloadDigest: pd, ExpectedConsumerGroup: record.ConsumerGroup, ExpectedQueueFamily: record.QueueFamily, OccurredAt: now.Add(time.Second)}
	called := 0
	enqueue := events.HandlerFunc(func(context.Context, events.Envelope) error { called++; return nil })
	failingAudit := moduleops.RecoveryAuditWriterFunc(func(context.Context, moduleops.RecoveryAuditEvidence) error { return errors.New("audit unavailable") })
	if _, err := store.ReplayDeadLetterGoverned(context.Background(), command, enqueue, failingAudit); err == nil {
		t.Fatal("expected Audit rollback")
	}
	var replayCommand string
	pg.DB.Table("event_dead_letters").Select("replay_command_id").Where("id = ?", record.ID).Scan(&replayCommand)
	if replayCommand != "" {
		t.Fatalf("replay committed without Audit: %q", replayCommand)
	}
	var evidence moduleops.RecoveryAuditEvidence
	auditCalls := 0
	audit := moduleops.RecoveryAuditWriterFunc(func(_ context.Context, value moduleops.RecoveryAuditEvidence) error {
		auditCalls++
		evidence = value
		return nil
	})
	firstReceipt, err := store.ReplayDeadLetterGoverned(context.Background(), command, enqueue, audit)
	if err != nil {
		t.Fatal(err)
	}
	if firstReceipt.CommandID != command.CommandID || firstReceipt.DeadLetterID != record.ID || firstReceipt.CorrelationID != command.CorrelationID || !firstReceipt.AcceptedAt.Equal(command.OccurredAt) {
		t.Fatalf("first replay receipt=%#v", firstReceipt)
	}
	if called != 2 || auditCalls != 1 || evidence.ActionID != "command-1" || evidence.QueueFamily != record.QueueFamily {
		t.Fatalf("called=%d audit_calls=%d evidence=%#v", called, auditCalls, evidence)
	}
	command.OccurredAt = command.OccurredAt.Add(time.Hour)
	replayReceipt, err := store.ReplayDeadLetterGoverned(context.Background(), command, enqueue, audit)
	if err != nil {
		t.Fatalf("identical replay: %v", err)
	}
	if replayReceipt != firstReceipt {
		t.Fatalf("identical replay changed receipt: first=%#v replay=%#v", firstReceipt, replayReceipt)
	}
	if called != 2 || auditCalls != 1 {
		t.Fatalf("identical replay repeated effects: enqueue=%d audit=%d", called, auditCalls)
	}
	changes := []struct {
		name string
		edit func(*moduleops.GovernedDeadLetterReplay)
	}{
		{"actor", func(value *moduleops.GovernedDeadLetterReplay) { value.ActorID = "other-service" }},
		{"reason", func(value *moduleops.GovernedDeadLetterReplay) { value.Reason = "changed correction" }},
		{"source evidence", func(value *moduleops.GovernedDeadLetterReplay) { value.SourceEvidenceID = "audit-source-2" }},
		{"correlation", func(value *moduleops.GovernedDeadLetterReplay) { value.CorrelationID = "corr-2" }},
		{"command", func(value *moduleops.GovernedDeadLetterReplay) { value.CommandID = "command-2" }},
		{"envelope digest", func(value *moduleops.GovernedDeadLetterReplay) {
			value.ExpectedEnvelopeDigest = strings.Repeat("b", 64)
		}},
		{"payload digest", func(value *moduleops.GovernedDeadLetterReplay) { value.ExpectedPayloadDigest = strings.Repeat("b", 64) }},
		{"consumer group", func(value *moduleops.GovernedDeadLetterReplay) { value.ExpectedConsumerGroup = "other-group" }},
		{"queue family", func(value *moduleops.GovernedDeadLetterReplay) { value.ExpectedQueueFamily = "other-family" }},
	}
	for _, change := range changes {
		changed := command
		change.edit(&changed)
		if _, replayErr := store.ReplayDeadLetterGoverned(context.Background(), changed, enqueue, audit); !errors.Is(replayErr, moduleops.ErrRecoveryConflict) {
			t.Fatalf("expected %s conflict, got %v", change.name, replayErr)
		}
	}
	if called != 2 || auditCalls != 1 {
		t.Fatalf("changed replay mutated effects: enqueue=%d audit=%d", called, auditCalls)
	}
}

// CWR-090: a downstream Billing entitlement outage retains exact grant evidence for reconciliation.
func TestInspectTerminalOutboxFailureReturnsPersistedEnvelope(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "loyalty"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	tenantID := "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"
	envelope := events.Envelope{EventID: "outbox-1", SourceModule: "loyalty", EventType: "loyalty.reward.granted", Version: 1, OccurredAt: now, TenantID: tenantID, Data: map[string]any{"reward_grant_ref": "grant-1"}}
	if err := store.AddOutbox(context.Background(), moduleops.OutboxRecord{ID: envelope.EventID, AggregateID: "grant-1", Envelope: envelope}); err != nil {
		t.Fatal(err)
	}
	leases, err := store.ClaimOutbox(context.Background(), "worker-1", now.Add(time.Second), 1)
	if err != nil || len(leases) != 1 {
		t.Fatalf("leases=%#v err=%v", leases, err)
	}
	handler := moduleops.OutboxTerminalFailureHandlerFunc(func(_ context.Context, failure moduleops.OutboxTerminalFailure) (moduleops.OutboxRecord, error) {
		reconciliation := events.Envelope{EventID: "reconcile-outbox-1", SourceModule: "loyalty", EventType: "loyalty.reward_entitlement.reconciliation_required", Version: 1, OccurredAt: now.Add(2 * time.Second), TenantID: tenantID}
		return moduleops.OutboxRecord{ID: reconciliation.EventID, AggregateID: failure.AggregateID, Envelope: reconciliation}, nil
	})
	if err := store.MarkOutboxTerminalFailure(context.Background(), leases[0], now.Add(2*time.Second), "provider unavailable", handler); err != nil {
		t.Fatal(err)
	}
	rows, err := store.InspectTerminalOutboxFailures(context.Background(), moduleops.TerminalOutboxFailureQuery{ModuleName: "loyalty", TenantID: tenantID})
	if err != nil || len(rows) != 1 || rows[0].Envelope.EventID != envelope.EventID || rows[0].ReconciliationEventID != "reconcile-outbox-1" {
		t.Fatalf("rows=%#v err=%v", rows, err)
	}
}
