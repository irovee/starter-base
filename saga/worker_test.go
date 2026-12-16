package saga

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/irovee/starter-base/entityflow"
)

func TestWorkerCompletesAndWaits(t *testing.T) {
	for _, tc := range []struct {
		name    string
		outcome Outcome
		want    string
	}{{"complete", Outcome{Output: json.RawMessage(`{"ok":true}`)}, "complete"}, {"wait", Outcome{WaitEvent: "payment.captured", CorrelationKey: "payment-1"}, "wait"}} {
		t.Run(tc.name, func(t *testing.T) {
			store := &workerStore{work: testWork()}
			registry := NewRegistry()
			_ = registry.RegisterHandler("handler", HandlerFuncs{ExecuteFunc: func(context.Context, StepContext) (Outcome, error) { return tc.outcome, nil }})
			worker, _ := NewWorker(store, registry, WorkerConfig{ID: "worker-1"})
			if err := worker.RunOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			if store.action != tc.want {
				t.Fatalf("action=%q want=%q", store.action, tc.want)
			}
		})
	}
}

func TestWorkerPropagatesRunRevision(t *testing.T) {
	store := &workerStore{work: testWork()}
	store.work.Run.Revision = 41
	registry := NewRegistry()
	var revision int64
	_ = registry.RegisterHandler("handler", HandlerFuncs{ExecuteFunc: func(_ context.Context, step StepContext) (Outcome, error) {
		revision = step.RunRevision
		return Outcome{}, nil
	}})
	worker, _ := NewWorker(store, registry, WorkerConfig{ID: "worker-1"})
	if err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if revision != 41 {
		t.Fatalf("run revision=%d want=41", revision)
	}
}

func TestWorkerBindsSagaEntityAndExecutionContextThroughTimeout(t *testing.T) {
	store := &workerStore{work: testWork()}
	store.work.Run.DefinitionName = "billing.partner-provisioning"
	store.work.Run.DefinitionVersion = 1
	store.work.Run.EntityLinks = []entityflow.EntityLink{{EntityType: "billing.partner_checkout", EntityID: "checkout-1", Relation: "primary"}}
	store.work.EntityLinks = append([]entityflow.EntityLink(nil), store.work.Run.EntityLinks...)
	store.work.Step.Timeout = time.Second
	registry := NewRegistry()
	var execution entityflow.Execution
	var links []entityflow.EntityLink
	_ = registry.RegisterHandler("handler", HandlerFuncs{ExecuteFunc: func(ctx context.Context, _ StepContext) (Outcome, error) {
		execution, _ = entityflow.ExecutionFromContext(ctx)
		links = entityflow.EntityLinksFromContext(ctx)
		return Outcome{}, nil
	}})
	worker, _ := NewWorker(store, registry, WorkerConfig{ID: "worker-1"})
	if err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if execution.Kind != entityflow.ExecutionKindSagaStep || execution.ExecutionID != "run-1" || execution.WorkflowID != "billing.partner-provisioning@1/step" {
		t.Fatalf("saga execution context=%+v", execution)
	}
	if len(links) != 1 || links[0] != store.work.Run.EntityLinks[0] {
		t.Fatalf("saga entity links=%+v", links)
	}
}

func TestWorkerRetriesAndPermanentlyFails(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{{"retry", errors.New("temporary"), "retry"}, {"permanent", PermanentError{Err: errors.New("invalid")}, "fail"}} {
		t.Run(tc.name, func(t *testing.T) {
			store := &workerStore{work: testWork()}
			registry := NewRegistry()
			_ = registry.RegisterHandler("handler", HandlerFuncs{ExecuteFunc: func(context.Context, StepContext) (Outcome, error) { return Outcome{}, tc.err }})
			worker, _ := NewWorker(store, registry, WorkerConfig{ID: "worker-1"})
			if err := worker.RunOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			if store.action != tc.want {
				t.Fatalf("action=%q", store.action)
			}
		})
	}
}

func testWork() Work {
	return Work{Run: Run{ID: "run-1", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"}, Step: StepDefinition{Key: "step", Handler: "handler", MaxAttempts: 3}, Kind: WorkExecute, Attempt: 1, LeaseOwner: "worker-1"}
}

type workerStore struct {
	work   Work
	action string
}

func (s *workerStore) Start(context.Context, Run, Definition) (Run, bool, error) {
	return Run{}, false, nil
}
func (s *workerStore) Get(context.Context, string, string) (Run, error) { return Run{}, nil }
func (s *workerStore) Claim(context.Context, ClaimOptions, *Registry) (Work, error) {
	return s.work, nil
}
func (s *workerStore) Complete(context.Context, Work, json.RawMessage, time.Time) error {
	s.action = "complete"
	return nil
}
func (s *workerStore) Wait(context.Context, Work, string, string, time.Time) error {
	s.action = "wait"
	return nil
}
func (s *workerStore) WaitExternal(context.Context, Work, ExternalWait, time.Time) error { return nil }
func (s *workerStore) Retry(context.Context, Work, string, string, time.Time, time.Time) error {
	s.action = "retry"
	return nil
}
func (s *workerStore) Fail(context.Context, Work, string, string, time.Time) error {
	s.action = "fail"
	return nil
}
func (s *workerStore) CompleteCompensation(context.Context, Work, time.Time) error {
	s.action = "compensate"
	return nil
}
func (s *workerStore) FailCompensation(context.Context, Work, string, string, time.Time) error {
	s.action = "compensation_fail"
	return nil
}
func (s *workerStore) Signal(context.Context, string, string, string, json.RawMessage, time.Time) (Run, bool, error) {
	return Run{}, false, nil
}
func (s *workerStore) ResumeExternal(context.Context, string, ExternalFact, time.Time) (Run, bool, error) {
	return Run{}, false, nil
}
func (s *workerStore) Cancel(context.Context, string, string, string, time.Time) (Run, error) {
	return Run{}, nil
}
