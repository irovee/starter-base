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

func configureTestJobPolicies(t *testing.T, s *Store, keys ...string) {
	t.Helper()
	policies := make([]moduleops.JobPolicy, 0, len(keys))
	for _, key := range keys {
		policies = append(policies, moduleops.JobPolicy{Key: key, Availability: moduleops.JobRegistered})
	}
	if err := s.ConfigureJobCatalog(policies); err != nil {
		t.Fatal(err)
	}
}

func TestAvailabilityEnforcesSeparateStoresAndHeldRecovery(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	owner, err := NewStore(pg.DB, Config{Module: "site"})
	if err != nil {
		t.Fatal(err)
	}
	api, err := NewStore(pg.DB, Config{Module: "site"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	key := "site.export.build"
	job := moduleops.OneOffJob{Module: "site", JobKey: key, TenantID: uuid.Must(uuid.NewV7()).String(), OperationID: uuid.Must(uuid.NewV7()).String(), IdempotencyKey: "request", PayloadDigest: "digest", Payload: []byte(`{}`), AvailableAt: now, MaxAttempts: 3}
	if _, err := api.EnqueueOneOff(ctx, job); !errors.Is(err, moduleops.ErrJobUnavailable) {
		t.Fatalf("unreconciled enqueue=%v", err)
	}
	configureTestJobPolicies(t, owner, key, moduleops.OutboxPublishJobKey)
	if _, err := owner.ClaimAndRenew(ctx, "owner", now, time.Minute, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	receipt, err := api.EnqueueOneOff(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	disabled := []moduleops.JobPolicy{{Key: key, Availability: moduleops.JobUnavailable, ReasonCode: "job.not_implemented", Reason: "No handler exists."}, {Key: moduleops.OutboxPublishJobKey, Availability: moduleops.JobRegistered}}
	if err := owner.ConfigureJobCatalog(disabled); err != nil {
		t.Fatal(err)
	}
	if cycle, err := owner.ClaimAndRenew(ctx, "owner", now.Add(time.Second), time.Minute, 1, []string{key}, nil); err != nil || len(cycle.Leases) != 0 {
		t.Fatalf("disabled claim=%+v %v", cycle, err)
	}
	if _, err := api.EnqueueOneOff(ctx, job); !errors.Is(err, moduleops.ErrJobUnavailable) {
		t.Fatalf("disabled enqueue=%v", err)
	}
	// A stale runtime materializing a recurring row must not bypass the hold.
	if err := api.UpsertSchedule(ctx, moduleops.RecurringSchedule{Module: "site", JobKey: key, ScopeType: moduleops.ScheduleScopeGlobal, Cron: "* * * * *", Timezone: "UTC", MisfirePolicy: moduleops.MisfireRunOnce, Concurrency: moduleops.ConcurrencyForbid, MaxAttempts: 3, NextRunAt: now.Add(-time.Minute), Timeout: time.Minute, RetryBackoff: time.Second, MaxBackoff: time.Minute}); err != nil {
		t.Fatal(err)
	}
	rows, err := api.ListOperations(ctx, moduleops.OperationQuery{TenantID: job.TenantID, JobID: receipt.JobID, Limit: 1})
	if err != nil || len(rows) != 1 || !rows[0].ExecutionHeld {
		t.Fatalf("held rows=%+v %v", rows, err)
	}
	command := moduleops.OperationCommand{ID: uuid.Must(uuid.NewV7()).String(), JobID: receipt.JobID, TenantID: job.TenantID, ActorID: "operator", Reason: "recover implementation", ExpectedRevision: rows[0].Revision, Action: "resume"}
	if _, err := api.ExecuteOperation(ctx, command); !errors.Is(err, moduleops.ErrJobUnavailable) {
		t.Fatalf("disabled resume=%v", err)
	}
	configureTestJobPolicies(t, owner, key, moduleops.OutboxPublishJobKey)
	if cycle, err := owner.ClaimAndRenew(ctx, "owner", now.Add(2*time.Second), time.Minute, 1, []string{key}, nil); err != nil || len(cycle.Leases) != 0 {
		t.Fatalf("restored policy released held work: %+v %v", cycle, err)
	}
	if _, err := api.ExecuteOperation(ctx, command); err != nil {
		t.Fatal(err)
	}
	if replay, err := api.ExecuteOperation(ctx, command); err != nil || !replay.Duplicate {
		t.Fatalf("replay=%+v %v", replay, err)
	}
	cycle, err := owner.ClaimAndRenew(ctx, "owner", now.Add(3*time.Second), time.Minute, 1, []string{key}, nil)
	if err != nil || len(cycle.Leases) != 1 {
		t.Fatalf("recovered claim=%+v %v", cycle, err)
	}
	// A non-owner with another declaration cannot change policy or steal work.
	if err := api.ConfigureJobCatalog(disabled); err != nil {
		t.Fatal(err)
	}
	if cycle, err := api.ClaimAndRenew(ctx, "rival", now.Add(4*time.Second), time.Minute, 1, nil, nil); err != nil || len(cycle.Leases) != 0 {
		t.Fatalf("rival=%+v %v", cycle, err)
	}
	policies, err := api.ListJobPolicies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, policy := range policies {
		if policy.Key == key && policy.Availability != moduleops.JobRegistered {
			t.Fatal("rival overwrote owner policy")
		}
	}
	// On lease expiry, the next owner publishes its own policy atomically.
	if result, err := api.ClaimAndRenew(ctx, "rival", now.Add(2*time.Minute), time.Minute, 1, []string{key}, nil); err != nil || len(result.Leases) != 0 {
		t.Fatalf("takeover=%+v %v", result, err)
	}
	policies, err = api.ListJobPolicies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range policies {
		if p.Key == key && p.Availability != moduleops.JobUnavailable {
			t.Fatal("takeover did not publish new policy")
		}
	}
	var generation int64
	if err := pg.DB.Table("background_worker_owners").Select("generation").Where("module_name=?", "site").Scan(&generation).Error; err != nil || generation != 2 {
		t.Fatalf("generation=%d %v", generation, err)
	}

}
