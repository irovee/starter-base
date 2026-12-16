package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/entityflow"
	"github.com/irovee/starter-base/moduleops"
	moduleopspostgres "github.com/irovee/starter-base/moduleops/postgres"
	"github.com/irovee/starter-base/repository"
	"github.com/irovee/starter-base/saga"
)

type tenantScope struct{ Tenant string }

func (p tenantScope) TenantID() string { return p.Tenant }

func (p tenantScope) PartnerID() string { return "" }

func TestGovernedCancellationIsTenantScopedReplaySafeAndAtomic(t *testing.T) {
	fixture, store, id, run, _ := newExternalWaitFixture(t, "saga_operator_cancel", time.Now().Add(time.Hour))
	ctx := context.Background()
	inspection, err := store.InspectRecovery(ctx, id, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	command := saga.CancelCommand{RunID: run.ID, CommandID: uuid.Must(uuid.NewV7()).String(), ExpectedRevision: inspection.Run.Revision, ActorID: "operator", Reason: "customer requested cancellation"}
	if _, _, err := store.CancelGoverned(ctx, uuid.Must(uuid.NewV7()).String(), command, time.Now()); err == nil {
		t.Fatal("cross tenant cancellation accepted")
	}
	fixture.ExecSQL(t, "ALTER TABLE event_outbox RENAME TO held_event_outbox")
	if _, _, err := store.CancelGoverned(ctx, id, command, time.Now()); err == nil {
		t.Fatal("missing outbox accepted")
	}
	after, err := store.InspectRecovery(ctx, id, run.ID)
	if err != nil || after.Run.Revision != inspection.Run.Revision || after.Run.Status != inspection.Run.Status {
		t.Fatalf("failed outbox did not roll back: %+v %v", after, err)
	}
	fixture.ExecSQL(t, "ALTER TABLE held_event_outbox RENAME TO event_outbox")
	result, duplicate, err := store.CancelGoverned(ctx, id, command, time.Now())
	if err != nil || duplicate || result.Run.Status != saga.RunCancelled {
		t.Fatalf("cancel: %+v %v %v", result, duplicate, err)
	}
	if _, duplicate, err := store.CancelGoverned(ctx, id, command, time.Now()); err != nil || !duplicate {
		t.Fatalf("replay: %v %v", duplicate, err)
	}
	command.Reason = "different intent"
	if _, _, err := store.CancelGoverned(ctx, id, command, time.Now()); err == nil {
		t.Fatal("changed intent replay accepted")
	}
	var count int64
	if err := fixture.DB.Table("event_outbox").Where("event_type = ?", "auth.saga.operation.executed").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("operator events=%d err=%v", count, err)
	}
}

// Phase 4: a permanent early failure (attempt 1 of 8, terminal failed/failed)
// is operator-resumable exactly like an exhausted one.
func TestGovernedRetryResumesPermanentEarlyFailure(t *testing.T) {
	fixture, store, id, run, _ := newExternalWaitFixture(t, "saga_operator_retry_permanent", time.Now().Add(time.Hour))
	ctx := context.Background()
	if err := fixture.DB.Table("auth_saga_runs").Where("id = ?", run.ID).Update("status", saga.RunFailed).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.DB.Table("auth_saga_steps").Where("run_id = ?", run.ID).Updates(map[string]any{"status": saga.StepFailed, "work_kind": saga.WorkExecute, "attempt": 1, "max_attempts": 8}).Error; err != nil {
		t.Fatal(err)
	}
	inspection, err := store.InspectRecovery(ctx, id, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	command := saga.ResumeCommand{RunID: run.ID, StepKey: "ai_proposal", IdempotencyKey: uuid.Must(uuid.NewV7()).String(), ActorID: "operator", Reason: "cause fixed, resume permanent failure", SourceEvidence: "incident-43", ExpectedRevision: inspection.Run.Revision}
	retried, duplicate, err := store.ResumeRetry(ctx, id, command, time.Now())
	if err != nil || duplicate || retried.Run.Status != saga.RunRunning || retried.Steps[0].Attempt != 7 {
		t.Fatalf("retry=%+v duplicate=%v err=%v", retried, duplicate, err)
	}
	var count int64
	if err := fixture.DB.Table("event_outbox").Where("event_type = ?", "auth.saga.operation.executed").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("operator events=%d err=%v", count, err)
	}
}

