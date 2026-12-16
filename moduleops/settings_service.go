package moduleops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var ErrSettingVersionConflict = errors.New("module setting version conflict")

// SettingSubject identifies the authenticated ownership chain used to resolve
// settings. Callers populate these IDs from trusted runtime context, never
// client-supplied tenant fields.
type SettingSubject struct {
	AppID    string
	TenantID string
	UserID   string
}

// SettingsStore is the repository boundary for persisted setting values.
type SettingsStore interface {
	ListValues(ctx context.Context, module, key string, subject SettingSubject) ([]ScopedSettingValue, error)
}

// SettingsWriteStore persists setting changes and their audit versions inside
// a repository implementation.
type SettingsWriteStore interface {
	UpsertValue(ctx context.Context, module, key string, value ScopedSettingValue, expectedVersion int64, actor string) (ScopedSettingValue, error)
	DeactivateValue(ctx context.Context, module, key string, scope SettingScope, scopeID string, expectedVersion int64, actor string) error
}

// SettingsTransactionStore lets SettingsManager apply a validated batch in one
// repository transaction. Implementations carry the transaction through the
// context so individual writes remain repository-owned.
type SettingsTransactionStore interface {
	WithinSettingsTransaction(ctx context.Context, operation func(context.Context) error) error
}

type SettingInput struct {
	Value           json.RawMessage
	SecretRef       string
	ExpectedVersion int64
}

type SettingMutation struct {
	Key             string
	Value           json.RawMessage
	SecretRef       string
	Clear           bool
	ExpectedVersion int64
}

// SettingsManager validates trusted scope context before repository writes.
type SettingsManager struct {
	module      string
	definitions map[string]SettingDefinition
	store       SettingsWriteStore
}

func NewSettingsManager(module string, definitions []SettingDefinition, store SettingsWriteStore) (*SettingsManager, error) {
	module = strings.TrimSpace(module)
	if !stableNamePattern.MatchString(module) {
		return nil, fmt.Errorf("module %q is not a stable key", module)
	}
	if store == nil {
		return nil, fmt.Errorf("settings write store is required")
	}
	if err := ValidateSettingDefinitions(definitions); err != nil {
		return nil, err
	}
	byKey := make(map[string]SettingDefinition, len(definitions))
	for _, definition := range definitions {
		byKey[definition.Key] = definition
	}
	return &SettingsManager{module: module, definitions: byKey, store: store}, nil
}

func (manager *SettingsManager) Set(ctx context.Context, key string, scope SettingScope, subject SettingSubject, input SettingInput, actor string) (ScopedSettingValue, error) {
	definition, scopeID, err := manager.writeContext(key, scope, subject, actor)
	if err != nil {
		return ScopedSettingValue{}, err
	}
	value := ScopedSettingValue{Scope: scope, ScopeID: scopeID, Value: cloneJSON(input.Value), SecretRef: strings.TrimSpace(input.SecretRef)}
	if err := validateScopedSettingValue(definition, value); err != nil {
		return ScopedSettingValue{}, fmt.Errorf("setting %q: %w", key, err)
	}
	saved, err := manager.store.UpsertValue(ctx, manager.module, definition.Key, value, input.ExpectedVersion, strings.TrimSpace(actor))
	if err != nil {
		return ScopedSettingValue{}, fmt.Errorf("write setting %q: %w", key, err)
	}
	if saved.Scope != scope || saved.ScopeID != scopeID {
		return ScopedSettingValue{}, fmt.Errorf("write setting %q: repository returned a foreign scope", key)
	}
	if err := validateScopedSettingValue(definition, saved); err != nil {
		return ScopedSettingValue{}, fmt.Errorf("write setting %q: repository returned an invalid value: %w", key, err)
	}
	return saved, nil
}

func (manager *SettingsManager) Clear(ctx context.Context, key string, scope SettingScope, subject SettingSubject, expectedVersion int64, actor string) error {
	definition, scopeID, err := manager.writeContext(key, scope, subject, actor)
	if err != nil {
		return err
	}
	if err := manager.store.DeactivateValue(ctx, manager.module, definition.Key, scope, scopeID, expectedVersion, strings.TrimSpace(actor)); err != nil {
		return fmt.Errorf("clear setting %q: %w", key, err)
	}
	return nil
}

