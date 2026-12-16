package moduleops

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type countingScheduledWorker struct{ runs int }

func (worker *countingScheduledWorker) Run(context.Context) error {
	worker.runs++
	return nil
}

func TestScheduledWorkerServiceManualModeDoesNotPoll(t *testing.T) {
	t.Setenv("AUTOMATION_MODE", "manual")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	worker := &countingScheduledWorker{}
	service, err := NewScheduledWorkerService("manual-scheduler", recordingReconciler{calls: &[]string{}}, nil, worker)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if worker.runs != 0 {
		t.Fatalf("manual mode started worker %d times", worker.runs)
	}
}

type recordingReconciler struct {
	calls *[]string
	err   error
}

func (reconciler recordingReconciler) Reconcile(context.Context, []ScheduleScopeBinding) error {
	*reconciler.calls = append(*reconciler.calls, "reconcile")
	return reconciler.err
}

type recordingWorker struct {
	calls *[]string
}

func (worker recordingWorker) Run(context.Context) error {
	*worker.calls = append(*worker.calls, "worker")
	return nil
}

func TestScheduledWorkerServiceReconcilesBeforeStartingWorker(t *testing.T) {
	calls := []string{}
	service, err := NewScheduledWorkerService(
		"notification.queue.delivery",
		recordingReconciler{calls: &calls},
		nil,
		recordingWorker{calls: &calls},
	)
	if err != nil {
		t.Fatalf("NewScheduledWorkerService() error = %v", err)
	}
	if err := service.Run(context.Background()); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if want := []string{"reconcile", "worker"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestScheduledWorkerServiceDoesNotStartWorkerWhenReconcileFails(t *testing.T) {
	calls := []string{}
	reconcileErr := errors.New("reconcile failed")
	service, err := NewScheduledWorkerService(
		"notification.queue.delivery",
		recordingReconciler{calls: &calls, err: reconcileErr},
		nil,
		recordingWorker{calls: &calls},
	)
	if err != nil {
		t.Fatalf("NewScheduledWorkerService() error = %v", err)
	}
	if err := service.Run(context.Background()); !errors.Is(err, reconcileErr) {
		t.Fatalf("Run() error = %v, want %v", err, reconcileErr)
	}
	if want := []string{"reconcile"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}
