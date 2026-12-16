package moduleops

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestValidateDescriptor(t *testing.T) {
	descriptor := Descriptor{
		Module:       "orders",
		Capabilities: []Capability{CapabilitySettings, CapabilityScheduler, CapabilityEvents, CapabilitySyncClients},
		Settings: []SettingDefinition{{
			Key: "orders.locale", Type: SettingTypeString,
			AllowedScopes: []SettingScope{SettingScopeTenant, SettingScopeUser},
			Precedence:    []SettingScope{SettingScopeUser, SettingScopeTenant},
			Default:       json.RawMessage(`"en"`),
		}},
		Jobs: []JobDefinition{{
			Key: "orders.expire", Timeout: time.Minute, Concurrency: ConcurrencyForbid,
			Retry: RetryPolicy{MaxAttempts: 3, Backoff: time.Second, MaxBackoff: time.Minute},
		}},
		PublishedEvents:  []EventDefinition{{Type: "orders.created", Version: 1}},
		SubscribedEvents: []EventDefinition{{Type: "orders.created", Version: 1}},
		Dependencies:     []DependencyDefinition{{Module: "inventory", Mode: DependencySync, Contract: "inventory.v1.StockReader"}},
	}
	if err := ValidateDescriptor("orders", descriptor); err != nil {
		t.Fatalf("ValidateDescriptor() error = %v", err)
	}

	descriptor.Capabilities = []Capability{CapabilityEvents}
	if err := ValidateDescriptor("orders", descriptor); err == nil || !strings.Contains(err.Error(), "settings") {
		t.Fatalf("ValidateDescriptor() error = %v, want settings capability error", err)
	}
}

func TestValidateDescriptorRequiresDefinitionsForSettingsCapability(t *testing.T) {
	descriptor := Descriptor{
		Module:       "orders",
		Capabilities: []Capability{CapabilitySettings},
	}
	if err := ValidateDescriptor("orders", descriptor); err == nil || !strings.Contains(err.Error(), "at least one setting definition") {
		t.Fatalf("ValidateDescriptor() error = %v, want missing setting definition error", err)
	}
}

func TestValidateDescriptorRequiresResourceCapabilityDefinitions(t *testing.T) {
	descriptor := Descriptor{Module: "payment", Capabilities: []Capability{CapabilityProviderCallbacks}}
	if err := ValidateDescriptor("payment", descriptor); err == nil {
		t.Fatal("expected provider callback declaration failure")
	}
	descriptor.ProviderCallbacks = []ResourceCapabilityDefinition{{Operation: "payment.provider-callback", Resource: "payment.webhook-event"}}
	if err := ValidateDescriptor("payment", descriptor); err != nil {
		t.Fatalf("valid provider callback declaration: %v", err)
	}
	descriptor.ProviderCallbacks = append(descriptor.ProviderCallbacks, descriptor.ProviderCallbacks[0])
	if err := ValidateDescriptor("payment", descriptor); err == nil {
		t.Fatal("expected duplicate provider callback declaration failure")
	}
}

func TestNormalizeDescriptorDoesNotMutateInput(t *testing.T) {
	descriptor := Descriptor{
		Module:       "orders",
		Capabilities: []Capability{CapabilitySaga, CapabilityEvents},
		Storage: StorageDefinition{Mode: StorageLegacyAdapter, TableMappings: []TableMapping{
			{StandardName: "scheduled_jobs", ExistingName: "orders_jobs"},
			{StandardName: "event_outbox", ExistingName: "orders_outbox"},
		}},
	}
	normalized := NormalizeDescriptor(descriptor)
	if got, want := descriptor.Capabilities, []Capability{CapabilitySaga, CapabilityEvents}; !reflect.DeepEqual(got, want) {
		t.Fatalf("input capabilities mutated: got %v want %v", got, want)
	}
	if got, want := normalized.Capabilities, []Capability{CapabilityEvents, CapabilitySaga}; !reflect.DeepEqual(got, want) {
		t.Fatalf("normalized capabilities = %v, want %v", got, want)
	}
	if got, want := descriptor.Storage.TableMappings[0].StandardName, "scheduled_jobs"; got != want {
		t.Fatalf("input storage mappings mutated: got %q want %q", got, want)
	}
	if got, want := normalized.Storage.TableMappings[0].StandardName, "event_outbox"; got != want {
		t.Fatalf("normalized storage mapping = %q, want %q", got, want)
	}
}

func TestValidateDescriptorStorageAdoption(t *testing.T) {
	base := Descriptor{Module: "orders"}
	if err := ValidateDescriptor("orders", base); err != nil {
		t.Fatalf("canonical default should be valid: %v", err)
	}

	base.Storage = StorageDefinition{Mode: StorageLegacyAdapter}
	if err := ValidateDescriptor("orders", base); err == nil || !strings.Contains(err.Error(), "requires at least one") {
		t.Fatalf("legacy storage error = %v", err)
	}

	base.Storage.TableMappings = []TableMapping{{StandardName: "event_outbox", ExistingName: "orders_outbox", AdoptionID: "orders/orders_outbox"}}
	if err := ValidateDescriptor("orders", base); err != nil {
		t.Fatalf("legacy mapping should be valid: %v", err)
	}

	base.Storage.TableMappings = append(base.Storage.TableMappings, TableMapping{StandardName: "unknown", ExistingName: "legacy_jobs"})
	if err := ValidateDescriptor("orders", base); err == nil || !strings.Contains(err.Error(), "unknown standard table") {
		t.Fatalf("unknown table error = %v", err)
	}
}

