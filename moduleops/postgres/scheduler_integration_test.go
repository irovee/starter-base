package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
)

func TestClaimAndRenewReturnsMixedCycle(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "inventory"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	eligibleKeys := []string{"inventory.first", "inventory.second"}
	configureTestJobPolicies(t, store, "inventory.first", "inventory.second", "inventory.excluded")
	for _, key := range append(append([]string{}, eligibleKeys...), "inventory.excluded") {
		err := store.UpsertSchedule(context.Background(), moduleops.RecurringSchedule{
			Module: "inventory", JobKey: key, ScopeType: moduleops.ScheduleScopeGlobal,
			Cron: "* * * * *", Timezone: "UTC", MisfirePolicy: moduleops.MisfireRunOnce,
			Concurrency: moduleops.ConcurrencyForbid, MaxAttempts: 3, NextRunAt: now.Add(-time.Minute),
			Timeout: time.Minute, RetryBackoff: time.Second, MaxBackoff: time.Minute,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	first, err := store.ClaimAndRenew(context.Background(), "worker-1", now, time.Minute, 1, eligibleKeys, nil)
	if err != nil || len(first.Leases) != 1 {
		t.Fatalf("first cycle leases=%d err=%v", len(first.Leases), err)
	}
	if first.Leases[0].JobKey == "inventory.excluded" {
		t.Fatal("claim ignored the eligible job-key filter")
	}
	second, err := store.ClaimAndRenew(context.Background(), "worker-1", now.Add(time.Second), time.Minute, 1, eligibleKeys, first.Leases)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Leases) != 1 || len(second.Renewed) != 1 {
		t.Fatalf("mixed cycle claimed=%d renewed=%d", len(second.Leases), len(second.Renewed))
	}
	if _, ok := second.Renewed[first.Leases[0].JobID]; !ok {
		t.Fatal("mixed cycle did not renew the active lease")
	}
	if second.Leases[0].JobKey == "inventory.excluded" {
		t.Fatal("mixed cycle ignored the eligible job-key filter")
	}
}

func TestUpsertScheduleRevivesTerminalRecurringJob(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "billing"})
	if err != nil {
		t.Fatal(err)
	}
	configureTestJobPolicies(t, store, "base.saga.advance")
	now := time.Now().UTC()
	schedule := moduleops.RecurringSchedule{
		Module: "billing", JobKey: "base.saga.advance", ScopeType: moduleops.ScheduleScopeGlobal,
		Cron: "*/1 * * * * *", Timezone: "UTC", MisfirePolicy: moduleops.MisfireRunOnce,
		Concurrency: moduleops.ConcurrencyForbid, MaxAttempts: 1, NextRunAt: now.Add(-time.Second),
		Timeout: time.Minute, RetryBackoff: time.Second, MaxBackoff: time.Minute,
	}
	if err := store.UpsertSchedule(context.Background(), schedule); err != nil {
		t.Fatal(err)
	}
	cycle, err := store.ClaimAndRenew(context.Background(), "stale-worker", now, time.Minute, 1, []string{schedule.JobKey}, nil)
	if err != nil || len(cycle.Leases) != 1 {
		t.Fatalf("claim leases=%d err=%v", len(cycle.Leases), err)
	}
	if err := store.Fail(context.Background(), cycle.Leases[0], now.Add(time.Second), nil, "handler was not registered"); err != nil {
		t.Fatal(err)
	}
	schedule.NextRunAt = now.Add(2 * time.Second)
	if err := store.UpsertSchedule(context.Background(), schedule); err != nil {
		t.Fatal(err)
	}
	var row scheduledJobRow
	if err := pg.DB.Table("scheduled_jobs").Where("module_name = ? AND job_key = ?", schedule.Module, schedule.JobKey).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != "pending" || row.Attempts != 0 || !row.NextRunAt.Equal(schedule.NextRunAt) {
		t.Fatalf("reconciled status=%q attempts=%d next=%s", row.Status, row.Attempts, row.NextRunAt)
	}
}

