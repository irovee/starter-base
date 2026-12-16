package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/moduleops"
)

func TestOperationsOwnershipAndGovernedControls(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "inventory"})
	if err != nil {
		t.Fatal(err)
	}
	configureTestJobPolicies(t, store, "inventory.reconcile", moduleops.OutboxPublishJobKey)
	now := time.Now().UTC()
	store.now = func() time.Time { return now }
	tenantA, tenantB := uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String()
	schedule := moduleops.RecurringSchedule{Module: "inventory", JobKey: "inventory.reconcile", ScopeType: moduleops.ScheduleScopeTenant, ScopeKey: tenantA, Cron: "* * * * *", Timezone: "UTC", MisfirePolicy: moduleops.MisfireRunOnce, Concurrency: moduleops.ConcurrencyForbid, MaxAttempts: 3, NextRunAt: now.Add(-time.Minute), Timeout: time.Minute, RetryBackoff: time.Second, MaxBackoff: time.Minute}
	if err := store.UpsertSchedule(context.Background(), schedule); err != nil {
		t.Fatal(err)
	}
	rows, err := store.ListOperations(context.Background(), moduleops.OperationQuery{TenantID: tenantA, Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Fatalf("list=%v err=%v", rows, err)
	}
	job := rows[0]
	hidden, err := store.ListOperations(context.Background(), moduleops.OperationQuery{TenantID: tenantB, Limit: 10, Infrastructure: true})
	if err != nil || len(hidden) != 0 {
		t.Fatalf("cross tenant rows=%v err=%v", hidden, err)
	}
	command := moduleops.OperationCommand{ID: uuid.Must(uuid.NewV7()).String(), JobID: job.ID, TenantID: tenantA, ActorID: "operator", Reason: "maintenance", Action: "pause", ExpectedRevision: 1}
	receipt, err := store.ExecuteOperation(context.Background(), command)
	if err != nil || receipt.Revision != 2 {
		t.Fatalf("pause=%v err=%v", receipt, err)
	}
	replay, err := store.ExecuteOperation(context.Background(), command)
	if err != nil || !replay.Duplicate {
		t.Fatalf("replay=%v err=%v", replay, err)
	}
	changed := command
	changed.Reason = "changed"
	if _, err := store.ExecuteOperation(context.Background(), changed); !errors.Is(err, moduleops.ErrOperationConflict) {
		t.Fatalf("changed command error=%v", err)
	}
	if err := store.UpsertSchedule(context.Background(), schedule); err != nil {
		t.Fatal(err)
	}
	cycle, err := store.ClaimAndRenew(context.Background(), "worker-a", now, time.Minute, 1, []string{"inventory.reconcile"}, nil)
	if err != nil || len(cycle.Leases) != 0 {
		t.Fatalf("paused cycle=%v err=%v", cycle, err)
	}
	command.ID = uuid.Must(uuid.NewV7()).String()
	command.Action = "resume"
	command.ExpectedRevision = 2
	if _, err := store.ExecuteOperation(context.Background(), command); err != nil {
		t.Fatal(err)
	}
	rival, err := store.ClaimAndRenew(context.Background(), "worker-b", now.Add(time.Second), time.Minute, 1, []string{"inventory.reconcile"}, nil)
	if err != nil || len(rival.Leases) != 0 {
		t.Fatalf("rival cycle=%v err=%v", rival, err)
	}
	owner, err := store.ClaimAndRenew(context.Background(), "worker-a", now.Add(time.Second), time.Minute, 1, []string{"inventory.reconcile"}, nil)
	if err != nil || len(owner.Leases) != 1 {
		t.Fatalf("owner cycle=%v err=%v", owner, err)
	}
	successor, err := store.ClaimAndRenew(context.Background(), "worker-b", now.Add(2*time.Minute), time.Minute, 1, []string{"inventory.reconcile"}, nil)
	if err != nil || len(successor.Leases) != 1 {
		t.Fatalf("successor cycle=%v err=%v", successor, err)
	}
	if err := store.Complete(context.Background(), owner.Leases[0], now.Add(2*time.Minute)); err == nil {
		t.Fatal("stale owner completed")
	}
	attempts, err := store.ListOperationAttempts(context.Background(), moduleops.OperationQuery{TenantID: tenantA, JobID: job.ID, Limit: 10})
	if err != nil || len(attempts) != 2 {
		t.Fatalf("attempts=%v err=%v", attempts, err)
	}
	var count int64
	if err := pg.DB.Table("background_operation_commands").Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("receipts=%d err=%v", count, err)
	}
	if err := pg.DB.Table("event_outbox").Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("outbox=%d err=%v", count, err)
	}
}
