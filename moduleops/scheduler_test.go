package moduleops

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type schedulerStoreStub struct {
	mu         sync.Mutex
	leases     []JobLease
	completed  []JobLease
	failed     []JobLease
	renewed    map[string]time.Time
	retryAt    *time.Time
	failReason string
	claims     int
}

func (store *schedulerStoreStub) ClaimAndRenew(_ context.Context, _ string, now time.Time, leaseDuration time.Duration, _ int, _ []string, active []JobLease) (ClaimCycle, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.claims++
	result := ClaimCycle{Leases: store.leases, Renewed: map[string]time.Time{}}
	store.leases = nil
	if store.renewed == nil {
		store.renewed = map[string]time.Time{}
	}
	for _, lease := range active {
		until := now.Add(leaseDuration)
		result.Renewed[lease.JobID] = until
		store.renewed[lease.JobID] = until
	}
	return result, nil
}

func TestWorkerUsesOneCycleToRenewAllActiveLeases(t *testing.T) {
	now := time.Now().UTC()
	store := &schedulerStoreStub{leases: []JobLease{
		{JobID: "job-1", RunID: "run-1", WorkerID: "worker-1", Module: "orders", JobKey: "orders.expire", Attempt: 1, LeaseUntil: now.Add(time.Second)},
		{JobID: "job-2", RunID: "run-2", WorkerID: "worker-1", Module: "orders", JobKey: "orders.expire", Attempt: 1, LeaseUntil: now.Add(time.Second)},
	}}
	release := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	worker, err := NewWorker(WorkerConfig{Module: "orders", Name: "orders", WorkerID: "worker-1", PollInterval: 10 * time.Millisecond, LeaseDuration: time.Second, BatchSize: 10, MaxConcurrency: 10}, store,
		[]JobDefinition{testJobDefinition()}, map[string]JobHandler{"orders.expire": jobHandlerFunc(func(context.Context, JobLease) error { <-release; return nil })})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	time.Sleep(35 * time.Millisecond)
	store.mu.Lock()
	claims := store.claims
	renewed := len(store.renewed)
	store.mu.Unlock()
	close(release)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if claims < 2 {
		t.Fatalf("claim-and-renew cycles = %d, want at least 2", claims)
	}
	if renewed != 2 {
		t.Fatalf("leases renewed by shared cycle = %d, want 2", renewed)
	}
}
func (store *schedulerStoreStub) Complete(_ context.Context, lease JobLease, _ time.Time) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.completed = append(store.completed, lease)
	return nil
}
func (store *schedulerStoreStub) Fail(_ context.Context, lease JobLease, _ time.Time, retryAt *time.Time, reason string) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.failed = append(store.failed, lease)
	store.retryAt = retryAt
	store.failReason = reason
	return nil
}

type jobHandlerFunc func(context.Context, JobLease) error

func (handler jobHandlerFunc) HandleJob(ctx context.Context, lease JobLease) error {
	return handler(ctx, lease)
}

func testJobDefinition() JobDefinition {
	return JobDefinition{
		Key: "orders.expire", Timeout: time.Second, Concurrency: ConcurrencyForbid,
		Retry: RetryPolicy{MaxAttempts: 3, Backoff: time.Second, MaxBackoff: 10 * time.Second},
	}
}

func TestWorkerCompletesJob(t *testing.T) {
	store := &schedulerStoreStub{leases: []JobLease{{JobKey: "orders.expire", Attempt: 1}}}
	worker, err := NewWorker(WorkerConfig{Module: "orders", Name: "orders", WorkerID: "worker-1", PollInterval: time.Second, BatchSize: 10}, store,
		[]JobDefinition{testJobDefinition()}, map[string]JobHandler{"orders.expire": jobHandlerFunc(func(context.Context, JobLease) error { return nil })})
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.completed) != 1 || len(store.failed) != 0 {
		t.Fatalf("completed=%d failed=%d", len(store.completed), len(store.failed))
	}
}

func TestWorkerClaimCanBeDisabledWithoutDatabaseCall(t *testing.T) {
	t.Setenv("BACKGROUND_WORK_CLAIM_ENABLED", "false")
	store := &schedulerStoreStub{}
	worker, err := NewWorker(WorkerConfig{Module: "orders", Name: "orders", WorkerID: "worker-1", PollInterval: time.Second, BatchSize: 10}, store,
		[]JobDefinition{testJobDefinition()}, map[string]JobHandler{"orders.expire": jobHandlerFunc(func(context.Context, JobLease) error { return nil })})
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.claims != 0 {
		t.Fatalf("claim calls = %d, want 0", store.claims)
	}
}

