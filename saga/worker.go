package saga

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/irovee/starter-base/entityflow"
	"github.com/irovee/starter-base/moduleops"
)

type WorkerConfig struct {
	ID           string
	PollInterval time.Duration
	LeaseTTL     time.Duration
}

type Worker struct {
	store    Store
	registry *Registry
	config   WorkerConfig
	now      func() time.Time
}

const AdvanceJobKey = "base.saga.advance"

type backgroundStore interface {
	BackgroundScheduler() (moduleops.SchedulerStore, moduleops.RecurringScheduleStore, string, error)
}

func NewWorker(store Store, registry *Registry, config WorkerConfig) (*Worker, error) {
	if store == nil || registry == nil || config.ID == "" {
		return nil, fmt.Errorf("saga store, registry, and worker ID are required")
	}
	if config.PollInterval <= 0 {
		config.PollInterval = time.Second
	}
	if config.LeaseTTL <= 0 {
		config.LeaseTTL = 30 * time.Second
	}
	return &Worker{store: store, registry: registry, config: config, now: func() time.Time { return time.Now().UTC() }}, nil
}

func (w *Worker) Name() string { return "saga-worker-" + w.config.ID }

func (w *Worker) JobRegistration() moduleops.JobRegistration {
	return moduleops.JobRegistration{Definition: moduleops.JobDefinition{
		Key: AdvanceJobKey, Timeout: w.config.LeaseTTL, Concurrency: moduleops.ConcurrencyForbid,
		Retry:    moduleops.RetryPolicy{MaxAttempts: 8, Backoff: time.Second, MaxBackoff: time.Minute},
		Schedule: &moduleops.ScheduleDefinition{Cron: "*/1 * * * * *", Timezone: "UTC", Scope: moduleops.ScheduleScopeGlobal, Misfire: moduleops.MisfireRunOnce, Enabled: true},
	}, Handler: w}
}

func (w *Worker) Run(ctx context.Context) error {
	provider, ok := w.store.(backgroundStore)
	if !ok {
		return fmt.Errorf("saga store does not support unified background work")
	}
	schedulerStore, scheduleStore, module, err := provider.BackgroundScheduler()
	if err != nil {
		return err
	}
	definition := moduleops.JobDefinition{
		Key: AdvanceJobKey, Timeout: w.config.LeaseTTL, Concurrency: moduleops.ConcurrencyForbid,
		Retry:    moduleops.RetryPolicy{MaxAttempts: 8, Backoff: time.Second, MaxBackoff: time.Minute},
		Schedule: &moduleops.ScheduleDefinition{Cron: "*/1 * * * * *", Timezone: "UTC", Scope: moduleops.ScheduleScopeGlobal, Misfire: moduleops.MisfireRunOnce, Enabled: true},
	}
	reconciler, err := moduleops.NewScheduleReconciler(module, []moduleops.JobDefinition{definition}, scheduleStore)
	if err != nil {
		return err
	}
	if err := reconciler.Reconcile(ctx, nil); err != nil {
		return err
	}
	worker, err := moduleops.NewWorker(moduleops.WorkerConfig{
		Module: module, Name: w.Name(), WorkerID: w.config.ID, PollInterval: time.Second,
		LeaseDuration: w.config.LeaseTTL, BatchSize: 1, MaxConcurrency: 1,
	}, schedulerStore, []moduleops.JobDefinition{definition}, map[string]moduleops.JobHandler{AdvanceJobKey: w})
	if err != nil {
		return err
	}
	return worker.Run(ctx)
}

func (w *Worker) HandleJob(ctx context.Context, _ moduleops.JobLease) error {
	err := w.RunOnce(ctx)
	if errors.Is(err, ErrNoWork) {
		return nil
	}
	return err
}

