package modulelifecycle

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/irovee/starter-base/moduleops"
)

type PurgeLease struct {
	RunID           string
	EventID         string
	WorkerID        string
	LeaseVersion    int64
	LeaseUntil      time.Time
	Request         PurgeRequest
	ManifestVersion string
	ManifestHash    string
}

type RetentionEvidence struct {
	Reference      string
	Decision       string
	Disposition    string
	DecisionDigest string
	RetainUntil    time.Time
}

type RetentionEvidenceRequest struct {
	Request                       PurgeRequest
	Step                          PurgeStep
	ManifestVersion, ManifestHash string
	SnapshotAnchor                time.Time
}

type RetentionEvidenceProvider interface {
	ResolveRetentionEvidence(context.Context, RetentionEvidenceRequest) (RetentionEvidence, error)
}

type PurgeBatchOutcome struct {
	RunCompleted  bool
	StepCompleted bool
	ProcessedRows int64
	AffectedRows  int64
}

type PurgeExecutionStore interface {
	ClaimPurges(context.Context, string, time.Time, int) ([]PurgeLease, error)
	ExecutePurgeBatch(context.Context, PurgeLease, int, PurgeExecutionDependencies, time.Time) (PurgeBatchOutcome, error)
	FailPurgeBatch(context.Context, PurgeLease, time.Time, time.Time, int, string) error
}

type PurgeExecutionDependencies struct {
	Retention   RetentionEvidenceProvider
	Eligibility *PurgeEligibilityRegistry
}

type PurgeWorkerConfig struct {
	Name         string
	WorkerID     string
	PollInterval time.Duration
	RetryBackoff time.Duration
	ClaimSize    int
	BatchSize    int
	MaxAttempts  int
}

type PurgeWorker struct {
	config       PurgeWorkerConfig
	store        PurgeExecutionStore
	dependencies PurgeExecutionDependencies
	now          func() time.Time
}

func NewPurgeWorker(config PurgeWorkerConfig, store PurgeExecutionStore, dependencies PurgeExecutionDependencies) (*PurgeWorker, error) {
	if strings.TrimSpace(config.Name) == "" || strings.TrimSpace(config.WorkerID) == "" {
		return nil, fmt.Errorf("purge worker name and worker ID are required")
	}
	if config.PollInterval <= 0 || config.RetryBackoff < 0 || config.ClaimSize < 1 || config.ClaimSize > 100 || config.BatchSize < 1 || config.BatchSize > 10000 || config.MaxAttempts < 1 {
		return nil, fmt.Errorf("purge worker intervals, limits, and attempts are invalid")
	}
	if store == nil {
		return nil, fmt.Errorf("purge execution store is required")
	}
	return &PurgeWorker{config: config, store: store, dependencies: dependencies, now: time.Now}, nil
}

func (worker *PurgeWorker) Name() string { return worker.config.Name }

const PurgeJobKey = "base.module-purge.execute"

func (worker *PurgeWorker) JobRegistration() moduleops.JobRegistration {
	return moduleops.JobRegistration{Definition: moduleops.JobDefinition{
		Key: PurgeJobKey, Timeout: max(worker.config.PollInterval*10, time.Minute), Concurrency: moduleops.ConcurrencyForbid,
		Retry:    moduleops.RetryPolicy{MaxAttempts: worker.config.MaxAttempts, Backoff: worker.config.RetryBackoff, MaxBackoff: worker.config.RetryBackoff * 12},
		Schedule: &moduleops.ScheduleDefinition{Cron: "*/10 * * * * *", Timezone: "UTC", Scope: moduleops.ScheduleScopeGlobal, Misfire: moduleops.MisfireRunOnce, Enabled: true},
	}, Handler: worker}
}

func (worker *PurgeWorker) HandleJob(ctx context.Context, _ moduleops.JobLease) error {
	return worker.RunOnce(ctx)
}

func (worker *PurgeWorker) RunOnce(ctx context.Context) error {
	now := worker.now().UTC()
	leases, err := worker.store.ClaimPurges(ctx, worker.config.WorkerID, now, worker.config.ClaimSize)
	if err != nil {
		return fmt.Errorf("claim purge runs: %w", err)
	}
	for _, lease := range leases {
		if _, err := worker.store.ExecutePurgeBatch(ctx, lease, worker.config.BatchSize, worker.dependencies, worker.now().UTC()); err != nil {
			failedAt := worker.now().UTC()
			if failErr := worker.store.FailPurgeBatch(ctx, lease, failedAt, failedAt.Add(worker.config.RetryBackoff), worker.config.MaxAttempts, err.Error()); failErr != nil {
				return fmt.Errorf("record purge batch failure for %s: %w", lease.RunID, failErr)
			}
		}
	}
	return nil
}
