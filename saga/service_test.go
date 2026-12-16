package saga

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/irovee/starter-base/entityflow"
	"github.com/irovee/starter-base/repository"
)

func TestServiceDerivesTenantAndStartsRegisteredDefinition(t *testing.T) {
	registry := NewRegistry()
	if err := registry.RegisterDefinition(Definition{Name: "checkout", Version: 1, Steps: []StepDefinition{{Key: "quote", Handler: "quote"}}}); err != nil {
		t.Fatal(err)
	}
	store := &serviceStore{}
	service, err := NewService(store, registry)
	if err != nil {
		t.Fatal(err)
	}
	ctx := repository.WithScopeProvider(context.Background(), testScopeProvider{tenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"})
	run, replay, err := service.Start(ctx, StartCommand{DefinitionName: "checkout", DefinitionVersion: 1, BusinessKey: "order-1", IdempotencyKey: "request-1", Input: json.RawMessage(`{"order_id":"order-1"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if replay || run.TenantID != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f" || store.started.TenantID != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f" {
		t.Fatalf("unexpected start result: replay=%v run=%+v", replay, run)
	}
}

func TestEntityScopedSagaRequiresAndPreservesExplicitLinks(t *testing.T) {
	registry := NewRegistry()
	if err := registry.RegisterDefinition(Definition{Name: "partner.onboarding", Version: 1, EntityScoped: true, Steps: []StepDefinition{{Key: "provision", Handler: "provision"}}}); err != nil {
		t.Fatal(err)
	}
	store := &serviceStore{}
	service, err := NewService(store, registry)
	if err != nil {
		t.Fatal(err)
	}
	ctx := repository.WithScopeProvider(context.Background(), testScopeProvider{tenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"})
	command := StartCommand{DefinitionName: "partner.onboarding", DefinitionVersion: 1, BusinessKey: "existing-business-key", IdempotencyKey: "partner-onboarding-1"}
	if _, _, err := service.Start(ctx, command); err == nil || !strings.Contains(err.Error(), "explicit entity links") {
		t.Fatalf("entity-scoped start without links error=%v", err)
	}
	command.EntityLinks = []entityflow.EntityLink{{EntityType: "auth.partner_onboarding", EntityID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", Relation: "primary"}}
	run, replay, err := service.Start(ctx, command)
	if err != nil || replay || run.BusinessKey != command.BusinessKey || len(run.EntityLinks) != 1 || run.EntityLinks[0] != command.EntityLinks[0] {
		t.Fatalf("start did not preserve business key and entity link: run=%+v replay=%v err=%v", run, replay, err)
	}
}

func TestServiceRejectsMissingTrustedTenantAndIncompleteSignal(t *testing.T) {
	registry := NewRegistry()
	_ = registry.RegisterDefinition(Definition{Name: "checkout", Version: 1, Steps: []StepDefinition{{Key: "quote", Handler: "quote"}}})
	service, _ := NewService(&serviceStore{}, registry)
	if _, _, err := service.Start(context.Background(), StartCommand{DefinitionName: "checkout", DefinitionVersion: 1, BusinessKey: "order-1", IdempotencyKey: "request-1"}); err == nil || !strings.Contains(err.Error(), "tenant_id") {
		t.Fatalf("expected tenant error, got %v", err)
	}
	ctx := repository.WithScopeProvider(context.Background(), testScopeProvider{tenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"})
	if _, _, err := service.Signal(ctx, "", "payment-1", "payment.captured", nil); err == nil {
		t.Fatal("expected incomplete signal to fail")
	}
}

func TestResumeCommandRequiresGovernedEvidence(t *testing.T) {
	command := ResumeCommand{RunID: "run-1", StepKey: "capture", IdempotencyKey: "resume-1", ExpectedRevision: 2, ActorID: "operator-1", Reason: "provider recovered", SourceEvidence: "audit:case-1"}
	if err := command.Validate(); err != nil {
		t.Fatal(err)
	}
	command.SourceEvidence = ""
	if err := command.Validate(); err == nil {
		t.Fatal("missing source evidence was accepted")
	}
}

type testScopeProvider struct{ tenantID string }

func (p testScopeProvider) TenantID() string { return p.tenantID }

func (p testScopeProvider) PartnerID() string { return "" }

type serviceStore struct{ started Run }

func (s *serviceStore) Start(_ context.Context, run Run, _ Definition) (Run, bool, error) {
	s.started = run
	return run, false, nil
}
func (*serviceStore) Get(context.Context, string, string) (Run, error) { return Run{}, nil }
func (*serviceStore) Claim(context.Context, ClaimOptions, *Registry) (Work, error) {
	return Work{}, ErrNoWork
}
func (*serviceStore) Complete(context.Context, Work, json.RawMessage, time.Time) error  { return nil }
func (*serviceStore) Wait(context.Context, Work, string, string, time.Time) error       { return nil }
func (*serviceStore) WaitExternal(context.Context, Work, ExternalWait, time.Time) error { return nil }
func (*serviceStore) Retry(context.Context, Work, string, string, time.Time, time.Time) error {
	return nil
}
func (*serviceStore) Fail(context.Context, Work, string, string, time.Time) error { return nil }
func (*serviceStore) CompleteCompensation(context.Context, Work, time.Time) error { return nil }
func (*serviceStore) FailCompensation(context.Context, Work, string, string, time.Time) error {
	return nil
}
func (*serviceStore) Signal(context.Context, string, string, string, json.RawMessage, time.Time) (Run, bool, error) {
	return Run{}, false, nil
}
func (*serviceStore) ResumeExternal(context.Context, string, ExternalFact, time.Time) (Run, bool, error) {
	return Run{}, false, nil
}
func (*serviceStore) Cancel(context.Context, string, string, string, time.Time) (Run, error) {
	return Run{}, nil
}
