package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/moduleops"
	moduleopspostgres "github.com/irovee/starter-base/moduleops/postgres"
	"github.com/irovee/starter-base/repository"
	"github.com/irovee/starter-base/saga"
)

func newExternalWaitFixture(t *testing.T, database string, deadline time.Time) (*dbtest.PostgresDB, *Store, string, saga.Run, saga.ExternalFact) {
	t.Helper()
	fixture := dbtest.StartPostgres(t, dbtest.WithDatabase(database))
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
	wait := saga.ExternalWait{CorrelationKey: "workflow-instance-1", EventType: "workflow.workflow.completed", EventVersion: 1, ExpectedDigest: strings.Repeat("a", 64), Deadline: deadline, Checkpoint: json.RawMessage(`{"proposal_id":"proposal-1"}`)}
	if err := registry.RegisterDefinition(saga.Definition{Name: "tenant_onboarding", Version: 1, Steps: []saga.StepDefinition{{Key: "ai_proposal", Handler: "ai_proposal"}}}); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterHandler("ai_proposal", saga.HandlerFuncs{ExecuteFunc: func(context.Context, saga.StepContext) (saga.Outcome, error) {
		return saga.Outcome{ExternalWait: &wait}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	tenantID := uuid.Must(uuid.NewV7()).String()
	ctx := repository.WithScopeProvider(context.Background(), tenantScope{Tenant: tenantID})
	service, err := saga.NewService(store, registry)
	if err != nil {
		t.Fatal(err)
	}
	run, _, err := service.Start(ctx, saga.StartCommand{DefinitionName: "tenant_onboarding", DefinitionVersion: 1, BusinessKey: "tenant-1", IdempotencyKey: "start-1", Input: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	worker, err := saga.NewWorker(store, registry, saga.WorkerConfig{ID: "worker-1", LeaseTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	fact := saga.ExternalFact{EventID: "workflow-event-1", RunID: run.ID, StepKey: "ai_proposal", CorrelationKey: wait.CorrelationKey, EventType: wait.EventType, EventVersion: wait.EventVersion, Digest: wait.ExpectedDigest, Outcome: saga.ExternalSucceeded, Payload: json.RawMessage(`{"outcome":"approved"}`), OccurredAt: deadline.Add(-time.Minute)}
	return fixture, store, tenantID, run, fact
}

// CWR-094: a pending durable saga survives store/worker restart.
func TestExternalWaitSurvivesStoreRestartAndDeduplicatesExactReplay(t *testing.T) {
	deadline := time.Now().UTC().Add(time.Hour)
	fixture, _, tenantID, run, fact := newExternalWaitFixture(t, "saga_external_restart", deadline)
	outbox, err := moduleopspostgres.NewStore(fixture.DB, moduleopspostgres.Config{Module: "auth"})
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := NewStoreWithOutbox(fixture.DB, "auth", outbox)
	if err != nil {
		t.Fatal(err)
	}
	completed, replay, err := restarted.ResumeExternal(context.Background(), tenantID, fact, deadline.Add(-30*time.Second))
	if err != nil || replay || completed.Status != saga.RunCompleted {
		t.Fatalf("first resume: run=%+v replay=%v err=%v", completed, replay, err)
	}
	replayed, replay, err := restarted.ResumeExternal(context.Background(), tenantID, fact, deadline.Add(-20*time.Second))
	if err != nil || !replay || replayed.ID != run.ID || replayed.Status != saga.RunCompleted {
		t.Fatalf("replay: run=%+v replay=%v err=%v", replayed, replay, err)
	}
	var commands, terminal int64
	fixture.DB.Table("auth_saga_commands").Where("tenant_id = ? AND event_id = ?", tenantID, fact.EventID).Count(&commands)
	fixture.DB.Table("event_outbox").Where("id = ?", "saga:"+run.ID+":"+string(saga.RunCompleted)).Count(&terminal)
	if commands != 1 || terminal != 1 {
		t.Fatalf("commands=%d terminal_events=%d, want 1/1", commands, terminal)
	}
}

func TestExternalWaitRejectsMismatchDeadlineAndEventIDReuse(t *testing.T) {
	deadline := time.Now().UTC().Add(time.Hour)
	_, store, tenantID, _, fact := newExternalWaitFixture(t, "saga_external_contract", deadline)
	mismatch := fact
	mismatch.EventID = "workflow-event-mismatch"
	mismatch.Digest = strings.Repeat("b", 64)
	if _, _, err := store.ResumeExternal(context.Background(), tenantID, mismatch, deadline.Add(-time.Minute)); err == nil || !strings.Contains(err.Error(), "pinned wait contract") {
		t.Fatalf("expected pinned-contract rejection, got %v", err)
	}
	late := fact
	late.EventID = "workflow-event-late"
	if _, _, err := store.ResumeExternal(context.Background(), tenantID, late, deadline.Add(time.Second)); err == nil || !strings.Contains(err.Error(), "deadline") {
		t.Fatalf("expected deadline rejection, got %v", err)
	}
	if _, _, err := store.ResumeExternal(context.Background(), tenantID, fact, deadline.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	conflict := fact
	conflict.Digest = strings.Repeat("c", 64)
	if _, _, err := store.ResumeExternal(context.Background(), tenantID, conflict, deadline.Add(-time.Minute)); err == nil || !strings.Contains(err.Error(), "conflicting evidence") {
		t.Fatalf("expected event-ID reuse rejection, got %v", err)
	}
}

func TestExternalResumeRollsBackWhenTerminalOutboxFails(t *testing.T) {
	deadline := time.Now().UTC().Add(time.Hour)
	fixture, store, tenantID, run, fact := newExternalWaitFixture(t, "saga_external_outbox_rollback", deadline)
	fixture.ExecSQL(t, "DROP TABLE event_outbox")
	if _, _, err := store.ResumeExternal(context.Background(), tenantID, fact, deadline.Add(-time.Minute)); err == nil {
		t.Fatal("expected terminal outbox failure")
	}
	var waiting, commands int64
	fixture.DB.Table("auth_saga_steps").Where("tenant_id = ? AND run_id = ? AND status = ?", tenantID, run.ID, saga.StepWaitingExternal).Count(&waiting)
	fixture.DB.Table("auth_saga_commands").Where("tenant_id = ? AND event_id = ?", tenantID, fact.EventID).Count(&commands)
	if waiting != 1 || commands != 0 {
		t.Fatalf("waiting_steps=%d commands=%d, want 1/0 after rollback", waiting, commands)
	}
}

func TestSagaCompletionAndTerminalOutboxAreAtomic(t *testing.T) {
	fixture := dbtest.StartPostgres(t, dbtest.WithDatabase("saga_terminal_outbox"))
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
	if err := registry.RegisterDefinition(saga.Definition{Name: "tenant_onboarding", Version: 1, Steps: []saga.StepDefinition{{Key: "initialize", Handler: "initialize"}}}); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterHandler("initialize", saga.HandlerFuncs{ExecuteFunc: func(context.Context, saga.StepContext) (saga.Outcome, error) {
		return saga.Outcome{Output: json.RawMessage(`{"ok":true}`)}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	service, err := saga.NewService(store, registry)
	if err != nil {
		t.Fatal(err)
	}
	tenantID := uuid.Must(uuid.NewV7()).String()
	ctx := repository.WithScopeProvider(context.Background(), tenantScope{Tenant: tenantID})
	run, _, err := service.Start(ctx, saga.StartCommand{DefinitionName: "tenant_onboarding", DefinitionVersion: 1, BusinessKey: "tenant-1", IdempotencyKey: "start-1", Input: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	worker, err := saga.NewWorker(store, registry, saga.WorkerConfig{ID: "worker-1", LeaseTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var completed int64
	fixture.DB.Table("auth_saga_runs").Where("id = ? AND status = ?", run.ID, saga.RunCompleted).Count(&completed)
	var terminal int64
	fixture.DB.Table("event_outbox").Where("id = ? AND event_type = ?", "saga:"+run.ID+":"+string(saga.RunCompleted), "auth.saga.completed").Count(&terminal)
	if completed != 1 || terminal != 1 {
		t.Fatalf("completed runs=%d terminal events=%d, want 1/1", completed, terminal)
	}
}

func TestSagaCompletionRollsBackWhenTerminalOutboxFails(t *testing.T) {
	fixture := dbtest.StartPostgres(t, dbtest.WithDatabase("saga_terminal_rollback"))
	fixture.ExecSQL(t, moduleops.PostgresSchemaUp())
	schema, err := SchemaSQL("auth")
	if err != nil {
		t.Fatal(err)
	}
	fixture.ExecSQL(t, schema)
	outbox, _ := moduleopspostgres.NewStore(fixture.DB, moduleopspostgres.Config{Module: "auth"})
	store, _ := NewStoreWithOutbox(fixture.DB, "auth", outbox)
	registry := saga.NewRegistry()
	_ = registry.RegisterDefinition(saga.Definition{Name: "tenant_onboarding", Version: 1, Steps: []saga.StepDefinition{{Key: "initialize", Handler: "initialize"}}})
	_ = registry.RegisterHandler("initialize", saga.HandlerFuncs{ExecuteFunc: func(context.Context, saga.StepContext) (saga.Outcome, error) {
		return saga.Outcome{Output: json.RawMessage(`{"ok":true}`)}, nil
	}})
	service, _ := saga.NewService(store, registry)
	tenantID := uuid.Must(uuid.NewV7()).String()
	ctx := repository.WithScopeProvider(context.Background(), tenantScope{Tenant: tenantID})
	run, _, err := service.Start(ctx, saga.StartCommand{DefinitionName: "tenant_onboarding", DefinitionVersion: 1, BusinessKey: "tenant-1", IdempotencyKey: "start-1", Input: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	fixture.ExecSQL(t, "DROP TABLE event_outbox")
	worker, _ := saga.NewWorker(store, registry, saga.WorkerConfig{ID: "worker-1", LeaseTTL: time.Minute})
	if err := worker.RunOnce(ctx); err == nil {
		t.Fatal("expected terminal outbox failure")
	}
	var completed int64
	fixture.DB.Table("auth_saga_runs").Where("id = ? AND status = ?", run.ID, saga.RunCompleted).Count(&completed)
	if completed != 0 {
		t.Fatalf("completed runs=%d, want 0 after outbox rollback", completed)
	}
}
