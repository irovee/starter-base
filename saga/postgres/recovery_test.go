package postgres

import (
	"testing"
	"time"

	"github.com/irovee/starter-base/saga"
)

func TestRecoveryTransitionAllowsOnlyDueInternalWork(t *testing.T) {
	now := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
	if step, run, err := recoveryTransition(runRow{Status: string(saga.RunRunning)}, stepRow{Status: string(saga.StepRetry), WorkKind: string(saga.WorkExecute), AvailableAt: now}, now); err != nil || step != saga.StepRetry || run != saga.RunRunning {
		t.Fatalf("due retry transition = %q %q %v", step, run, err)
	}
	if step, run, err := recoveryTransition(runRow{Status: string(saga.RunManualIntervention)}, stepRow{Status: string(saga.StepFailed), WorkKind: string(saga.WorkCompensate), AvailableAt: now}, now); err != nil || step != saga.StepCompensating || run != saga.RunCompensating {
		t.Fatalf("failed compensation transition = %q %q %v", step, run, err)
	}
	if step, run, err := recoveryTransition(runRow{Status: string(saga.RunFailed)}, stepRow{Status: string(saga.StepFailed), WorkKind: string(saga.WorkExecute), Attempt: 8, MaxAttempts: 8, AvailableAt: now}, now); err != nil || step != saga.StepRetry || run != saga.RunRunning {
		t.Fatalf("exhausted forward transition = %q %q %v", step, run, err)
	}
	if step, run, err := recoveryTransition(runRow{Status: string(saga.RunFailed)}, stepRow{Status: string(saga.StepFailed), WorkKind: string(saga.WorkExecute), Attempt: 1, MaxAttempts: 8, AvailableAt: now}, now); err != nil || step != saga.StepRetry || run != saga.RunRunning {
		t.Fatalf("permanent early forward transition = %q %q %v", step, run, err)
	}
}

func TestRecoveryTransitionRejectsExternalWaitAndFutureRetry(t *testing.T) {
	now := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
	for _, step := range []stepRow{
		{Status: string(saga.StepWaitingExternal), WorkKind: string(saga.WorkExecute), AvailableAt: now},
		{Status: string(saga.StepRetry), WorkKind: string(saga.WorkExecute), AvailableAt: now.Add(time.Minute)},
	} {
		if _, _, err := recoveryTransition(runRow{Status: string(saga.RunFailed)}, step, now); err == nil {
			t.Fatalf("unsafe recovery accepted step %+v", step)
		}
	}
}
