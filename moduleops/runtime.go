package moduleops

import (
	"context"
	"fmt"
)

type BackgroundStore interface {
	SchedulerStore
	RecurringScheduleStore
}

// Runtime owns startup reconciliation and the only scheduled-job claim loop
// for one logical service database.
type Runtime struct {
	name       string
	reconciler *ScheduleReconciler
	bindings   []ScheduleScopeBinding
	worker     *Worker
}

func NewRuntime(config WorkerConfig, store BackgroundStore, bindings []ScheduleScopeBinding, registrations ...JobRegistration) (*Runtime, error) {
	if store == nil {
		return nil, fmt.Errorf("background-work store is required")
	}
	definitions, handlers, err := ComposeRegistrations(registrations...)
	if err != nil {
		return nil, err
	}
	if len(definitions) == 0 {
		return nil, fmt.Errorf("at least one background job registration is required")
	}
	reconciler, err := NewScheduleReconciler(config.Module, definitions, store)
	if err != nil {
		return nil, err
	}
	worker, err := NewWorker(config, store, definitions, handlers)
	if err != nil {
		return nil, err
	}
	return &Runtime{name: config.Name, reconciler: reconciler, bindings: append([]ScheduleScopeBinding(nil), bindings...), worker: worker}, nil
}

func (runtime *Runtime) Name() string { return runtime.name }

func (runtime *Runtime) Run(ctx context.Context) error {
	if err := runtime.reconciler.Reconcile(ctx, runtime.bindings); err != nil {
		return fmt.Errorf("reconcile background schedules: %w", err)
	}
	return runtime.worker.Run(ctx)
}
