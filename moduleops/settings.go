package moduleops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
)

type SettingScope string

const (
	SettingScopeApp    SettingScope = "app"
	SettingScopeTenant SettingScope = "tenant"
	SettingScopeUser   SettingScope = "user"
)

type SettingValueType string

const (
	SettingTypeString  SettingValueType = "string"
	SettingTypeNumber  SettingValueType = "number"
	SettingTypeBoolean SettingValueType = "boolean"
	SettingTypeJSON    SettingValueType = "json"
)

// SettingControl is a provider-neutral UI hint. It describes how an
// operational setting is edited without coupling Base to a frontend toolkit.
type SettingControl string

const (
	SettingControlText            SettingControl = "text"
	SettingControlNumber          SettingControl = "number"
	SettingControlToggle          SettingControl = "toggle"
	SettingControlSelect          SettingControl = "select"
	SettingControlMultiSelect     SettingControl = "multi_select"
	SettingControlJSON            SettingControl = "json"
	SettingControlDuration        SettingControl = "duration"
	SettingControlSecretReference SettingControl = "secret_reference"
)

// SettingOption is one stable value exposed by a select control.
type SettingOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// SettingPresentation supplies enough metadata for a shared settings client
// to render a useful form. An empty presentation remains valid during the
// compatibility rollout for descriptors that predate generated settings UI.
type SettingPresentation struct {
	Category    string          `json:"category"`
	Label       string          `json:"label"`
	Description string          `json:"description"`
	HelpText    string          `json:"help_text,omitempty"`
	Placeholder string          `json:"placeholder,omitempty"`
	Unit        string          `json:"unit,omitempty"`
	Order       int             `json:"order"`
	Control     SettingControl  `json:"control"`
	Options     []SettingOption `json:"options,omitempty"`
	Advanced    bool            `json:"advanced,omitempty"`
}

// SettingValidation applies to defaults and every non-secret value written
// through SettingsManager. Numeric bounds are inclusive.
type SettingValidation struct {
	Required  bool     `json:"required,omitempty"`
	Min       *float64 `json:"min,omitempty"`
	Max       *float64 `json:"max,omitempty"`
	MinLength int      `json:"min_length,omitempty"`
	MaxLength int      `json:"max_length,omitempty"`
	Pattern   string   `json:"pattern,omitempty"`
}

// SettingValueValidator adds module-owned semantic validation after Base has
// validated the declared JSON type and generic constraints. Validators must be
// deterministic and side-effect free; they never receive tenant context.
type SettingValueValidator func(json.RawMessage) error

// SettingDefinition declares where a setting may be overridden and the exact
// precedence used to resolve it. SecretReference means values contain only a
// reference to the configured secret provider, never secret material.
type SettingDefinition struct {
	Key             string
	Type            SettingValueType
	AllowedScopes   []SettingScope
	Precedence      []SettingScope
	Default         json.RawMessage
	SecretReference bool
	Presentation    SettingPresentation
	Validation      SettingValidation
	ValueValidator  SettingValueValidator
}

type ScopedSettingValue struct {
	Scope     SettingScope
	ScopeID   string
	Value     json.RawMessage
	SecretRef string
	Version   int64
}

type ResolvedSetting struct {
	Value     json.RawMessage
	SecretRef string
	Scope     SettingScope
	ScopeID   string
	Version   int64
	Default   bool
}

// SettingDefault converts a JSON literal into an isolated setting default.
// Descriptor validation remains responsible for checking that the literal
// matches the declared setting type.
func SettingDefault(literal string) json.RawMessage {
	return json.RawMessage(append([]byte(nil), literal...))
}