func TestValidateDescriptorRequiresLegacyMappingsForCapabilities(t *testing.T) {
	descriptor := Descriptor{
		Module:       "orders",
		Capabilities: []Capability{CapabilityEvents},
		PublishedEvents: []EventDefinition{
			{Type: "orders.created", Version: 1},
		},
		Storage: StorageDefinition{Mode: StorageLegacyAdapter, TableMappings: []TableMapping{
			{StandardName: "event_outbox", ExistingName: "orders_outbox", AdoptionID: "orders/orders_outbox"},
		}},
	}
	if err := ValidateDescriptor("orders", descriptor); err != nil {
		t.Fatalf("publisher-only legacy mapping should be valid: %v", err)
	}

	descriptor.SubscribedEvents = []EventDefinition{{Type: "inventory.reserved", Version: 1}}
	if err := ValidateDescriptor("orders", descriptor); err == nil || !strings.Contains(err.Error(), "event_inbox") {
		t.Fatalf("bidirectional legacy mapping error = %v", err)
	}

	descriptor.Storage.TableMappings = append(descriptor.Storage.TableMappings, TableMapping{
		StandardName: "event_inbox", ExistingName: "orders_inbox", AdoptionID: "orders/orders_inbox",
	})
	if err := ValidateDescriptor("orders", descriptor); err != nil {
		t.Fatalf("bidirectional legacy mappings should be valid: %v", err)
	}
}

func TestValidateDescriptorRequiresExactIdempotentOperations(t *testing.T) {
	descriptor := Descriptor{Module: "orders", Capabilities: []Capability{CapabilityIdempotency}}
	if err := ValidateDescriptor("orders", descriptor); err == nil || !strings.Contains(err.Error(), "requires at least one idempotent operation") {
		t.Fatalf("missing operation error = %v", err)
	}
	descriptor.IdempotentOperations = []IdempotencyDefinition{{Operation: "order.submit"}}
	if err := ValidateDescriptor("orders", descriptor); err != nil {
		t.Fatalf("declared idempotent operation: %v", err)
	}
	descriptor.IdempotentOperations = append(descriptor.IdempotentOperations, IdempotencyDefinition{Operation: "order.submit"})
	if err := ValidateDescriptor("orders", descriptor); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate operation error = %v", err)
	}
}

func TestRequiredTablesForDescriptorUsesEventDirection(t *testing.T) {
	tests := []struct {
		name       string
		descriptor Descriptor
		want       []string
	}{
		{name: "event capability only", descriptor: Descriptor{Capabilities: []Capability{CapabilityEvents}}},
		{
			name: "publisher", descriptor: Descriptor{
				Capabilities:    []Capability{CapabilityEvents},
				PublishedEvents: []EventDefinition{{Type: "orders.created", Version: 1}},
			}, want: []string{"event_outbox"},
		},
		{
			name: "subscriber", descriptor: Descriptor{
				Capabilities:     []Capability{CapabilityEvents},
				SubscribedEvents: []EventDefinition{{Type: "inventory.reserved", Version: 1}},
			}, want: []string{"event_inbox"},
		},
		{
			name: "bidirectional with idempotency", descriptor: Descriptor{
				Capabilities:     []Capability{CapabilityEvents, CapabilityIdempotency},
				PublishedEvents:  []EventDefinition{{Type: "orders.created", Version: 1}},
				SubscribedEvents: []EventDefinition{{Type: "inventory.reserved", Version: 1}},
			}, want: []string{"event_outbox", "event_inbox", "idempotency_keys"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := RequiredTablesForDescriptor(test.descriptor); !slices.Equal(got, test.want) {
				t.Fatalf("RequiredTablesForDescriptor() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestValidateDescriptorRejectsInvalidDependencies(t *testing.T) {
	descriptor := Descriptor{
		Module:       "orders",
		Capabilities: []Capability{CapabilitySyncClients},
		Dependencies: []DependencyDefinition{{Module: "orders", Mode: DependencySync, Contract: "orders.v1.Reader"}},
	}
	if err := ValidateDescriptor("orders", descriptor); err == nil || !strings.Contains(err.Error(), "own module") {
		t.Fatalf("self dependency error = %v", err)
	}

	descriptor.Dependencies = []DependencyDefinition{
		{Module: "inventory", Mode: DependencySync, Contract: "inventory.v1.Reader"},
		{Module: "inventory", Mode: DependencySync, Contract: "inventory.v1.Reader"},
	}
	if err := ValidateDescriptor("orders", descriptor); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate dependency error = %v", err)
	}
}