func TestOutboxWriteEnqueuesUnifiedPublicationJob(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "billing"})
	if err != nil {
		t.Fatal(err)
	}
	configureTestJobPolicies(t, store, moduleops.OutboxPublishJobKey)
	if _, err := store.ClaimAndRenew(context.Background(), "worker-1", time.Now().UTC(), time.Minute, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	tenantID := "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"
	record := moduleops.OutboxRecord{ID: "event-1", Envelope: events.Envelope{
		EventID: "event-1", SourceModule: "billing", EventType: "billing.fixture.created", Version: 1,
		TenantID: tenantID, OccurredAt: time.Now().UTC(), Data: map[string]any{"ok": true},
	}}
	if err := store.AddOutbox(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	cycle, err := store.ClaimAndRenew(context.Background(), "worker-1", time.Now().UTC(), time.Minute, 1, nil, nil)
	if err != nil || len(cycle.Leases) != 1 {
		t.Fatalf("leases=%d err=%v", len(cycle.Leases), err)
	}
	if cycle.Leases[0].JobKey != moduleops.OutboxPublishJobKey {
		t.Fatalf("job key=%q", cycle.Leases[0].JobKey)
	}
	published := false
	dispatcher, err := moduleops.NewOutboxDispatcher(moduleops.OutboxDispatcherConfig{
		Name: "billing-outbox", WorkerID: "worker-1", PollInterval: time.Second,
		RetryBackoff: time.Second, BatchSize: 1, MaxAttempts: 8,
	}, store, events.PublisherFunc(func(_ context.Context, envelope events.Envelope) error {
		published = envelope.EventID == "event-1"
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := dispatcher.HandleJob(context.Background(), cycle.Leases[0]); err != nil {
		t.Fatal(err)
	}
	if !published {
		t.Fatal("unified outbox handler did not publish the referenced event")
	}
}

func TestOutboxWriteSupportsExplicitTenantlessEnvelope(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "auth"})
	if err != nil {
		t.Fatal(err)
	}
	configureTestJobPolicies(t, store, moduleops.OutboxPublishJobKey)
	record := moduleops.OutboxRecord{ID: "app-audit-1", Envelope: events.Envelope{
		EventID: "app-audit-1", SourceModule: "auth", EventType: "audit.event.recorded", Version: 1,
		OccurredAt: time.Now().UTC(), Data: map[string]any{"context": "application"},
	}}
	if err := store.AddOutbox(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	var row struct {
		TenantID *string
		Scope    string `gorm:"column:scope_type"`
	}
	if err := pg.DB.Table("event_outbox AS o").
		Select("o.tenant_id, j.scope_type").
		Joins("JOIN scheduled_jobs AS j ON j.idempotency_key = o.id").
		Where("o.id = ?", record.ID).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.TenantID != nil || row.Scope != "global" {
		t.Fatalf("tenant=%v scope=%q", row.TenantID, row.Scope)
	}
}

func TestRecurringJobSurvivesCumulativeSuccessesBeyondMaxAttempts(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "auth"})
	if err != nil {
		t.Fatal(err)
	}
	const key = "auth.partner-onboarding.approval.v4"
	configureTestJobPolicies(t, store, key)
	now := time.Now().UTC()
	if err := store.UpsertSchedule(context.Background(), moduleops.RecurringSchedule{
		Module: "auth", JobKey: key, ScopeType: moduleops.ScheduleScopeGlobal,
		Cron: "*/10 * * * * *", Timezone: "UTC", MisfirePolicy: moduleops.MisfireRunOnce,
		Concurrency: moduleops.ConcurrencyForbid, MaxAttempts: 3, NextRunAt: now.Add(-time.Minute),
		Timeout: time.Minute, RetryBackoff: time.Second, MaxBackoff: time.Minute,
	}); err != nil {
		t.Fatal(err)
	}
	// MaxAttempts bounds one activation's retries, not lifetime successes.
	// Complete five consecutive activations, then prove the next claim still
	// issues attempt 1 instead of exhausting the job from run history.
	for i := 0; i < 5; i++ {
		cycle, err := store.ClaimAndRenew(context.Background(), "worker-1", now.Add(time.Duration(i)*time.Minute), time.Minute, 1, []string{key}, nil)
		if err != nil || len(cycle.Leases) != 1 {
			t.Fatalf("activation %d leases=%d err=%v", i, len(cycle.Leases), err)
		}
		if cycle.Leases[0].Attempt != 1 {
			t.Fatalf("activation %d attempt=%d, want 1", i, cycle.Leases[0].Attempt)
		}
		if err := store.Complete(context.Background(), cycle.Leases[0], now.Add(time.Duration(i)*time.Minute).Add(time.Second)); err != nil {
			t.Fatalf("activation %d complete err=%v", i, err)
		}
	}
	cycle, err := store.ClaimAndRenew(context.Background(), "worker-1", now.Add(10*time.Minute), time.Minute, 1, []string{key}, nil)
	if err != nil || len(cycle.Leases) != 1 {
		t.Fatalf("post-history claim leases=%d err=%v", len(cycle.Leases), err)
	}
	var row scheduledJobRow
	if err := pg.DB.Table("scheduled_jobs").Where("module_name = ? AND job_key = ?", "auth", key).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status == "failed" {
		t.Fatal("recurring job exhausted from completed-run history")
	}
}
