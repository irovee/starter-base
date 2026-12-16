package modulelifecycle

import (
	"context"
	"testing"
	"time"

	"github.com/irovee/starter-base/scope"
)

func eligibilityContext() PurgeEligibilityContext {
	return PurgeEligibilityContext{TenantID: scope.MustParse("01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"), AppID: "app-1", ModuleKey: "shopping", ResourceKey: "carts", ManifestVersion: "v1", ManifestHash: "manifest", Cutoff: time.Date(2026, 8, 11, 0, 0, 0, 0, time.UTC)}
}

func TestPurgeEligibilityRegistryIsDeterministicAndHooksAudit(t *testing.T) {
	hookCalls := 0
	registry, err := NewPurgeEligibilityRegistry(map[string]PurgeEligibilityEvaluator{
		"inactive_cart": PurgeEligibilityEvaluatorFunc(func(context.Context, PurgeEligibilityContext) (PurgeEligibilityDecision, error) {
			return PurgeEligibilityDecision{Eligible: true}, nil
		}),
	}, PurgeEligibilityAuditHookFunc(func(_ context.Context, evaluation PurgeEligibilityEvaluation) (string, error) {
		hookCalls++
		if evaluation.Policy != "inactive_cart" || evaluation.DecisionDigest == "" {
			t.Fatal("Audit hook received incomplete eligibility evidence")
		}
		return "audit:eligibility-1", nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	first, err := registry.Evaluate(context.Background(), "inactive_cart", eligibilityContext())
	if err != nil {
		t.Fatal(err)
	}
	second, err := registry.Evaluate(context.Background(), "inactive_cart", eligibilityContext())
	if err != nil {
		t.Fatal(err)
	}
	copyForDigest := first
	copyForDigest.DecisionDigest = "tampered-output-field"
	if first.DecisionDigest != second.DecisionDigest || first.DecisionDigest != digestEligibility(copyForDigest) || len(first.Decision.EvidenceRefs) != 1 || hookCalls != 2 {
		t.Fatalf("non-deterministic eligibility replay: first=%+v second=%+v hooks=%d", first, second, hookCalls)
	}
}

func TestPurgeEligibilityRegistryFailsClosedForUnknownAndInvalidDecisions(t *testing.T) {
	registry, _ := NewPurgeEligibilityRegistry(map[string]PurgeEligibilityEvaluator{
		"financial_record": PurgeEligibilityEvaluatorFunc(func(context.Context, PurgeEligibilityContext) (PurgeEligibilityDecision, error) {
			return PurgeEligibilityDecision{BlockedReason: "statutory retention applies"}, nil
		}),
	}, nil)
	if _, err := registry.Evaluate(context.Background(), "missing", eligibilityContext()); err == nil {
		t.Fatal("unknown eligibility policy was accepted")
	}
	if _, err := registry.Evaluate(context.Background(), "financial_record", eligibilityContext()); err == nil {
		t.Fatal("blocked decision without evidence was accepted")
	}
}

func TestPurgeManifestRequiresRegisteredEligibilityPolicy(t *testing.T) {
	manifest := PurgeManifest{Module: "shopping", Version: "v1", Steps: []PurgeStep{{Key: "carts", Table: "carts", Scope: PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Disposition: PurgeDelete, EligibilityPolicy: "inactive_cart"}}}
	if err := manifest.ValidateWithEligibility(nil); err == nil {
		t.Fatal("manifest accepted a policy without a registry")
	}
	registry, _ := NewPurgeEligibilityRegistry(map[string]PurgeEligibilityEvaluator{"inactive_cart": PurgeEligibilityEvaluatorFunc(func(context.Context, PurgeEligibilityContext) (PurgeEligibilityDecision, error) {
		return PurgeEligibilityDecision{Eligible: true}, nil
	})}, nil)
	if err := manifest.ValidateWithEligibility(registry); err != nil {
		t.Fatal(err)
	}
}
