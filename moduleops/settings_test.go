package moduleops

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type settingsWriteStoreStub struct {
	saved        ScopedSettingValue
	module       string
	key          string
	actor        string
	expected     int64
	writes       int
	transactions int
	clearScope   SettingScope
	clearScopeID string
	foreignScope bool
}

func (store *settingsWriteStoreStub) UpsertValue(_ context.Context, module, key string, value ScopedSettingValue, expectedVersion int64, actor string) (ScopedSettingValue, error) {
	store.module = module
	store.key = key
	store.actor = actor
	store.expected = expectedVersion
	store.writes++
	store.saved = value
	store.saved.Version = 1
	if store.foreignScope {
		store.saved.ScopeID = "foreign-tenant"
	}
	return store.saved, nil
}

func (store *settingsWriteStoreStub) DeactivateValue(_ context.Context, _, _ string, scope SettingScope, scopeID string, expectedVersion int64, actor string) error {
	store.clearScope = scope
	store.clearScopeID = scopeID
	store.actor = actor
	store.expected = expectedVersion
	store.writes++
	return nil
}

func (store *settingsWriteStoreStub) WithinSettingsTransaction(ctx context.Context, operation func(context.Context) error) error {
	store.transactions++
	return operation(ctx)
}

func TestResolveSettingUsesDeclaredPrecedence(t *testing.T) {
	definition := SettingDefinition{
		Key: "ui.locale", Type: SettingTypeString,
		AllowedScopes: []SettingScope{SettingScopeApp, SettingScopeTenant, SettingScopeUser},
		Precedence:    []SettingScope{SettingScopeUser, SettingScopeTenant, SettingScopeApp},
		Default:       json.RawMessage(`"en"`),
	}
	resolved, ok, err := ResolveSetting(definition, []ScopedSettingValue{
		{Scope: SettingScopeApp, ScopeID: "app-1", Value: json.RawMessage(`"en"`)},
		{Scope: SettingScopeTenant, ScopeID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", Value: json.RawMessage(`"hi"`)},
		{Scope: SettingScopeUser, ScopeID: "user-1", Value: json.RawMessage(`"fr"`)},
	})
	if err != nil || !ok {
		t.Fatalf("ResolveSetting() = %v, %v, %v", resolved, ok, err)
	}
	if got := string(resolved.Value); got != `"fr"` || resolved.Scope != SettingScopeUser {
		t.Fatalf("resolved = %+v", resolved)
	}
}

func TestSettingsManagerApplyValidatesBatchBeforeWriting(t *testing.T) {
	store := &settingsWriteStoreStub{}
	manager, err := NewSettingsManager("attendance", []SettingDefinition{
		{Key: "attendance.enabled", Type: SettingTypeBoolean, AllowedScopes: []SettingScope{SettingScopeTenant}, Precedence: []SettingScope{SettingScopeTenant}},
		{Key: "attendance.limit", Type: SettingTypeNumber, AllowedScopes: []SettingScope{SettingScopeTenant}, Precedence: []SettingScope{SettingScopeTenant}},
	}, store)
	if err != nil {
		t.Fatalf("NewSettingsManager() error = %v", err)
	}

	err = manager.Apply(context.Background(), SettingScopeTenant, SettingSubject{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"}, []SettingMutation{
		{Key: "attendance.enabled", Value: json.RawMessage(`true`)},
		{Key: "attendance.limit", Value: json.RawMessage(`"not-a-number"`)},
	}, "user-1")
	if err == nil || !strings.Contains(err.Error(), "number") {
		t.Fatalf("Apply() error = %v", err)
	}
	if store.writes != 0 || store.transactions != 0 {
		t.Fatalf("invalid batch performed writes=%d transactions=%d", store.writes, store.transactions)
	}
}

func TestSettingsManagerApplyUsesOneTransactionAndVersions(t *testing.T) {
	store := &settingsWriteStoreStub{}
	manager, err := NewSettingsManager("attendance", []SettingDefinition{
		{Key: "attendance.enabled", Type: SettingTypeBoolean, AllowedScopes: []SettingScope{SettingScopeTenant}, Precedence: []SettingScope{SettingScopeTenant}},
	}, store)
	if err != nil {
		t.Fatalf("NewSettingsManager() error = %v", err)
	}

	err = manager.Apply(context.Background(), SettingScopeTenant, SettingSubject{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"}, []SettingMutation{
		{Key: "attendance.enabled", Value: json.RawMessage(`true`), ExpectedVersion: 7},
	}, "user-1")
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if store.transactions != 1 || store.writes != 1 || store.expected != 7 {
		t.Fatalf("batch transaction=%d writes=%d expected=%d", store.transactions, store.writes, store.expected)
	}
}

func TestSettingsManagerApplyRejectsDuplicateKeys(t *testing.T) {
	store := &settingsWriteStoreStub{}
	manager, err := NewSettingsManager("attendance", []SettingDefinition{
		{Key: "attendance.enabled", Type: SettingTypeBoolean, AllowedScopes: []SettingScope{SettingScopeTenant}, Precedence: []SettingScope{SettingScopeTenant}},
	}, store)
	if err != nil {
		t.Fatalf("NewSettingsManager() error = %v", err)
	}

	err = manager.Apply(context.Background(), SettingScopeTenant, SettingSubject{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"}, []SettingMutation{
		{Key: "attendance.enabled", Value: json.RawMessage(`true`)},
		{Key: "attendance.enabled", Value: json.RawMessage(`false`)},
	}, "user-1")
	if err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Fatalf("Apply() error = %v", err)
	}
	if store.writes != 0 || store.transactions != 0 {
		t.Fatalf("duplicate batch performed writes=%d transactions=%d", store.writes, store.transactions)
	}
}