func TestWorkerRejectsLeaseNotLongerThanPollInterval(t *testing.T) {
	_, err := NewWorker(WorkerConfig{
		Module: "orders", Name: "orders", WorkerID: "worker-1", PollInterval: time.Second, LeaseDuration: time.Second, BatchSize: 1,
	}, &schedulerStoreStub{}, []JobDefinition{testJobDefinition()}, map[string]JobHandler{
		"orders.expire": jobHandlerFunc(func(context.Context, JobLease) error { return nil }),
	})
	if err == nil {
		t.Fatal("expected negative lease renew interval to be rejected")
	}
}

func TestWorkerFailsExpiredLeaseWithoutCallingHandler(t *testing.T) {
	fixed := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	store := &schedulerStoreStub{leases: []JobLease{{JobKey: "orders.expire", Attempt: 1, LeaseUntil: fixed.Add(-time.Second)}}}
	called := false
	worker, err := NewWorker(WorkerConfig{Module: "orders", Name: "orders", WorkerID: "worker-1", PollInterval: time.Second, BatchSize: 1}, store,
		[]JobDefinition{testJobDefinition()}, map[string]JobHandler{
			"orders.expire": jobHandlerFunc(func(context.Context, JobLease) error { called = true; return nil }),
		})
	if err != nil {
		t.Fatal(err)
	}
	worker.now = func() time.Time { return fixed }
	if err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("expired lease handler was called")
	}
	if len(store.failed) != 1 || store.failReason != "job lease expired before execution" {
		t.Fatalf("failed=%d reason=%q", len(store.failed), store.failReason)
	}
}

func TestWorkerSchedulesRetry(t *testing.T) {
	store := &schedulerStoreStub{leases: []JobLease{{JobKey: "orders.expire", Attempt: 2}}}
	worker, err := NewWorker(WorkerConfig{Module: "orders", Name: "orders", WorkerID: "worker-1", PollInterval: time.Second, BatchSize: 10}, store,
		[]JobDefinition{testJobDefinition()}, map[string]JobHandler{"orders.expire": jobHandlerFunc(func(context.Context, JobLease) error { return errors.New("failed") })})
	if err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	worker.now = func() time.Time { return fixed }
	if err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.retryAt == nil || !store.retryAt.Equal(fixed.Add(2*time.Second)) {
		t.Fatalf("retryAt = %v", store.retryAt)
	}
}

type exactRetryError struct{ at time.Time }

func (e exactRetryError) Error() string      { return "not ready" }
func (e exactRetryError) RetryAt() time.Time { return e.at }

func TestWorkerHonorsExactRetryAtWithinAttemptLimit(t *testing.T) {
	fixed := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	requested := fixed.Add(47 * time.Second)
	store := &schedulerStoreStub{leases: []JobLease{{JobKey: "orders.expire", Attempt: 1}}}
	worker, err := NewWorker(WorkerConfig{Module: "orders", Name: "orders", WorkerID: "worker-1", PollInterval: time.Second, BatchSize: 1}, store,
		[]JobDefinition{testJobDefinition()}, map[string]JobHandler{"orders.expire": jobHandlerFunc(func(context.Context, JobLease) error { return exactRetryError{at: requested} })})
	if err != nil {
		t.Fatal(err)
	}
	worker.now = func() time.Time { return fixed }
	if err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.retryAt == nil || !store.retryAt.Equal(requested) {
		t.Fatalf("retryAt = %v, want %v", store.retryAt, requested)
	}
}

func TestWorkerRejectsStaleExactRetryAtAndUsesPolicy(t *testing.T) {
	fixed := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	got := retryTimeForError(testJobDefinition().Retry, 1, fixed, exactRetryError{at: fixed.Add(-time.Second)})
	if got == nil || !got.Equal(fixed.Add(time.Second)) {
		t.Fatalf("retryAt = %v", got)
	}
}

func TestWorkerStopsRetryAtAttemptLimit(t *testing.T) {
	policy := testJobDefinition().Retry
	if retryAt := retryTime(policy, policy.MaxAttempts, time.Now()); retryAt != nil {
		t.Fatalf("retryTime() = %v, want nil", retryAt)
	}
}
