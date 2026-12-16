package base

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Onboarding manifest types are owned by Base. They are a local port of the
// onboarding owner contract so the base package does not import the
// dual-homed onboarding package. Product modules publish guided onboarding
// flows to the Workflow runtime owner through OnboardingManifestProvider.

type OnboardingManifest struct {
	OwnerModule    string                   `json:"owner_module"`
	FlowKey        string                   `json:"flow_key"`
	Version        string                   `json:"version"`
	Title          string                   `json:"title"`
	Description    string                   `json:"description,omitempty"`
	Subject        OnboardingSubjectType    `json:"subject"`
	InstancePolicy OnboardingInstancePolicy `json:"instance_policy"`
	Groups         []OnboardingGroup        `json:"groups"`
}

func (m OnboardingManifest) ID() string { return m.OwnerModule + "." + m.FlowKey }

type OnboardingSubjectType struct {
	Module   string `json:"module"`
	Resource string `json:"resource"`
}

type OnboardingGroup struct {
	Key         string            `json:"key"`
	Label       string            `json:"label"`
	Description string            `json:"description,omitempty"`
	Groups      []OnboardingGroup `json:"groups,omitempty"`
	Steps       []OnboardingStep  `json:"steps,omitempty"`
}

type OnboardingStep struct {
	Key             string                    `json:"key"`
	Label           string                    `json:"label"`
	Description     string                    `json:"description,omitempty"`
	Kind            OnboardingStepKind        `json:"kind"`
	RenderMode      OnboardingRenderMode      `json:"render_mode"`
	RendererKey     string                    `json:"renderer_key,omitempty"`
	FormDefinition  *OnboardingFormDefinition `json:"form_definition,omitempty"`
	Required        bool                      `json:"required"`
	DependsOn       []string                  `json:"depends_on,omitempty"`
	Permission      string                    `json:"permission,omitempty"`
	CompletionEvent string                    `json:"completion_event,omitempty"`
	Approval        *OnboardingApprovalGate   `json:"approval,omitempty"`
	RemediationStep string                    `json:"remediation_step,omitempty"`
	Assignment      *OnboardingAssignmentRule `json:"assignment,omitempty"`
}

type OnboardingFormDefinition struct {
	Key         string                `json:"key"`
	Version     string                `json:"version"`
	Title       string                `json:"title,omitempty"`
	Description string                `json:"description,omitempty"`
	Fields      []OnboardingFormField `json:"fields"`
	SubmitLabel string                `json:"submit_label,omitempty"`
}

type OnboardingFormField struct {
	Key         string                 `json:"key"`
	Label       string                 `json:"label"`
	Type        string                 `json:"type"`
	Description string                 `json:"description,omitempty"`
	Placeholder string                 `json:"placeholder,omitempty"`
	Required    bool                   `json:"required,omitempty"`
	Multiple    bool                   `json:"multiple,omitempty"`
	Options     []OnboardingFormOption `json:"options,omitempty"`
	Default     any                    `json:"default,omitempty"`
	ReadOnly    bool                   `json:"read_only,omitempty"`
}

type OnboardingFormOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type OnboardingApprovalGate struct {
	Mode               string   `json:"mode"`
	CandidateSelectors []string `json:"candidate_selectors"`
	Quorum             int      `json:"quorum,omitempty"`
	RequireComment     bool     `json:"require_comment,omitempty"`
	AllowSelfApproval  bool     `json:"allow_self_approval,omitempty"`
}

type OnboardingAssignmentRule struct {
	Mode      string   `json:"mode"`
	Selectors []string `json:"selectors,omitempty"`
}

type OnboardingInstancePolicy string

const (
	OnboardingSingletonPerSubject OnboardingInstancePolicy = "singleton_per_subject"
	OnboardingRepeatable          OnboardingInstancePolicy = "repeatable"
)

type OnboardingStepKind string

type OnboardingRenderMode string

const (
	OnboardingStepForm     OnboardingStepKind = "form"
	OnboardingStepAction   OnboardingStepKind = "action"
	OnboardingStepReview   OnboardingStepKind = "review"
	OnboardingStepApproval OnboardingStepKind = "approval"
	OnboardingStepInfo     OnboardingStepKind = "info"
)

const (
	OnboardingRenderMetadata OnboardingRenderMode = "metadata"
	OnboardingRenderHybrid   OnboardingRenderMode = "hybrid"
	OnboardingRenderCustom   OnboardingRenderMode = "custom"
)

type OnboardingManifestProvider interface {
	OnboardingFlowManifests() []OnboardingManifest
}

var onboardingKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,79}$`)

func ValidateOnboardingManifest(manifest OnboardingManifest) error {
	if !onboardingKeyPattern.MatchString(manifest.OwnerModule) || !onboardingKeyPattern.MatchString(manifest.FlowKey) {
		return fmt.Errorf("owner_module and flow_key must be normalized snake-case keys")
	}
	if strings.TrimSpace(manifest.Version) == "" || strings.TrimSpace(manifest.Title) == "" {
		return fmt.Errorf("version and title are required")
	}
	if !onboardingKeyPattern.MatchString(manifest.Subject.Module) || !onboardingKeyPattern.MatchString(manifest.Subject.Resource) {
		return fmt.Errorf("subject module and resource are required normalized keys")
	}
	if manifest.InstancePolicy != OnboardingSingletonPerSubject && manifest.InstancePolicy != OnboardingRepeatable {
		return fmt.Errorf("unsupported instance policy %q", manifest.InstancePolicy)
	}
	if len(manifest.Groups) == 0 {
		return fmt.Errorf("at least one group is required")
	}

	groups := map[string]struct{}{}
	steps := map[string]OnboardingStep{}
	var visitGroup func(OnboardingGroup) error
	visitGroup = func(group OnboardingGroup) error {
		if !onboardingKeyPattern.MatchString(group.Key) || strings.TrimSpace(group.Label) == "" {
			return fmt.Errorf("group key and label are required")
		}
		if _, exists := groups[group.Key]; exists {
			return fmt.Errorf("duplicate group key %q", group.Key)
		}
		groups[group.Key] = struct{}{}
		if len(group.Groups) == 0 && len(group.Steps) == 0 {
			return fmt.Errorf("group %q has no children", group.Key)
		}
		for _, step := range group.Steps {
			if err := validateOnboardingStep(step); err != nil {
				return err
			}
			if _, exists := steps[step.Key]; exists {
				return fmt.Errorf("duplicate step key %q", step.Key)
			}
			steps[step.Key] = step
		}
		for _, child := range group.Groups {
			if err := visitGroup(child); err != nil {
				return err
			}
		}
		return nil
	}
	for _, group := range manifest.Groups {
		if err := visitGroup(group); err != nil {
			return err
		}
	}
	if len(steps) == 0 {
		return fmt.Errorf("at least one actionable step is required")
	}

	for key, step := range steps {
		for _, dependency := range step.DependsOn {
			if dependency == key {
				return fmt.Errorf("step %q depends on itself", key)
			}
			if _, exists := steps[dependency]; !exists {
				return fmt.Errorf("step %q depends on unknown step %q", key, dependency)
			}
		}
		if step.RemediationStep != "" {
			if _, exists := steps[step.RemediationStep]; !exists {
				return fmt.Errorf("step %q has unknown remediation step %q", key, step.RemediationStep)
			}
		}
	}
	if cycle := onboardingDependencyCycle(steps); len(cycle) > 0 {
		return fmt.Errorf("step dependency cycle: %s", strings.Join(cycle, " -> "))
	}
	return nil
}

func validateOnboardingStep(step OnboardingStep) error {
	if !onboardingKeyPattern.MatchString(step.Key) || strings.TrimSpace(step.Label) == "" {
		return fmt.Errorf("step key and label are required")
	}
	switch step.Kind {
	case OnboardingStepForm, OnboardingStepAction, OnboardingStepReview, OnboardingStepApproval, OnboardingStepInfo:
	default:
		return fmt.Errorf("step %q has unsupported kind %q", step.Key, step.Kind)
	}
	switch step.RenderMode {
	case OnboardingRenderMetadata:
		if step.FormDefinition == nil {
			return fmt.Errorf("metadata step %q requires form_definition", step.Key)
		}
		if strings.TrimSpace(step.RendererKey) != "" {
			return fmt.Errorf("metadata step %q must not declare renderer_key", step.Key)
		}
	case OnboardingRenderHybrid:
		if step.FormDefinition == nil || strings.TrimSpace(step.RendererKey) == "" {
			return fmt.Errorf("hybrid step %q requires form_definition and renderer_key", step.Key)
		}
	case OnboardingRenderCustom:
		if strings.TrimSpace(step.RendererKey) == "" {
			return fmt.Errorf("custom step %q requires renderer_key", step.Key)
		}
	default:
		return fmt.Errorf("step %q has unsupported render_mode %q", step.Key, step.RenderMode)
	}
	if step.FormDefinition != nil {
		if err := validateOnboardingFormDefinition(step.Key, *step.FormDefinition); err != nil {
			return err
		}
	}
	if step.Kind == OnboardingStepApproval {
		if step.Approval == nil || len(step.Approval.CandidateSelectors) == 0 {
			return fmt.Errorf("approval step %q requires an approval policy and candidates", step.Key)
		}
		if strings.TrimSpace(step.RemediationStep) == "" {
			return fmt.Errorf("approval step %q requires remediation_step", step.Key)
		}
	}
	return nil
}

func validateOnboardingFormDefinition(stepKey string, definition OnboardingFormDefinition) error {
	if !onboardingKeyPattern.MatchString(definition.Key) || strings.TrimSpace(definition.Version) == "" || len(definition.Fields) == 0 {
		return fmt.Errorf("step %q has invalid form_definition key, version, or fields", stepKey)
	}
	seen := map[string]struct{}{}
	for _, field := range definition.Fields {
		if !onboardingKeyPattern.MatchString(field.Key) || strings.TrimSpace(field.Label) == "" || strings.TrimSpace(field.Type) == "" {
			return fmt.Errorf("step %q has invalid form field", stepKey)
		}
		if _, exists := seen[field.Key]; exists {
			return fmt.Errorf("step %q has duplicate form field %q", stepKey, field.Key)
		}
		seen[field.Key] = struct{}{}
	}
	return nil
}

func onboardingDependencyCycle(steps map[string]OnboardingStep) []string {
	state := map[string]uint8{}
	stack := []string{}
	var walk func(string) []string
	walk = func(key string) []string {
		state[key] = 1
		stack = append(stack, key)
		dependencies := append([]string(nil), steps[key].DependsOn...)
		sort.Strings(dependencies)
		for _, dependency := range dependencies {
			if state[dependency] == 1 {
				for index, item := range stack {
					if item == dependency {
						return append(append([]string(nil), stack[index:]...), dependency)
					}
				}
			}
			if state[dependency] == 0 {
				if cycle := walk(dependency); len(cycle) > 0 {
					return cycle
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[key] = 2
		return nil
	}
	keys := make([]string, 0, len(steps))
	for key := range steps {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if state[key] == 0 {
			if cycle := walk(key); len(cycle) > 0 {
				return cycle
			}
		}
	}
	return nil
}
