package coord_test

import (
	"testing"

	"github.com/irovee/starter-base/coord"
)

func TestRelayModesValid(t *testing.T) {
	for _, m := range []coord.RelayMode{
		coord.RelayInlineJoint,
		coord.RelayInlineImmediate,
		coord.RelayInlineDeferred,
		coord.RelayInlineCron,
		coord.RelayQueueSaga,
	} {
		if !m.Valid() {
			t.Fatalf("relay mode %q must be valid", m)
		}
		if _, err := coord.ParseRelayMode(string(m)); err != nil {
			t.Fatalf("parse relay mode %q: %v", m, err)
		}
	}
}

func TestParseRelayModeRejectsUnknown(t *testing.T) {
	if _, err := coord.ParseRelayMode("inline-magic"); err == nil {
		t.Fatal("unknown relay mode must fail")
	}
}

func TestEventValidateRequiresAllFields(t *testing.T) {
	base := coord.Event{
		Type:           "sales.order.placed",
		Payload:        []byte(`{"id":"1"}`),
		IdempotencyKey: "k1",
		Saga: &coord.SagaDefinition{
			Version: 1,
			Steps: []coord.SagaStep{
				{Key: "reserve", Handler: "inventory.reserve", Compensate: "inventory.release"},
			},
		},
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("valid event must pass: %v", err)
	}
	cases := map[string]func(*coord.Event){
		"empty type":        func(e *coord.Event) { e.Type = "" },
		"empty payload":     func(e *coord.Event) { e.Payload = nil },
		"empty idempotency": func(e *coord.Event) { e.IdempotencyKey = "" },
	}
	for name, mutate := range cases {
		ev := base
		mutate(&ev)
		if err := ev.Validate(); err == nil {
			t.Fatalf("%s must fail validation", name)
		}
	}
}

func TestEventRejectsUncompensatableSaga(t *testing.T) {
	ev := coord.Event{
		Type:           "sales.order.placed",
		Payload:        []byte(`{"id":"1"}`),
		IdempotencyKey: "k1",
		Saga: &coord.SagaDefinition{
			Version: 1,
			Steps: []coord.SagaStep{
				{Key: "charge", Handler: "billing.charge", Compensate: ""},
			},
		},
	}
	if err := ev.Validate(); err == nil {
		t.Fatal("uncompensatable saga step must fail: not shippable")
	}
}

func TestRegistryRejectsDuplicatesAndOrphans(t *testing.T) {
	r := coord.NewRegistry()
	reg := coord.EventRegistration{
		Type:      "sales.order.placed",
		Producer:  "sales",
		Consumers: map[string]coord.HandlerFunc{"inventory": func(coord.TxContext, []byte) error { return nil }},
	}
	if err := r.Register(reg); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := r.Register(reg); err == nil {
		t.Fatal("duplicate event registration must fail")
	}
	if err := r.Register(coord.EventRegistration{Type: "x.y", Producer: "x"}); err == nil {
		t.Fatal("event without consumers must fail")
	}
	if _, ok := r.Lookup("sales.order.placed"); !ok {
		t.Fatal("registered event must be found")
	}
}

func TestJointPairValidation(t *testing.T) {
	r := coord.NewPairRegistry()
	if err := r.DeclarePair("sales", "inventory"); err != nil {
		t.Fatalf("declare pair: %v", err)
	}
	if err := r.ValidateSchemas([]string{"sales"}); err != nil {
		t.Fatalf("single schema must always pass: %v", err)
	}
	if err := r.ValidateSchemas([]string{"sales", "inventory"}); err != nil {
		t.Fatalf("declared pair must pass: %v", err)
	}
	if err := r.ValidateSchemas([]string{"sales", "hr"}); err == nil {
		t.Fatal("undeclared pair must fail")
	}
	if err := r.ApproveUseCase("sales.checkout.place", "sales", "inventory"); err != nil {
		t.Fatalf("approve covered use-case: %v", err)
	}
	if err := r.ApproveUseCase("sales.checkout.place2", "sales", "hr"); err == nil {
		t.Fatal("approval over undeclared pair must fail")
	}
	got := r.ApprovedUseCases()
	if len(got) != 1 || got[0].UseCase != "sales.checkout.place" || !got[0].SagaRequired {
		t.Fatalf("joint inventory must list the approval with saga required: %+v", got)
	}
}