func ValidateSettingDefinitions(definitions []SettingDefinition) error {
	seen := map[string]struct{}{}
	for _, definition := range definitions {
		if !stableNamePattern.MatchString(strings.TrimSpace(definition.Key)) {
			return fmt.Errorf("setting key %q is not a stable key", definition.Key)
		}
		if _, exists := seen[definition.Key]; exists {
			return fmt.Errorf("duplicate setting key %q", definition.Key)
		}
		seen[definition.Key] = struct{}{}
		if !knownSettingType(definition.Type) {
			return fmt.Errorf("setting %q has invalid type %q", definition.Key, definition.Type)
		}
		allowed, err := validateScopeList(definition.Key, "allowed scopes", definition.AllowedScopes)
		if err != nil {
			return err
		}
		if len(allowed) == 0 {
			return fmt.Errorf("setting %q must allow at least one scope", definition.Key)
		}
		precedence, err := validateScopeList(definition.Key, "precedence", definition.Precedence)
		if err != nil {
			return err
		}
		if len(precedence) != len(allowed) {
			return fmt.Errorf("setting %q precedence must contain every allowed scope", definition.Key)
		}
		for scope := range allowed {
			if _, exists := precedence[scope]; !exists {
				return fmt.Errorf("setting %q precedence is missing scope %q", definition.Key, scope)
			}
		}
		if err := validateSettingPresentation(definition); err != nil {
			return fmt.Errorf("setting %q presentation: %w", definition.Key, err)
		}
		if err := validateSettingValidation(definition.Validation); err != nil {
			return fmt.Errorf("setting %q validation: %w", definition.Key, err)
		}
		if definition.ValueValidator != nil && definition.Type != SettingTypeJSON {
			return fmt.Errorf("setting %q custom value validation requires json type", definition.Key)
		}
		if len(definition.Default) > 0 {
			if definition.SecretReference {
				return fmt.Errorf("setting %q secret references cannot have a default", definition.Key)
			}
			if err := validateSettingJSONType(definition.Type, definition.Default); err != nil {
				return fmt.Errorf("setting %q default: %w", definition.Key, err)
			}
			if err := validateSettingConstraints(definition, definition.Default); err != nil {
				return fmt.Errorf("setting %q default: %w", definition.Key, err)
			}
			if definition.ValueValidator != nil {
				if err := definition.ValueValidator(cloneJSON(definition.Default)); err != nil {
					return fmt.Errorf("setting %q default: %w", definition.Key, err)
				}
			}
		}
		if definition.Validation.Required && len(definition.Default) == 0 && !definition.SecretReference {
			return fmt.Errorf("setting %q required settings must declare a default", definition.Key)
		}
	}
	return nil
}

// ResolveSetting resolves one documented shape using the definition's exact
// precedence order. The first scope in Precedence has highest priority.
func ResolveSetting(definition SettingDefinition, values []ScopedSettingValue) (ResolvedSetting, bool, error) {
	if err := ValidateSettingDefinitions([]SettingDefinition{definition}); err != nil {
		return ResolvedSetting{}, false, err
	}
	byScope := make(map[SettingScope]ScopedSettingValue, len(values))
	allowed := make(map[SettingScope]struct{}, len(definition.AllowedScopes))
	for _, scope := range definition.AllowedScopes {
		allowed[scope] = struct{}{}
	}
	for _, value := range values {
		if _, exists := allowed[value.Scope]; !exists {
			return ResolvedSetting{}, false, fmt.Errorf("setting %q does not allow scope %q", definition.Key, value.Scope)
		}
		if strings.TrimSpace(value.ScopeID) == "" {
			return ResolvedSetting{}, false, fmt.Errorf("setting %q scope %q requires a scope ID", definition.Key, value.Scope)
		}
		if _, exists := byScope[value.Scope]; exists {
			return ResolvedSetting{}, false, fmt.Errorf("setting %q has multiple values for scope %q", definition.Key, value.Scope)
		}
		if err := validateScopedSettingValue(definition, value); err != nil {
			return ResolvedSetting{}, false, fmt.Errorf("setting %q scope %q: %w", definition.Key, value.Scope, err)
		}
		byScope[value.Scope] = value
	}
	for _, scope := range definition.Precedence {
		if value, exists := byScope[scope]; exists {
			return ResolvedSetting{Value: cloneJSON(value.Value), SecretRef: value.SecretRef, Scope: scope, ScopeID: value.ScopeID, Version: value.Version}, true, nil
		}
	}
	if len(definition.Default) == 0 {
		return ResolvedSetting{}, false, nil
	}
	return ResolvedSetting{Value: cloneJSON(definition.Default), Default: true}, true, nil
}