func (w *Worker) RunOnce(ctx context.Context) error {
	now := w.now()
	work, err := w.store.Claim(ctx, ClaimOptions{WorkerID: w.config.ID, LeaseTTL: w.config.LeaseTTL, Now: now}, w.registry)
	if err != nil {
		return err
	}
	handler, ok := w.registry.Handler(work.Step.Handler)
	if !ok {
		return w.store.Fail(ctx, work, "saga.handler_missing", "registered handler is unavailable", now)
	}
	stepCtx := StepContext{RunID: work.Run.ID, RunRevision: work.Run.Revision, TenantID: work.Run.TenantID, BusinessKey: work.Run.BusinessKey, EntityLinks: append([]entityflow.EntityLink(nil), work.Run.EntityLinks...), StepKey: work.Step.Key, Attempt: work.Attempt, IdempotencyKey: fmt.Sprintf("saga:%s:%s:%s", work.Run.ID, work.Step.Key, work.Kind), Input: work.Run.Input, PriorResults: work.PriorResults, Signal: work.Signal}
	callCtx := entityflow.WithExecution(ctx, entityflow.Execution{Kind: entityflow.ExecutionKindSagaStep, WorkflowID: fmt.Sprintf("%s@%d/%s", work.Run.DefinitionName, work.Run.DefinitionVersion, work.Step.Key), ExecutionID: work.Run.ID})
	callCtx = entityflow.WithEntityLinks(callCtx, work.EntityLinks)
	cancel := func() {}
	if work.Step.Timeout > 0 {
		callCtx, cancel = context.WithTimeout(callCtx, work.Step.Timeout)
	}
	defer cancel()
	if work.Kind == WorkCompensate {
		err = handler.Compensate(callCtx, stepCtx)
		if err == nil {
			return w.store.CompleteCompensation(ctx, work, now)
		}
		if shouldRetry(work.Step, work.Attempt, err) {
			return w.store.Retry(ctx, work, "saga.compensation_failed", err.Error(), nextAttemptAt(work.Step, work.Attempt, now), now)
		}
		return w.store.FailCompensation(ctx, work, "saga.compensation_failed", err.Error(), now)
	}
	outcome, err := handler.Execute(callCtx, stepCtx)
	if err == nil && outcome.ExternalWait != nil {
		if validateErr := outcome.ExternalWait.Validate(now); validateErr != nil {
			return w.store.Fail(ctx, work, "saga.external_wait_invalid", validateErr.Error(), now)
		}
		return w.store.WaitExternal(ctx, work, *outcome.ExternalWait, now)
	}
	if err == nil && outcome.WaitEvent != "" {
		return w.store.Wait(ctx, work, outcome.WaitEvent, outcome.CorrelationKey, now)
	}
	if err == nil {
		if outcome.Records != nil || len(outcome.EntityLinks) > 0 {
			store, ok := w.store.(RecordCompletionStore)
			if !ok {
				return fmt.Errorf("saga store does not support atomic completion evidence")
			}
			if err := entityflow.ValidateEntityLinks(outcome.EntityLinks); err != nil {
				return w.store.Fail(ctx, work, "saga.entity_links_invalid", err.Error(), now)
			}
			return store.CompleteWithRecords(ctx, work, outcome.Output, outcome.Records, outcome.EntityLinks, now)
		}
		return w.store.Complete(ctx, work, outcome.Output, now)
	}
	if shouldRetry(work.Step, work.Attempt, err) {
		return w.store.Retry(ctx, work, "saga.step_failed", err.Error(), nextAttemptAt(work.Step, work.Attempt, now), now)
	}
	return w.store.Fail(ctx, work, "saga.step_failed", err.Error(), now)
}

func shouldRetry(step StepDefinition, attempt int, err error) bool {
	var permanent PermanentError
	if errors.As(err, &permanent) {
		return false
	}
	max := step.MaxAttempts
	if max <= 0 {
		max = 8
	}
	return attempt < max
}

func nextAttemptAt(step StepDefinition, attempt int, now time.Time) time.Time {
	delays := step.RetryBackoff
	if len(delays) == 0 {
		delays = []time.Duration{time.Second, 5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute, time.Hour}
	}
	index := attempt - 1
	if index < 0 {
		index = 0
	}
	if index >= len(delays) {
		index = len(delays) - 1
	}
	return now.Add(delays[index])
}