// Apply validates an entire mutation batch before writing and commits it as a
// single transaction. Duplicate keys are rejected to keep version semantics
// deterministic.
func (manager *SettingsManager) Apply(ctx context.Context, scope SettingScope, subject SettingSubject, mutations []SettingMutation, actor string) error {
	if len(mutations) == 0 {
		return fmt.Errorf("at least one setting mutation is required")
	}
	seen := make(map[string]struct{}, len(mutations))
	for _, mutation := range mutations {
		key := strings.TrimSpace(mutation.Key)
		if _, exists := seen[key]; exists {
			return fmt.Errorf("setting %q appears more than once", key)
		}
		seen[key] = struct{}{}
		definition, scopeID, err := manager.writeContext(key, scope, subject, actor)
		if err != nil {
			return err
		}
		if mutation.ExpectedVersion < 0 {
			return fmt.Errorf("setting %q expected version cannot be negative", key)
		}
		if mutation.Clear {
			if len(mutation.Value) != 0 || strings.TrimSpace(mutation.SecretRef) != "" {
				return fmt.Errorf("setting %q clear mutation cannot include a value", key)
			}
			continue
		}
		value := ScopedSettingValue{Scope: scope, ScopeID: scopeID, Value: cloneJSON(mutation.Value), SecretRef: strings.TrimSpace(mutation.SecretRef)}
		if err := validateScopedSettingValue(definition, value); err != nil {
			return fmt.Errorf("setting %q: %w", key, err)
		}
	}

	transactional, ok := manager.store.(SettingsTransactionStore)
	if !ok {
		return fmt.Errorf("settings store does not support atomic mutation batches")
	}
	return transactional.WithinSettingsTransaction(ctx, func(txContext context.Context) error {
		for _, mutation := range mutations {
			if mutation.Clear {
				if err := manager.Clear(txContext, mutation.Key, scope, subject, mutation.ExpectedVersion, actor); err != nil {
					return err
				}
				continue
			}
			if _, err := manager.Set(txContext, mutation.Key, scope, subject, SettingInput{
				Value: mutation.Value, SecretRef: mutation.SecretRef, ExpectedVersion: mutation.ExpectedVersion,
			}, actor); err != nil {
				return err
			}
		}
		return nil
	})
}

func (manager *SettingsManager) writeContext(key string, scope SettingScope, subject SettingSubject, actor string) (SettingDefinition, string, error) {
	if manager == nil || manager.store == nil {
		return SettingDefinition{}, "", fmt.Errorf("settings manager is not configured")
	}
	if strings.TrimSpace(actor) == "" {
		return SettingDefinition{}, "", fmt.Errorf("settings actor is required")
	}
	definition, exists := manager.definitions[strings.TrimSpace(key)]
	if !exists {
		return SettingDefinition{}, "", fmt.Errorf("setting %q is not declared by module %q", key, manager.module)
	}
	if !containsSettingScope(definition.AllowedScopes, scope) {
		return SettingDefinition{}, "", fmt.Errorf("setting %q does not allow scope %q", key, scope)
	}
	scopeID := subject.scopeID(scope)
	if scopeID == "" {
		return SettingDefinition{}, "", fmt.Errorf("setting %q scope %q is unavailable for the authenticated subject", key, scope)
	}
	return definition, scopeID, nil
}

func containsSettingScope(scopes []SettingScope, expected SettingScope) bool {
	for _, scope := range scopes {
		if scope == expected {
			return true
		}
	}
	return false
}

// SettingsResolver applies declared setting precedence to repository values.
type SettingsResolver struct {
	module      string
	definitions map[string]SettingDefinition
	store       SettingsStore
}

type SettingSnapshot struct {
	Definition     SettingDefinition
	Resolved       ResolvedSetting
	Found          bool
	TenantOverride *ScopedSettingValue
}

