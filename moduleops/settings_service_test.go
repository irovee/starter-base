package moduleops

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type settingsStoreStub struct {
	values []ScopedSettingValue
}

func (store settingsStoreStub) ListValues(context.Context, string, string, SettingSubject) ([]ScopedSettingValue, error) {
	return store.values, nil
}

func TestSettingsResolverUsesDeclaredPrecedence(t *testing.T) {
	resolver, err := NewSettingsResolver("billing", []SettingDefinition{{
		Key:           "currency",
		Type:          SettingTypeString,
		AllowedScopes: []SettingScope{SettingScopeApp, SettingScopeTenant, SettingScopeUser},
		Precedence:    []SettingScope{SettingScopeUser, SettingScopeTenant, SettingScopeApp},
	}}, settingsStoreStub{values: []ScopedSettingValue{
		{Scope: SettingScopeApp, ScopeID: "app-1", Value: json.RawMessage(`"USD"`)},
		{Scope: SettingScopeTenant, ScopeID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", Value: json.RawMessage(`"INR"`)},
		{Scope: SettingScopeUser, ScopeID: "user-1", Value: json.RawMessage(`"EUR"`)},
	}})
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}

	resolved, found, err := resolver.Resolve(context.Background(), "currency", SettingSubject{AppID: "app-1", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", UserID: "user-1"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !found || resolved.Scope != SettingScopeUser || string(resolved.Value) != `"EUR"` {
		t.Fatalf("unexpected resolved setting: %#v found=%v", resolved, found)
	}
}

func TestSettingsResolverRejectsForeignScope(t *testing.T) {
	resolver, err := NewSettingsResolver("billing", []SettingDefinition{{
		Key:           "currency",
		Type:          SettingTypeString,
		AllowedScopes: []SettingScope{SettingScopeTenant},
		Precedence:    []SettingScope{SettingScopeTenant},
	}}, settingsStoreStub{values: []ScopedSettingValue{{Scope: SettingScopeTenant, ScopeID: "01890f8e-7b6d-7cc0-88c4-dc0c0c073990", Value: json.RawMessage(`"USD"`)}}})
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}

	_, _, err = resolver.Resolve(context.Background(), "currency", SettingSubject{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"})
	if err == nil || !strings.Contains(err.Error(), "foreign tenant scope") {
		t.Fatalf("expected foreign-scope error, got %v", err)
	}
}

func TestSettingsResolverRejectsUndeclaredKey(t *testing.T) {
	resolver, err := NewSettingsResolver("billing", nil, settingsStoreStub{})
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	_, _, err = resolver.Resolve(context.Background(), "unknown", SettingSubject{})
	if err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Fatalf("expected undeclared-setting error, got %v", err)
	}
}
