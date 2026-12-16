package moduleops

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestSettingDefinitionRunsJSONValueValidator(t *testing.T) {
	rejected := errors.New("rejected")
	definition := SettingDefinition{Key: "audit.retention.policy-draft", Type: SettingTypeJSON, AllowedScopes: []SettingScope{SettingScopeTenant}, Precedence: []SettingScope{SettingScopeTenant}, ValueValidator: func(raw json.RawMessage) error {
		if string(raw) != `{"valid":true}` {
			return rejected
		}
		return nil
	}}
	if err := ValidateSettingDefinitions([]SettingDefinition{definition}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ResolveSetting(definition, []ScopedSettingValue{{Scope: SettingScopeTenant, ScopeID: "tenant-1", Value: json.RawMessage(`{"valid":false}`)}}); !errors.Is(err, rejected) {
		t.Fatalf("err=%v", err)
	}
	if _, found, err := ResolveSetting(definition, []ScopedSettingValue{{Scope: SettingScopeTenant, ScopeID: "tenant-1", Value: json.RawMessage(`{"valid":true}`)}}); err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
}

func TestSettingDefinitionRejectsCustomValidatorOnScalar(t *testing.T) {
	err := ValidateSettingDefinitions([]SettingDefinition{{Key: "invalid", Type: SettingTypeString, AllowedScopes: []SettingScope{SettingScopeTenant}, Precedence: []SettingScope{SettingScopeTenant}, ValueValidator: func(json.RawMessage) error { return nil }}})
	if err == nil {
		t.Fatal("expected scalar validator rejection")
	}
}
