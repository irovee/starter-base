package buildercapability

import "testing"

func TestValidateInvocationRejectsReservedScopeKeys(t *testing.T) {
	err := ValidateInvocationBodyKeys(Invocation{Capability: "wallet.core", Version: "1.0.0", Resource: "wallet.account", Operation: ResourceOperation{Operation: "create"}, Body: map[string]any{"tenant_id": "spoofed"}}, "tenant_id")
	if err == nil {
		t.Fatal("expected reserved scope key rejection")
	}
}

func TestValidateInvocationRequiresStructuralFields(t *testing.T) {
	if err := ValidateInvocation(Invocation{}); err == nil {
		t.Fatal("expected structural validation error")
	}
	if err := ValidateInvocation(Invocation{Capability: "c", Version: "v", Resource: "r", Operation: ResourceOperation{Operation: "op"}}); err != nil {
		t.Fatalf("expected valid invocation, got %v", err)
	}
}
