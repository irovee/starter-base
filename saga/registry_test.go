package saga

import (
	"context"
	"testing"
)

func TestRegistryRejectsDuplicateDefinitionsAndMissingHandlers(t *testing.T) {
	registry := NewRegistry()
	definition := Definition{Name: "checkout", Version: 1, Steps: []StepDefinition{{Key: "reserve", Handler: "shopping.reserve"}}}
	if err := registry.RegisterDefinition(definition); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterDefinition(definition); err == nil {
		t.Fatal("duplicate definition accepted")
	}
	if err := registry.ValidateReady(); err == nil {
		t.Fatal("missing handler accepted")
	}
	if err := registry.RegisterHandler("shopping.reserve", HandlerFuncs{ExecuteFunc: func(context.Context, StepContext) (Outcome, error) { return Outcome{}, nil }}); err != nil {
		t.Fatal(err)
	}
	if err := registry.ValidateReady(); err != nil {
		t.Fatal(err)
	}
}

func TestDefinitionRejectsDuplicateStepKeys(t *testing.T) {
	err := (Definition{Name: "checkout", Version: 1, Steps: []StepDefinition{{Key: "reserve", Handler: "one"}, {Key: "reserve", Handler: "two"}}}).Validate()
	if err == nil {
		t.Fatal("duplicate step keys accepted")
	}
}