func validateScopedSettingValue(definition SettingDefinition, value ScopedSettingValue) error {
	if definition.SecretReference {
		if strings.TrimSpace(value.SecretRef) == "" {
			return fmt.Errorf("secret reference is required")
		}
		if len(value.Value) != 0 {
			return fmt.Errorf("secret settings cannot contain inline values")
		}
		return nil
	}
	if strings.TrimSpace(value.SecretRef) != "" {
		return fmt.Errorf("secret reference is not allowed")
	}
	if err := validateSettingJSONType(definition.Type, value.Value); err != nil {
		return err
	}
	if err := validateSettingConstraints(definition, value.Value); err != nil {
		return err
	}
	if definition.ValueValidator != nil {
		return definition.ValueValidator(cloneJSON(value.Value))
	}
	return nil
}

func validateSettingPresentation(definition SettingDefinition) error {
	presentation := definition.Presentation
	if presentation.Control == "" && strings.TrimSpace(presentation.Category) == "" && strings.TrimSpace(presentation.Label) == "" && len(presentation.Options) == 0 {
		return nil
	}
	if strings.TrimSpace(presentation.Category) == "" || strings.TrimSpace(presentation.Label) == "" {
		return fmt.Errorf("category and label are required")
	}
	switch presentation.Control {
	case SettingControlText, SettingControlNumber, SettingControlToggle, SettingControlSelect,
		SettingControlMultiSelect, SettingControlJSON, SettingControlDuration, SettingControlSecretReference:
	default:
		return fmt.Errorf("unknown control %q", presentation.Control)
	}
	if definition.SecretReference != (presentation.Control == SettingControlSecretReference) {
		return fmt.Errorf("secret-reference settings must use the secret_reference control exclusively")
	}
	switch presentation.Control {
	case SettingControlToggle:
		if definition.Type != SettingTypeBoolean {
			return fmt.Errorf("toggle control requires boolean type")
		}
	case SettingControlNumber, SettingControlDuration:
		if definition.Type != SettingTypeNumber {
			return fmt.Errorf("%s control requires number type", presentation.Control)
		}
	case SettingControlText, SettingControlSelect, SettingControlSecretReference:
		if definition.Type != SettingTypeString {
			return fmt.Errorf("%s control requires string type", presentation.Control)
		}
	case SettingControlMultiSelect:
		if definition.Type != SettingTypeJSON {
			return fmt.Errorf("multi_select control requires json type")
		}
	case SettingControlJSON:
		if definition.Type != SettingTypeJSON {
			return fmt.Errorf("json control requires json type")
		}
	}
	if (presentation.Control == SettingControlSelect || presentation.Control == SettingControlMultiSelect) && len(presentation.Options) == 0 {
		return fmt.Errorf("%s control requires options", presentation.Control)
	}
	seen := map[string]struct{}{}
	for _, option := range presentation.Options {
		value := strings.TrimSpace(option.Value)
		if value == "" || strings.TrimSpace(option.Label) == "" {
			return fmt.Errorf("option value and label are required")
		}
		if _, exists := seen[value]; exists {
			return fmt.Errorf("duplicate option %q", value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func validateSettingValidation(validation SettingValidation) error {
	if validation.Min != nil && validation.Max != nil && *validation.Min > *validation.Max {
		return fmt.Errorf("minimum cannot exceed maximum")
	}
	if validation.MinLength < 0 || validation.MaxLength < 0 {
		return fmt.Errorf("length bounds cannot be negative")
	}
	if validation.MaxLength > 0 && validation.MinLength > validation.MaxLength {
		return fmt.Errorf("minimum length cannot exceed maximum length")
	}
	if validation.Pattern != "" {
		if _, err := regexp.Compile(validation.Pattern); err != nil {
			return fmt.Errorf("invalid pattern: %w", err)
		}
	}
	return nil
}

func validateSettingConstraints(definition SettingDefinition, raw json.RawMessage) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	validation := definition.Validation
	switch typed := value.(type) {
	case string:
		length := len([]rune(typed))
		if validation.Required && strings.TrimSpace(typed) == "" {
			return fmt.Errorf("value is required")
		}
		if validation.MinLength > 0 && length < validation.MinLength {
			return fmt.Errorf("value length must be at least %d", validation.MinLength)
		}
		if validation.MaxLength > 0 && length > validation.MaxLength {
			return fmt.Errorf("value length must be at most %d", validation.MaxLength)
		}
		if validation.Pattern != "" && !regexp.MustCompile(validation.Pattern).MatchString(typed) {
			return fmt.Errorf("value does not match required pattern")
		}
	case json.Number:
		number, err := typed.Float64()
		if err != nil {
			return fmt.Errorf("invalid number: %w", err)
		}
		if validation.Min != nil && number < *validation.Min {
			return fmt.Errorf("value must be at least %v", *validation.Min)
		}
		if validation.Max != nil && number > *validation.Max {
			return fmt.Errorf("value must be at most %v", *validation.Max)
		}
	case []any:
		if validation.Required && len(typed) == 0 {
			return fmt.Errorf("at least one value is required")
		}
	}
	if len(definition.Presentation.Options) > 0 {
		allowed := make(map[string]struct{}, len(definition.Presentation.Options))
		for _, option := range definition.Presentation.Options {
			allowed[option.Value] = struct{}{}
		}
		check := func(candidate string) error {
			if _, ok := allowed[candidate]; !ok {
				return fmt.Errorf("value %q is not an allowed option", candidate)
			}
			return nil
		}
		switch typed := value.(type) {
		case string:
			return check(typed)
		case []any:
			for _, item := range typed {
				candidate, ok := item.(string)
				if !ok {
					return fmt.Errorf("multi-select values must be strings")
				}
				if err := check(candidate); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func knownSettingType(valueType SettingValueType) bool {
	switch valueType {
	case SettingTypeString, SettingTypeNumber, SettingTypeBoolean, SettingTypeJSON:
		return true
	default:
		return false
	}
}

func validateScopeList(key, label string, scopes []SettingScope) (map[SettingScope]struct{}, error) {
	seen := make(map[SettingScope]struct{}, len(scopes))
	for _, scope := range scopes {
		switch scope {
		case SettingScopeApp, SettingScopeTenant, SettingScopeUser:
		default:
			return nil, fmt.Errorf("setting %q %s contains invalid scope %q", key, label, scope)
		}
		if _, exists := seen[scope]; exists {
			return nil, fmt.Errorf("setting %q %s contains duplicate scope %q", key, label, scope)
		}
		seen[scope] = struct{}{}
	}
	return seen, nil
}

func validateSettingJSONType(valueType SettingValueType, raw json.RawMessage) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("invalid JSON: trailing content")
	}
	switch valueType {
	case SettingTypeString:
		if _, ok := value.(string); !ok {
			return fmt.Errorf("value must be a string")
		}
	case SettingTypeNumber:
		if _, ok := value.(json.Number); !ok {
			return fmt.Errorf("value must be a number")
		}
	case SettingTypeBoolean:
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("value must be a boolean")
		}
	case SettingTypeJSON:
		// Any valid JSON value is accepted.
	default:
		return fmt.Errorf("unknown setting type %q", valueType)
	}
	return nil
}

func cloneJSON(value json.RawMessage) json.RawMessage {
	return append(json.RawMessage(nil), value...)
}
