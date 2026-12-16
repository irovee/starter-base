package modulelifecycle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/irovee/starter-base/scope"
)

// PurgeEligibilityContext contains only trusted lifecycle identity. ResourceKey
// is the manifest step key, never a table name or query supplied by an owner.
// TenantID is a provider-neutral scope; enterprise deployments bind it to a
// tenant via the EE tenant adapter.
type PurgeEligibilityContext struct {
	TenantID                      scope.ID
	AppID, ModuleKey, ResourceKey string
	ManifestVersion, ManifestHash string
	Cutoff                        time.Time
}

// PurgeEligibilityDecision has three fail-closed states. Eligible permits the
// declared disposition. RetainWithEvidence preserves the resource. When both
// flags are false, BlockedReason and EvidenceRefs describe a hard block and the
// executor performs no mutation.
type PurgeEligibilityDecision struct {
	Eligible           bool
	RetainWithEvidence bool
	BlockedReason      string
	EvidenceRefs       []string
}

type PurgeEligibilityEvaluation struct {
	Policy, DecisionDigest string
	Context                PurgeEligibilityContext
	Decision               PurgeEligibilityDecision
}

type PurgeEligibilityEvaluator interface {
	EvaluatePurgeEligibility(context.Context, PurgeEligibilityContext) (PurgeEligibilityDecision, error)
}

type PurgeEligibilityEvaluatorFunc func(context.Context, PurgeEligibilityContext) (PurgeEligibilityDecision, error)

func (function PurgeEligibilityEvaluatorFunc) EvaluatePurgeEligibility(ctx context.Context, input PurgeEligibilityContext) (PurgeEligibilityDecision, error) {
	return function(ctx, input)
}

// PurgeEligibilityAuditHook may append one immutable Audit reference. It is
// invoked with the repository transaction context before any purge mutation.
type PurgeEligibilityAuditHook interface {
	RecordPurgeEligibilityDecision(context.Context, PurgeEligibilityEvaluation) (string, error)
}

type PurgeEligibilityAuditHookFunc func(context.Context, PurgeEligibilityEvaluation) (string, error)

func (function PurgeEligibilityAuditHookFunc) RecordPurgeEligibilityDecision(ctx context.Context, evaluation PurgeEligibilityEvaluation) (string, error) {
	return function(ctx, evaluation)
}

// PurgeEligibilityRegistry is immutable after construction and resolves only
// explicitly named owner policies.
type PurgeEligibilityRegistry struct {
	evaluators map[string]PurgeEligibilityEvaluator
	audit      PurgeEligibilityAuditHook
}

func NewPurgeEligibilityRegistry(evaluators map[string]PurgeEligibilityEvaluator, audit PurgeEligibilityAuditHook) (*PurgeEligibilityRegistry, error) {
	registry := &PurgeEligibilityRegistry{evaluators: make(map[string]PurgeEligibilityEvaluator, len(evaluators)), audit: audit}
	for rawPolicy, evaluator := range evaluators {
		policy := strings.TrimSpace(rawPolicy)
		if !identifierPattern.MatchString(policy) || evaluator == nil {
			return nil, fmt.Errorf("purge eligibility policy %q is invalid", rawPolicy)
		}
		if _, exists := registry.evaluators[policy]; exists {
			return nil, fmt.Errorf("duplicate purge eligibility policy %q", policy)
		}
		registry.evaluators[policy] = evaluator
	}
	return registry, nil
}

func (registry *PurgeEligibilityRegistry) Registered(policy string) bool {
	if registry == nil {
		return false
	}
	_, ok := registry.evaluators[strings.TrimSpace(policy)]
	return ok
}

func (registry *PurgeEligibilityRegistry) Evaluate(ctx context.Context, policy string, input PurgeEligibilityContext) (PurgeEligibilityEvaluation, error) {
	policy = strings.TrimSpace(policy)
	if registry == nil || !registry.Registered(policy) {
		return PurgeEligibilityEvaluation{}, fmt.Errorf("purge eligibility policy %q has no registered evaluator", policy)
	}
	if input.TenantID == nil || input.TenantID.IsZero() || strings.TrimSpace(input.AppID) == "" || !identifierPattern.MatchString(input.ModuleKey) || !identifierPattern.MatchString(input.ResourceKey) || strings.TrimSpace(input.ManifestVersion) == "" || strings.TrimSpace(input.ManifestHash) == "" || input.Cutoff.IsZero() {
		return PurgeEligibilityEvaluation{}, fmt.Errorf("trusted purge eligibility scope, resource, manifest, and cutoff context are required")
	}
	input.Cutoff = input.Cutoff.UTC()
	decision, err := registry.evaluators[policy].EvaluatePurgeEligibility(ctx, input)
	if err != nil {
		return PurgeEligibilityEvaluation{}, fmt.Errorf("evaluate purge eligibility policy %q: %w", policy, err)
	}
	decision.BlockedReason = strings.TrimSpace(decision.BlockedReason)
	decision.EvidenceRefs = normalizeEligibilityEvidence(decision.EvidenceRefs)
	evaluation := PurgeEligibilityEvaluation{Policy: policy, Context: input, Decision: decision}
	evaluation.DecisionDigest = digestEligibility(evaluation)
	if registry.audit != nil {
		reference, err := registry.audit.RecordPurgeEligibilityDecision(ctx, evaluation)
		if err != nil {
			return PurgeEligibilityEvaluation{}, fmt.Errorf("record purge eligibility Audit evidence: %w", err)
		}
		if strings.TrimSpace(reference) == "" {
			return PurgeEligibilityEvaluation{}, fmt.Errorf("purge eligibility Audit hook returned empty evidence")
		}
		decision.EvidenceRefs = normalizeEligibilityEvidence(append(decision.EvidenceRefs, reference))
		evaluation.Decision = decision
		evaluation.DecisionDigest = digestEligibility(evaluation)
	}
	if err := validateEligibilityDecision(evaluation.Decision); err != nil {
		return PurgeEligibilityEvaluation{}, err
	}
	return evaluation, nil
}

func validateEligibilityDecision(decision PurgeEligibilityDecision) error {
	if decision.Eligible && decision.RetainWithEvidence {
		return fmt.Errorf("purge eligibility decision cannot be both eligible and retained")
	}
	if decision.Eligible {
		if decision.BlockedReason != "" {
			return fmt.Errorf("eligible purge decision cannot include a blocked reason")
		}
		return nil
	}
	if decision.BlockedReason == "" || len(decision.EvidenceRefs) == 0 {
		return fmt.Errorf("non-eligible purge decision requires blocked reason and evidence")
	}
	return nil
}

func normalizeEligibilityEvidence(values []string) []string {
	seen := map[string]struct{}{}
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			seen[value] = struct{}{}
		}
	}
	result := make([]string, 0, len(seen))
	for value := range seen {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func digestEligibility(evaluation PurgeEligibilityEvaluation) string {
	evaluation.DecisionDigest = ""
	raw, _ := json.Marshal(evaluation)
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

// PurgeEligibilityRegistryProvider is the optional owner-module runtime port.
// A manifest that names a policy fails startup unless this provider returns a
// registry containing the exact name.
type PurgeEligibilityRegistryProvider interface {
	PurgeEligibilityRegistry() *PurgeEligibilityRegistry
}