// SettingsReader exposes declared settings and their effective values through
// a service boundary suitable for shared HTTP and UI adapters.
type SettingsReader struct {
	module      string
	definitions []SettingDefinition
	store       SettingsStore
}

func NewSettingsReader(module string, definitions []SettingDefinition, store SettingsStore) (*SettingsReader, error) {
	if _, err := NewSettingsResolver(module, definitions, store); err != nil {
		return nil, err
	}
	return &SettingsReader{module: strings.TrimSpace(module), definitions: append([]SettingDefinition(nil), definitions...), store: store}, nil
}

func (reader *SettingsReader) Snapshot(ctx context.Context, subject SettingSubject) ([]SettingSnapshot, error) {
	if reader == nil || reader.store == nil {
		return nil, fmt.Errorf("settings reader is not configured")
	}
	snapshots := make([]SettingSnapshot, 0, len(reader.definitions))
	for _, definition := range reader.definitions {
		values, err := reader.store.ListValues(ctx, reader.module, definition.Key, subject)
		if err != nil {
			return nil, fmt.Errorf("list setting %q values: %w", definition.Key, err)
		}
		for _, value := range values {
			expected := subject.scopeID(value.Scope)
			if expected == "" || value.ScopeID != expected {
				return nil, fmt.Errorf("setting %q returned a foreign %s scope", definition.Key, value.Scope)
			}
		}
		resolved, found, err := ResolveSetting(definition, values)
		if err != nil {
			return nil, fmt.Errorf("resolve setting %q: %w", definition.Key, err)
		}
		snapshot := SettingSnapshot{Definition: definition, Resolved: resolved, Found: found}
		for i := range values {
			if values[i].Scope == SettingScopeTenant {
				value := values[i]
				snapshot.TenantOverride = &value
				break
			}
		}
		snapshots = append(snapshots, snapshot)
	}
	return snapshots, nil
}

func NewSettingsResolver(module string, definitions []SettingDefinition, store SettingsStore) (*SettingsResolver, error) {
	module = strings.TrimSpace(module)
	if !stableNamePattern.MatchString(module) {
		return nil, fmt.Errorf("module %q is not a stable key", module)
	}
	if store == nil {
		return nil, fmt.Errorf("settings store is required")
	}
	if err := ValidateSettingDefinitions(definitions); err != nil {
		return nil, err
	}
	byKey := make(map[string]SettingDefinition, len(definitions))
	for _, definition := range definitions {
		byKey[definition.Key] = definition
	}
	return &SettingsResolver{module: module, definitions: byKey, store: store}, nil
}

func (resolver *SettingsResolver) Resolve(ctx context.Context, key string, subject SettingSubject) (ResolvedSetting, bool, error) {
	if resolver == nil || resolver.store == nil {
		return ResolvedSetting{}, false, fmt.Errorf("settings resolver is not configured")
	}
	definition, exists := resolver.definitions[strings.TrimSpace(key)]
	if !exists {
		return ResolvedSetting{}, false, fmt.Errorf("setting %q is not declared by module %q", key, resolver.module)
	}
	values, err := resolver.store.ListValues(ctx, resolver.module, definition.Key, subject)
	if err != nil {
		return ResolvedSetting{}, false, fmt.Errorf("list setting %q values: %w", definition.Key, err)
	}
	for _, value := range values {
		expected := subject.scopeID(value.Scope)
		if strings.TrimSpace(expected) == "" {
			return ResolvedSetting{}, false, fmt.Errorf("setting %q scope %q is unavailable for this subject", definition.Key, value.Scope)
		}
		if value.ScopeID != expected {
			return ResolvedSetting{}, false, fmt.Errorf("setting %q returned a foreign %s scope", definition.Key, value.Scope)
		}
	}
	return ResolveSetting(definition, values)
}

func (subject SettingSubject) scopeID(scope SettingScope) string {
	switch scope {
	case SettingScopeApp:
		return strings.TrimSpace(subject.AppID)
	case SettingScopeTenant:
		return strings.TrimSpace(subject.TenantID)
	case SettingScopeUser:
		return strings.TrimSpace(subject.UserID)
	default:
		return ""
	}
}
