package modulelifecycle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

type PurgeDisposition string

const (
	PurgeDelete             PurgeDisposition = "delete"
	PurgeAnonymize          PurgeDisposition = "anonymize"
	PurgeRetainWithEvidence PurgeDisposition = "retain_with_evidence"
	PurgeRetainIndefinitely PurgeDisposition = "retain_indefinitely"
)

type PurgeScope string

const (
	PurgeTenantScope PurgeScope = "tenant"
	PurgeAppScope    PurgeScope = "app"
)

type AnonymizeColumn struct {
	Column      string
	Replacement string
	SetNull     bool
}

type PurgeStep struct {
	Key                       string
	Table                     string
	Scope                     PurgeScope
	ScopeColumn               string
	CursorColumns             []string
	RetentionAnchorColumn     string
	AfterRetentionDisposition PurgeDisposition
	Order                     int
	Disposition               PurgeDisposition
	RetentionClass            string
	EligibilityPolicy         string
	AnonymizeColumns          []AnonymizeColumn
}

type PurgeManifest struct {
	Module  string
	Version string
	Steps   []PurgeStep
}

type PurgeManifestProvider interface {
	PurgeManifest() PurgeManifest
}

var identifierPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func (manifest PurgeManifest) Validate() error {
	if !identifierPattern.MatchString(strings.TrimSpace(manifest.Module)) {
		return fmt.Errorf("purge manifest module %q is invalid", manifest.Module)
	}
	if strings.TrimSpace(manifest.Version) == "" {
		return fmt.Errorf("purge manifest version is required")
	}
	if len(manifest.Steps) == 0 {
		return fmt.Errorf("purge manifest requires at least one step")
	}
	keys, tables := map[string]struct{}{}, map[string]struct{}{}
	lastOrder := -1
	for index, step := range manifest.normalizedSteps() {
		if !identifierPattern.MatchString(step.Key) || !identifierPattern.MatchString(step.Table) || !identifierPattern.MatchString(step.ScopeColumn) {
			return fmt.Errorf("purge manifest step %d has an invalid key, table, or scope column", index)
		}
		if len(step.CursorColumns) == 0 {
			return fmt.Errorf("purge step %q requires cursor columns", step.Key)
		}
		cursorColumns := map[string]struct{}{}
		for _, column := range step.CursorColumns {
			if !identifierPattern.MatchString(column) {
				return fmt.Errorf("purge step %q has invalid cursor column %q", step.Key, column)
			}
			if _, exists := cursorColumns[column]; exists {
				return fmt.Errorf("purge step %q has duplicate cursor column %q", step.Key, column)
			}
			cursorColumns[column] = struct{}{}
		}
		if _, exists := keys[step.Key]; exists {
			return fmt.Errorf("duplicate purge step key %q", step.Key)
		}
		if _, exists := tables[step.Table]; exists {
			return fmt.Errorf("duplicate purge table %q", step.Table)
		}
		keys[step.Key], tables[step.Table] = struct{}{}, struct{}{}
		if step.Order < 0 || step.Order == lastOrder {
			return fmt.Errorf("purge step %q requires a unique non-negative order", step.Key)
		}
		lastOrder = step.Order
		if step.Scope != PurgeTenantScope && step.Scope != PurgeAppScope {
			return fmt.Errorf("purge step %q has invalid scope %q", step.Key, step.Scope)
		}
		switch step.Disposition {
		case PurgeDelete:
			if len(step.AnonymizeColumns) != 0 {
				return fmt.Errorf("delete purge step %q cannot define anonymization", step.Key)
			}
		case PurgeAnonymize:
			if len(step.AnonymizeColumns) == 0 {
				return fmt.Errorf("anonymize purge step %q requires columns", step.Key)
			}
			if step.RetentionClass != "" && strings.TrimSpace(step.RetentionClass) == "" {
				return fmt.Errorf("anonymize purge step %q has invalid retention class", step.Key)
			}
			for _, column := range step.AnonymizeColumns {
				if !identifierPattern.MatchString(column.Column) || (!column.SetNull && column.Replacement == "") {
					return fmt.Errorf("anonymize purge step %q has an invalid column rule", step.Key)
				}
			}
		case PurgeRetainWithEvidence:
			if strings.TrimSpace(step.RetentionClass) == "" {
				return fmt.Errorf("retained purge step %q requires a retention class", step.Key)
			}
		case PurgeRetainIndefinitely:
			if strings.TrimSpace(step.RetentionClass) == "" {
				return fmt.Errorf("indefinitely retained purge step %q requires a retention class", step.Key)
			}
			if step.AfterRetentionDisposition != "" {
				return fmt.Errorf("indefinitely retained purge step %q cannot define a post-retention disposition", step.Key)
			}
			if len(step.AnonymizeColumns) != 0 {
				return fmt.Errorf("indefinitely retained purge step %q cannot define anonymization", step.Key)
			}
		default:
			return fmt.Errorf("purge step %q has invalid disposition %q", step.Key, step.Disposition)
		}
		if strings.TrimSpace(step.RetentionClass) != "" {
			if !identifierPattern.MatchString(step.RetentionAnchorColumn) {
				return fmt.Errorf("retained purge step %q requires a retention anchor column", step.Key)
			}
			if step.Disposition != PurgeRetainIndefinitely && step.AfterRetentionDisposition != PurgeDelete && step.AfterRetentionDisposition != PurgeAnonymize {
				return fmt.Errorf("retained purge step %q requires a post-retention disposition", step.Key)
			}
		}
		if step.EligibilityPolicy != "" && !identifierPattern.MatchString(step.EligibilityPolicy) {
			return fmt.Errorf("purge step %q has invalid eligibility policy", step.Key)
		}
	}
	return nil
}

func (manifest PurgeManifest) ValidateWithEligibility(registry *PurgeEligibilityRegistry) error {
	if err := manifest.Validate(); err != nil {
		return err
	}
	for _, step := range manifest.Steps {
		if step.EligibilityPolicy != "" && !registry.Registered(step.EligibilityPolicy) {
			return fmt.Errorf("purge step %q eligibility policy %q has no registered evaluator", step.Key, step.EligibilityPolicy)
		}
	}
	return nil
}

func (manifest PurgeManifest) Hash() (string, error) {
	if err := manifest.Validate(); err != nil {
		return "", err
	}
	manifest.Steps = manifest.normalizedSteps()
	raw, err := json.Marshal(manifest)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:]), nil
}

func (manifest PurgeManifest) normalizedSteps() []PurgeStep {
	steps := append([]PurgeStep(nil), manifest.Steps...)
	sort.Slice(steps, func(i, j int) bool { return steps[i].Order < steps[j].Order })
	return steps
}