func TestResolveSettingRejectsUndeclaredScope(t *testing.T) {
	definition := SettingDefinition{
		Key: "jobs.enabled", Type: SettingTypeBoolean,
		AllowedScopes: []SettingScope{SettingScopeTenant},
		Precedence:    []SettingScope{SettingScopeTenant},
	}
	_, _, err := ResolveSetting(definition, []ScopedSettingValue{{
		Scope: SettingScopeUser, ScopeID: "user-1", Value: json.RawMessage(`true`),
	}})
	if err == nil || !strings.Contains(err.Error(), "does not allow") {
		t.Fatalf("ResolveSetting() error = %v", err)
	}
}

func TestSecretReferenceCannotHaveDefault(t *testing.T) {
	err := ValidateSettingDefinitions([]SettingDefinition{{
		Key: "provider.secret", Type: SettingTypeString,
		AllowedScopes: []SettingScope{SettingScopeTenant}, Precedence: []SettingScope{SettingScopeTenant},
		Default: json.RawMessage(`"plaintext"`), SecretReference: true,
	}})
	if err == nil || !strings.Contains(err.Error(), "cannot have a default") {
		t.Fatalf("ValidateSettingDefinitions() error = %v", err)
	}
}

func TestSettingsManagerUsesTrustedSubjectScope(t *testing.T) {
	store := &settingsWriteStoreStub{}
	manager, err := NewSettingsManager("orders", []SettingDefinition{{
		Key: "orders.locale", Type: SettingTypeString,
		AllowedScopes: []SettingScope{SettingScopeTenant}, Precedence: []SettingScope{SettingScopeTenant},
	}}, store)
	if err != nil {
		t.Fatalf("NewSettingsManager() error = %v", err)
	}

	saved, err := manager.Set(context.Background(), "orders.locale", SettingScopeTenant,
		SettingSubject{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"}, SettingInput{Value: json.RawMessage(`"hi"`)}, "user-1")
	if err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	if saved.ScopeID != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f" || store.saved.ScopeID != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f" {
		t.Fatalf("saved scope = %+v", saved)
	}
	if store.module != "orders" || store.key != "orders.locale" || store.actor != "user-1" {
		t.Fatalf("write metadata = module %q key %q actor %q", store.module, store.key, store.actor)
	}

	if err := manager.Clear(context.Background(), "orders.locale", SettingScopeTenant,
		SettingSubject{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"}, 0, "user-1"); err != nil {
		t.Fatalf("Clear() error = %v", err)
	}
	if store.clearScope != SettingScopeTenant || store.clearScopeID != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f" {
		t.Fatalf("cleared scope = %q/%q", store.clearScope, store.clearScopeID)
	}
}

func TestSettingsManagerRejectsUnavailableAndForeignScopes(t *testing.T) {
	store := &settingsWriteStoreStub{}
	manager, err := NewSettingsManager("orders", []SettingDefinition{{
		Key: "orders.locale", Type: SettingTypeString,
		AllowedScopes: []SettingScope{SettingScopeTenant}, Precedence: []SettingScope{SettingScopeTenant},
	}}, store)
	if err != nil {
		t.Fatalf("NewSettingsManager() error = %v", err)
	}

	_, err = manager.Set(context.Background(), "orders.locale", SettingScopeTenant,
		SettingSubject{}, SettingInput{Value: json.RawMessage(`"hi"`)}, "user-1")
	if err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("missing trusted scope error = %v", err)
	}

	store.foreignScope = true
	_, err = manager.Set(context.Background(), "orders.locale", SettingScopeTenant,
		SettingSubject{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"}, SettingInput{Value: json.RawMessage(`"hi"`)}, "user-1")
	if err == nil || !strings.Contains(err.Error(), "foreign scope") {
		t.Fatalf("foreign repository scope error = %v", err)
	}
}

func TestSettingsManagerStoresSecretReferencesOnly(t *testing.T) {
	store := &settingsWriteStoreStub{}
	manager, err := NewSettingsManager("notification", []SettingDefinition{{
		Key: "notification.provider_secret", Type: SettingTypeString, SecretReference: true,
		AllowedScopes: []SettingScope{SettingScopeTenant}, Precedence: []SettingScope{SettingScopeTenant},
	}}, store)
	if err != nil {
		t.Fatalf("NewSettingsManager() error = %v", err)
	}

	_, err = manager.Set(context.Background(), "notification.provider_secret", SettingScopeTenant,
		SettingSubject{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"}, SettingInput{Value: json.RawMessage(`"plaintext"`)}, "user-1")
	if err == nil || !strings.Contains(err.Error(), "secret reference") {
		t.Fatalf("inline secret error = %v", err)
	}

	saved, err := manager.Set(context.Background(), "notification.provider_secret", SettingScopeTenant,
		SettingSubject{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"}, SettingInput{SecretRef: "vault://notification/provider"}, "user-1")
	if err != nil {
		t.Fatalf("Set(secret reference) error = %v", err)
	}
	if saved.SecretRef != "vault://notification/provider" || len(saved.Value) != 0 {
		t.Fatalf("saved secret = %+v", saved)
	}
}

func TestSettingPresentationAndValidationDriveTypedForms(t *testing.T) {
	minimum := 0.0
	maximum := 60.0
	definition := SettingDefinition{
		Key: "attendance.rounding_minutes", Type: SettingTypeNumber,
		AllowedScopes: []SettingScope{SettingScopeApp, SettingScopeTenant},
		Precedence:    []SettingScope{SettingScopeTenant, SettingScopeApp},
		Default:       json.RawMessage(`15`),
		Presentation: SettingPresentation{
			Category: "Calculation", Label: "Rounding increment", Control: SettingControlDuration, Unit: "minutes", Order: 20,
		},
		Validation: SettingValidation{Required: true, Min: &minimum, Max: &maximum},
	}
	if err := ValidateSettingDefinitions([]SettingDefinition{definition}); err != nil {
		t.Fatalf("ValidateSettingDefinitions() error = %v", err)
	}
	definition.Default = json.RawMessage(`90`)
	if err := ValidateSettingDefinitions([]SettingDefinition{definition}); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("numeric constraint error = %v", err)
	}
}

func TestSettingPresentationRejectsInvalidControlsAndOptions(t *testing.T) {
	definition := SettingDefinition{
		Key: "attendance.profile_packs", Type: SettingTypeJSON,
		AllowedScopes: []SettingScope{SettingScopeTenant}, Precedence: []SettingScope{SettingScopeTenant},
		Default: json.RawMessage(`["workforce"]`),
		Presentation: SettingPresentation{
			Category: "People", Label: "Enabled profile packs", Control: SettingControlMultiSelect,
			Options: []SettingOption{{Value: "workforce", Label: "Workforce"}, {Value: "student", Label: "Student"}},
		},
	}
	if err := ValidateSettingDefinitions([]SettingDefinition{definition}); err != nil {
		t.Fatalf("ValidateSettingDefinitions() error = %v", err)
	}
	definition.Default = json.RawMessage(`["unknown"]`)
	if err := ValidateSettingDefinitions([]SettingDefinition{definition}); err == nil || !strings.Contains(err.Error(), "allowed option") {
		t.Fatalf("option validation error = %v", err)
	}
	definition.Default = json.RawMessage(`["workforce"]`)
	definition.Presentation.Control = SettingControlToggle
	if err := ValidateSettingDefinitions([]SettingDefinition{definition}); err == nil || !strings.Contains(err.Error(), "boolean") {
		t.Fatalf("control compatibility error = %v", err)
	}
}

func TestSettingDefaultReturnsIndependentJSONValue(t *testing.T) {
	first := SettingDefault(`{"enabled":true}`)
	second := SettingDefault(`{"enabled":true}`)
	first[0] = '['
	if string(second) != `{"enabled":true}` {
		t.Fatalf("second default was mutated: %s", second)
	}
}