func TestSagaTraceUsesOnlyExplicitRecordsAndHidesOtherTenants(t *testing.T) {
	fixture := dbtest.StartPostgres(t, dbtest.WithDatabase("saga_record_trace"))
	fixture.ExecSQL(t, moduleops.PostgresSchemaUp())
	schema, err := SchemaSQL("auth")
	if err != nil {
		t.Fatal(err)
	}
	fixture.ExecSQL(t, schema)
	outbox, err := moduleopspostgres.NewStore(fixture.DB, moduleopspostgres.Config{Module: "auth"})
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewStoreWithOutbox(fixture.DB, "auth", outbox)
	if err != nil {
		t.Fatal(err)
	}
	registry := saga.NewRegistry()
	if err := registry.RegisterDefinition(saga.Definition{Name: "record_test", Version: 1, EntityScoped: true, Steps: []saga.StepDefinition{{Key: "create", Handler: "create"}}}); err != nil {
		t.Fatal(err)
	}
	reference := saga.RecordReference{Module: "billing", Resource: "subscription", RecordID: uuid.Must(uuid.NewV7()).String()}
	root := entityflow.EntityLink{EntityType: "auth.partner_onboarding", EntityID: uuid.Must(uuid.NewV7()).String(), Relation: "journey_root"}
	application := entityflow.EntityLink{EntityType: "auth.application", EntityID: uuid.Must(uuid.NewV7()).String(), Relation: "partner_application"}
	customer := entityflow.EntityLink{EntityType: "auth.tenant", EntityID: uuid.Must(uuid.NewV7()).String(), Relation: "customer_workspace"}
	if err := registry.RegisterHandler("create", saga.HandlerFuncs{ExecuteFunc: func(context.Context, saga.StepContext) (saga.Outcome, error) {
		return saga.Outcome{Output: json.RawMessage(`{"secret":"must-not-appear"}`), Records: []saga.RecordReference{reference}, EntityLinks: []entityflow.EntityLink{customer}}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	id := uuid.Must(uuid.NewV7()).String()
	ctx := repository.WithScopeProvider(context.Background(), tenantScope{Tenant: id})
	service, err := saga.NewService(store, registry)
	if err != nil {
		t.Fatal(err)
	}
	run, _, err := service.Start(ctx, saga.StartCommand{DefinitionName: "record_test", DefinitionVersion: 1, BusinessKey: "record", IdempotencyKey: "start-record", EntityLinks: []entityflow.EntityLink{root, application}, Input: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	worker, err := saga.NewWorker(store, registry, saga.WorkerConfig{ID: "records-worker", LeaseTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	trace, err := store.InspectTrace(ctx, id, run.ID, 0, 100)
	if err != nil || trace.RecordCoverage != "complete" || len(trace.Records) != 1 || trace.Records[0].Records[0] != reference {
		t.Fatalf("trace=%+v err=%v", trace, err)
	}
	if _, err := store.InspectTrace(ctx, uuid.Must(uuid.NewV7()).String(), run.ID, 0, 100); err == nil {
		t.Fatal("cross tenant trace accepted")
	}
	if trace.Run.Status != saga.RunCompleted {
		t.Fatalf("status=%s", trace.Run.Status)
	}
	if len(trace.Run.EntityLinks) != 4 {
		t.Fatalf("saga entity links=%+v, want start links plus completed-step links", trace.Run.EntityLinks)
	}
	linkedRuns, err := service.ListRunsByEntity(ctx, entityflow.Ref{EntityType: root.EntityType, EntityID: root.EntityID}, 20)
	if err != nil || len(linkedRuns) != 1 || linkedRuns[0].RunID != run.ID {
		t.Fatalf("linked saga runs=%+v err=%v", linkedRuns, err)
	}
	timeline, err := entityflow.NewService(outbox, outbox, outbox, service)
	if err != nil {
		t.Fatal(err)
	}
	events, err := timeline.Timeline(ctx, entityflow.TimelineQuery{EntityType: root.EntityType, EntityID: root.EntityID, Limit: 50, TenantID: id})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(events)
	if len(events) < 2 || strings.Contains(string(encoded), "must-not-appear") {
		t.Fatalf("redacted entity timeline=%s", encoded)
	}
}

func TestGovernedRetryPreservesExternalWaitAndPublishesOnce(t *testing.T) {
	fixture, store, id, run, _ := newExternalWaitFixture(t, "saga_operator_retry", time.Now().Add(time.Hour))
	ctx := context.Background()
	inspection, err := store.InspectRecovery(ctx, id, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	command := saga.ResumeCommand{RunID: run.ID, StepKey: "ai_proposal", IdempotencyKey: uuid.Must(uuid.NewV7()).String(), ActorID: "operator", Reason: "retry exhausted step", SourceEvidence: "incident-42", ExpectedRevision: inspection.Run.Revision}
	if _, _, err := store.ResumeRetry(ctx, id, command, time.Now()); err == nil {
		t.Fatal("external wait accepted generic retry")
	}
	// Fixture represents an exhausted internal step after its handler failed.
	if err := fixture.DB.Table("auth_saga_runs").Where("id = ?", run.ID).Update("status", saga.RunFailed).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.DB.Table("auth_saga_steps").Where("run_id = ?", run.ID).Updates(map[string]any{"status": saga.StepFailed, "attempt": 8, "max_attempts": 8}).Error; err != nil {
		t.Fatal(err)
	}
	retried, duplicate, err := store.ResumeRetry(ctx, id, command, time.Now())
	if err != nil || duplicate || retried.Run.Status != saga.RunRunning || retried.Steps[0].Attempt != 7 {
		t.Fatalf("retry=%+v duplicate=%v err=%v", retried, duplicate, err)
	}
	if _, duplicate, err := store.ResumeRetry(ctx, id, command, time.Now()); err != nil || !duplicate {
		t.Fatalf("retry replay=%v err=%v", duplicate, err)
	}
	command.SourceEvidence = "different-incident"
	if _, _, err := store.ResumeRetry(ctx, id, command, time.Now()); err == nil {
		t.Fatal("changed source evidence accepted as replay")
	}
	var count int64
	if err := fixture.DB.Table("event_outbox").Where("event_type = ?", "auth.saga.operation.executed").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("operator events=%d err=%v", count, err)
	}
}
