package moduleops

import (
	"context"
	"fmt"
	"os"
	"strings"
)

type ScheduleReconcileRunner interface {
	Reconcile(context.Context, []ScheduleScopeBinding) error
}

type ScheduledWorkerRunner interface {
	Run(context.Context) error
}

// ScheduledWorkerService reconciles declarative schedules before polling for
// durable jobs. A reconciliation error prevents the worker from starting.
type ScheduledWorkerService struct {
	name       string
	reconciler ScheduleReconcileRunner
	bindings   []ScheduleScopeBinding
	worker     ScheduledWorkerRunner
}

func NewScheduledWorkerService(name string, reconciler ScheduleReconcileRunner, bindings []ScheduleScopeBinding, worker ScheduledWorkerRunner) (*ScheduledWorkerService, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("scheduled worker service name is required")
	}
	if reconciler == nil {
		return nil, fmt.Errorf("schedule reconciler is required")
	}
	if worker == nil {
		return nil, fmt.Errorf("scheduled worker is required")
	}
	return &ScheduledWorkerService{name: name, reconciler: reconciler, bindings: append([]ScheduleScopeBinding(nil), bindings...), worker: worker}, nil
}

func (service *ScheduledWorkerService) Name() string {
	if service == nil {
		return ""
	}
	return service.name
}

func (service *ScheduledWorkerService) Run(ctx context.Context) error {
	if service == nil {
		return fmt.Errorf("scheduled worker service is nil")
	}
	if err := service.reconciler.Reconcile(ctx, service.bindings); err != nil {
		return fmt.Errorf("reconcile %s schedules: %w", service.name, err)
	}
	if !AutomaticSchedulingEnabled() {
		<-ctx.Done()
		return nil
	}
	if err := service.worker.Run(ctx); err != nil {
		return fmt.Errorf("run %s worker: %w", service.name, err)
	}
	return nil
}

func DefaultWorkerID(module string) string {
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		host = strings.TrimSpace(module)
	}
	if host == "" {
		host = "module"
	}
	return fmt.Sprintf("%s-%d", host, os.Getpid())
}
