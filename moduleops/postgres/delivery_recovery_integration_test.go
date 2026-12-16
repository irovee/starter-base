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
	"github.com/irovee/starter-base/repository"
	"github.com/irovee/starter-base/scope"
)

func TestPostgreSQL18AnalyticsAuditTerminalRecoveryEvidence(t *testing.T) {
	pg := dbtest.StartPostgres(t, dbtest.WithDatabase("analytics_audit_transport_recovery"), dbtest.WithPostgresImage("postgres:18-alpine"))
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	pg.ExecSQL(t, `CREATE TABLE recovery_audit_receipts (id text PRIMARY KEY, module_name text NOT NULL, tenant_id uuid NOT NULL, event_id text NOT NULL, created_at timestamptz NOT NULL)`)
	trustedTenant := scope.New().String()
	start := time.Date(2026, 8, 13, 12, 0, 0, 0, time.UTC)
	legs := []struct{ owner, group, family, source, eventType string }{
		{"audit", "audit-events-v1", "analytics.audit.event.recorded.v1", "analytics", "audit.event.recorded"},
		{"analytics", "analytics-audit-acceptance-v1", "audit.audit.event.accepted.v1", "audit", "audit.event.accepted"},
	}
	for _, leg := range legs {
		store, err := NewStore(pg.DB, Config{Module: leg.owner})
		if err != nil {
			t.Fatal(err)
		}
		attempts, err := moduleops.NewDeliveryAttemptAdapter(store)
		if err != nil {
			t.Fatal(err)
		}
		auditWriter := moduleops.DeadLetterRedriveAuditWriterFunc(func(ctx context.Context, evidence moduleops.DeadLetterRedriveAuditEvidence) (string, error) {
			tx, ok := repository.GORMTxFromContext(ctx)
			if !ok {
				return "", errors.New("missing atomic recovery transaction")
			}
			receipt := uuid.Must(uuid.NewV7()).String()
			if err := tx.Exec(`INSERT INTO recovery_audit_receipts (id,module_name,tenant_id,event_id,created_at) VALUES (?,?,?,?,?)`, receipt, leg.owner, evidence.TenantID, evidence.EventID, evidence.FailedAt.UTC()).Error; err != nil {
				return "", err
			}
			return receipt, nil
		})
		redrive, err := moduleops.NewDeterministicRedriveAdapter(moduleops.DeterministicRedriveConfig{ModuleName: leg.owner, ConsumerGroup: leg.group, QueueFamily: leg.family, Store: store, AuditWriter: auditWriter})
		if err != nil {
			t.Fatal(err)
		}
		event := events.Envelope{EventID: uuid.Must(uuid.NewV7()).String(), SourceModule: leg.source, EventType: leg.eventType, Version: 1, TenantID: trustedTenant, OccurredAt: start, Data: map[string]any{"failure_injection": "owner_unavailable"}}
		transport, err := deterministic.New(start, deterministic.FamilyConfig{Name: leg.family, ConsumerGroup: leg.group, Routes: []events.Contract{{SourceModule: leg.source, EventType: leg.eventType, Version: 1}}, VisibilityTimeout: time.Second, MaxReceiveCount: 5, RetryDelays: moduleops.TechnicalRecoveryRetryDelays, AttemptSink: attempts, RedriveSink: redrive})
		if err != nil {
			t.Fatal(err)
		}
		if err := transport.Publish(context.Background(), event); err != nil {
			t.Fatal(err)
		}
		failure := events.HandlerFunc(func(context.Context, events.Envelope) error { return errors.New("deterministic owner unavailable") })
		for attempt := 1; attempt <= 5; attempt++ {
			delivered, err := transport.DeliverOnce(context.Background(), leg.family, failure)
			if err != nil || !delivered {
				t.Fatalf("%s attempt %d delivered=%v err=%v", leg.owner, attempt, delivered, err)
			}
			if err := transport.Advance(moduleops.TechnicalRecoveryRetryDelays[attempt-1]); err != nil {
				t.Fatal(err)
			}
		}
		if delivered, err := transport.DeliverOnce(context.Background(), leg.family, failure); err != nil || delivered {
			t.Fatalf("%s terminal transition delivered=%v err=%v", leg.owner, delivered, err)
		}
		var failed, terminal, dead, receipts int64
		pg.DB.Table("transport_delivery_attempts").Where("module_name=? AND tenant_id=? AND consumer_group=? AND queue_family=? AND event_id=? AND status='FAILED'", leg.owner, trustedTenant, leg.group, leg.family, event.EventID).Count(&failed)
		pg.DB.Table("transport_delivery_attempts").Where("module_name=? AND tenant_id=? AND consumer_group=? AND queue_family=? AND event_id=? AND status='DEAD_LETTERED'", leg.owner, trustedTenant, leg.group, leg.family, event.EventID).Count(&terminal)
		pg.DB.Table("event_dead_letters").Where("module_name=? AND tenant_id=? AND consumer_group=? AND queue_family=?", leg.owner, trustedTenant, leg.group, leg.family).Count(&dead)
		pg.DB.Table("recovery_audit_receipts").Where("module_name=? AND tenant_id=? AND event_id=?", leg.owner, trustedTenant, event.EventID).Count(&receipts)
		if failed != 5 || terminal != 1 || dead != 1 || receipts != 1 {
			t.Fatalf("%s recovery failed=%d terminal=%d dead=%d receipts=%d", leg.owner, failed, terminal, dead, receipts)
		}
		changed := event
		changed.Data = map[string]any{"failure_injection": "changed"}
		if err := store.RecordDeliveryAttempt(context.Background(), deterministic.AttemptEvidence{ConsumerGroup: leg.group, QueueFamily: leg.family, Envelope: changed, Attempt: 5, Status: deterministic.AttemptDeadLettered, LastError: "deterministic owner unavailable", RecordedAt: start.Add(time.Hour)}); !errors.Is(err, moduleops.ErrRecoveryConflict) {
			t.Fatalf("%s changed envelope error=%v", leg.owner, err)
		}
		if err := store.RecordDeliveryAttempt(context.Background(), deterministic.AttemptEvidence{ConsumerGroup: leg.group, QueueFamily: leg.family, Envelope: event, Attempt: 5, Status: deterministic.AttemptDeadLettered, LastError: "deterministic owner unavailable", RecordedAt: start.Add(2 * time.Hour)}); !errors.Is(err, moduleops.ErrRecoveryConflict) {
			t.Fatalf("%s changed timing error=%v", leg.owner, err)
		}
	}
	var routines, triggers int64
	pg.DB.Raw(`SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace LEFT JOIN pg_depend d ON d.classid='pg_proc'::regclass AND d.objid=p.oid AND d.deptype='e' WHERE n.nspname=current_schema() AND d.objid IS NULL`).Scan(&routines)
	pg.DB.Raw(`SELECT count(*) FROM pg_trigger WHERE NOT tgisinternal`).Scan(&triggers)
	if routines != 0 || triggers != 0 {
		t.Fatalf("authored routines=%d triggers=%d", routines, triggers)
	}
}
