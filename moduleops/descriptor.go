// Package moduleops defines Base-owned operational contracts shared by logical
// modules without transferring ownership of module business data to Base.
package moduleops

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Capability identifies an operational facility used by a logical module.
type Capability string

const (
	CapabilitySettings            Capability = "settings"
	CapabilityScheduler           Capability = "scheduler"
	CapabilityEvents              Capability = "events"
	CapabilityIdempotency         Capability = "idempotency"
	CapabilitySyncClients         Capability = "sync_clients"
	CapabilitySaga                Capability = "saga"
	CapabilityPurge               Capability = "purge"
	CapabilityProviderCallbacks   Capability = "provider_callbacks"
	CapabilityAsyncOperations     Capability = "async_operations"
	CapabilityArtifactReferences  Capability = "artifact_references"
	CapabilityGovernedTransitions Capability = "governed_transitions"
	CapabilityReconciliation      Capability = "reconciliation"
	CapabilityAppendOnlyEvidence  Capability = "append_only_evidence"
)

// ResourceCapabilityDefinition binds a stable operation name to the
// module-owned resource that retains its business lifecycle and evidence.
type ResourceCapabilityDefinition struct {
	Operation string
	Resource  string
}

// DependencyMode declares how a module communicates with another logical
// module. Reads and immediate decisions use sync; side effects use events; and
// durable multi-step workflows use saga.
type DependencyMode string

const (
	DependencySync  DependencyMode = "sync"
	DependencyEvent DependencyMode = "event"
	DependencySaga  DependencyMode = "saga"
)

// EventDefinition declares a versioned event contract owned or consumed by a
// module.
type EventDefinition struct {
	Type    string
	Version int
}

// DependencyDefinition declares a typed cross-module dependency.
type DependencyDefinition struct {
	Module   string
	Mode     DependencyMode
	Contract string
}

// StorageMode declares whether a module uses the canonical operational tables
// or adapts existing tables while it is being migrated to the common contract.
type StorageMode string

const (
	StorageCanonical     StorageMode = "canonical"
	StorageLegacyAdapter StorageMode = "legacy_adapter"
)

// TableMapping binds one canonical operational table role to an existing
// module-owned table. Mappings are allowed only for legacy adoption.
type TableMapping struct {
	StandardName string
	ExistingName string
	AdoptionID   string
}

// IdempotencyDefinition declares one externally retryable operation that uses
// the Base idempotency protocol. Business result fields remain module-owned.
type IdempotencyDefinition struct {
	Operation string
}

// StorageDefinition declares how the logical module persists Base-owned
// operational facilities. An omitted mode defaults to canonical storage.
type StorageDefinition struct {
	Mode          StorageMode
	TableMappings []TableMapping
}

// Descriptor is the mandatory operational declaration for production logical
// modules. It is intentionally separate from metadata resources because every
// logical module owns a separate database even when several modules share one
// deployment process.
type Descriptor struct {
	Module               string
	Capabilities         []Capability
	Settings             []SettingDefinition
	Jobs                 []JobDefinition
	PublishedEvents      []EventDefinition
	SubscribedEvents     []EventDefinition
	IdempotentOperations []IdempotencyDefinition
	Dependencies         []DependencyDefinition
	ProviderCallbacks    []ResourceCapabilityDefinition
	AsyncOperations      []ResourceCapabilityDefinition
	ArtifactReferences   []ResourceCapabilityDefinition
	GovernedTransitions  []ResourceCapabilityDefinition
	Reconciliations      []ResourceCapabilityDefinition
	AppendOnlyEvidence   []ResourceCapabilityDefinition
	Storage              StorageDefinition
}

// Provider is implemented by module entry points that publish their
// operational descriptor.
type Provider interface {
	OperationalDescriptor() Descriptor
}

// DurationSeconds lets thin module entry points declare operational timeouts
// without importing runtime infrastructure packages such as time.
func DurationSeconds(seconds int) time.Duration {
	return time.Duration(seconds) * time.Second
}

var stableNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]*$`)

// ValidateModuleKey validates the stable logical module identifier used by
// operational persistence and event contracts.
func ValidateModuleKey(module string) error {
	module = strings.TrimSpace(module)
	if !stableNamePattern.MatchString(module) {
		return fmt.Errorf("module key %q must match %s", module, stableNamePattern.String())
	}
	return nil
}

// ValidateDescriptor rejects incomplete or contradictory module operational
// declarations before a runtime opens traffic.
func ValidateDescriptor(moduleName string, descriptor Descriptor) error {
	moduleName = strings.TrimSpace(moduleName)
	descriptor.Module = strings.TrimSpace(descriptor.Module)
	if descriptor.Module == "" {
		return fmt.Errorf("operational descriptor module is required")
	}
	if descriptor.Module != moduleName {
		return fmt.Errorf("operational descriptor module %q does not match %q", descriptor.Module, moduleName)
	}
	if !stableNamePattern.MatchString(descriptor.Module) {
		return fmt.Errorf("operational descriptor module %q is not a stable key", descriptor.Module)
	}

	capabilities := make(map[Capability]struct{}, len(descriptor.Capabilities))
	for _, capability := range descriptor.Capabilities {
		if !knownCapability(capability) {
			return fmt.Errorf("unknown operational capability %q", capability)
		}
		if _, exists := capabilities[capability]; exists {
			return fmt.Errorf("duplicate operational capability %q", capability)
		}
		capabilities[capability] = struct{}{}
	}
	if _, ok := capabilities[CapabilitySettings]; ok && len(descriptor.Settings) == 0 {
		return fmt.Errorf("%q capability requires at least one setting definition", CapabilitySettings)
	}
	if len(descriptor.Settings) > 0 {
		if _, ok := capabilities[CapabilitySettings]; !ok {
			return fmt.Errorf("settings definitions require %q capability", CapabilitySettings)
		}
		if err := ValidateSettingDefinitions(descriptor.Settings); err != nil {
			return err
		}
	}
	if len(descriptor.Jobs) > 0 {
		if _, ok := capabilities[CapabilityScheduler]; !ok {
			return fmt.Errorf("job definitions require %q capability", CapabilityScheduler)
		}
		if err := ValidateJobDefinitions(descriptor.Jobs); err != nil {
			return err
		}
	}
	if len(descriptor.PublishedEvents)+len(descriptor.SubscribedEvents) > 0 {
		if _, ok := capabilities[CapabilityEvents]; !ok {
			return fmt.Errorf("event definitions require %q capability", CapabilityEvents)
		}
	}
	if _, ok := capabilities[CapabilityIdempotency]; ok && len(descriptor.IdempotentOperations) == 0 {
		return fmt.Errorf("%q capability requires at least one idempotent operation definition", CapabilityIdempotency)
	}
	if len(descriptor.IdempotentOperations) > 0 {
		if _, ok := capabilities[CapabilityIdempotency]; !ok {
			return fmt.Errorf("idempotent operation definitions require %q capability", CapabilityIdempotency)
		}
		seen := map[string]struct{}{}
		for index, definition := range descriptor.IdempotentOperations {
			operation := strings.TrimSpace(definition.Operation)
			if !stableNamePattern.MatchString(operation) {
				return fmt.Errorf("idempotent operation %d has invalid key %q", index, definition.Operation)
			}
			if _, exists := seen[operation]; exists {
				return fmt.Errorf("duplicate idempotent operation %q", operation)
			}
			seen[operation] = struct{}{}
		}
	}
	for _, declaration := range []struct {
		capability  Capability
		definitions []ResourceCapabilityDefinition
	}{
		{CapabilityProviderCallbacks, descriptor.ProviderCallbacks},
		{CapabilityAsyncOperations, descriptor.AsyncOperations},
		{CapabilityArtifactReferences, descriptor.ArtifactReferences},
		{CapabilityGovernedTransitions, descriptor.GovernedTransitions},
		{CapabilityReconciliation, descriptor.Reconciliations},
		{CapabilityAppendOnlyEvidence, descriptor.AppendOnlyEvidence},
	} {
		_, declared := capabilities[declaration.capability]
		if declared && len(declaration.definitions) == 0 {
			return fmt.Errorf("%q capability requires at least one resource definition", declaration.capability)
		}
		if !declared && len(declaration.definitions) > 0 {
			return fmt.Errorf("resource definitions require %q capability", declaration.capability)
		}
		if err := validateResourceCapabilities(declaration.capability, declaration.definitions); err != nil {
			return err
		}
	}
	if err := validateEvents("published", descriptor.PublishedEvents); err != nil {
		return err
	}
	if err := validateEvents("subscribed", descriptor.SubscribedEvents); err != nil {
		return err
	}
	seenDependencies := map[string]struct{}{}
	for index, dependency := range descriptor.Dependencies {
		if !stableNamePattern.MatchString(strings.TrimSpace(dependency.Module)) {
			return fmt.Errorf("dependency %d has invalid module key %q", index, dependency.Module)
		}
		if strings.TrimSpace(dependency.Contract) == "" {
			return fmt.Errorf("dependency %d contract is required", index)
		}
		if strings.TrimSpace(dependency.Module) == descriptor.Module {
			return fmt.Errorf("dependency %d cannot reference its own module %q", index, descriptor.Module)
		}
		required := capabilityForDependency(dependency.Mode)
		if required == "" {
			return fmt.Errorf("dependency %d has invalid mode %q", index, dependency.Mode)
		}
		if _, ok := capabilities[required]; !ok {
			return fmt.Errorf("dependency %d mode %q requires %q capability", index, dependency.Mode, required)
		}
		identity := strings.Join([]string{strings.TrimSpace(dependency.Module), string(dependency.Mode), strings.TrimSpace(dependency.Contract)}, "\x00")
		if _, exists := seenDependencies[identity]; exists {
			return fmt.Errorf("duplicate dependency for module %q, mode %q, and contract %q", dependency.Module, dependency.Mode, dependency.Contract)
		}
		seenDependencies[identity] = struct{}{}
	}
	if err := validateStorage(descriptor.Storage, descriptor); err != nil {
		return err
	}
	return nil
}

// NormalizeDescriptor returns a deterministic projection suitable for
// validation, diagnostics, and generated manifests.
func NormalizeDescriptor(descriptor Descriptor) Descriptor {
	descriptor.Capabilities = append([]Capability(nil), descriptor.Capabilities...)
	descriptor.Settings = append([]SettingDefinition(nil), descriptor.Settings...)
	descriptor.Jobs = append([]JobDefinition(nil), descriptor.Jobs...)
	descriptor.PublishedEvents = append([]EventDefinition(nil), descriptor.PublishedEvents...)
	descriptor.SubscribedEvents = append([]EventDefinition(nil), descriptor.SubscribedEvents...)
	descriptor.IdempotentOperations = append([]IdempotencyDefinition(nil), descriptor.IdempotentOperations...)
	descriptor.Dependencies = append([]DependencyDefinition(nil), descriptor.Dependencies...)
	descriptor.ProviderCallbacks = normalizeResourceCapabilities(descriptor.ProviderCallbacks)
	descriptor.AsyncOperations = normalizeResourceCapabilities(descriptor.AsyncOperations)
	descriptor.ArtifactReferences = normalizeResourceCapabilities(descriptor.ArtifactReferences)
	descriptor.GovernedTransitions = normalizeResourceCapabilities(descriptor.GovernedTransitions)
	descriptor.Reconciliations = normalizeResourceCapabilities(descriptor.Reconciliations)
	descriptor.AppendOnlyEvidence = normalizeResourceCapabilities(descriptor.AppendOnlyEvidence)
	descriptor.Storage.TableMappings = append([]TableMapping(nil), descriptor.Storage.TableMappings...)
	if descriptor.Storage.Mode == "" {
		descriptor.Storage.Mode = StorageCanonical
	}
	sort.Slice(descriptor.Capabilities, func(i, j int) bool { return descriptor.Capabilities[i] < descriptor.Capabilities[j] })
	sort.Slice(descriptor.Settings, func(i, j int) bool { return descriptor.Settings[i].Key < descriptor.Settings[j].Key })
	sort.Slice(descriptor.Jobs, func(i, j int) bool { return descriptor.Jobs[i].Key < descriptor.Jobs[j].Key })
	sort.Slice(descriptor.PublishedEvents, func(i, j int) bool {
		if descriptor.PublishedEvents[i].Type == descriptor.PublishedEvents[j].Type {
			return descriptor.PublishedEvents[i].Version < descriptor.PublishedEvents[j].Version
		}
		return descriptor.PublishedEvents[i].Type < descriptor.PublishedEvents[j].Type
	})
	sort.Slice(descriptor.SubscribedEvents, func(i, j int) bool {
		if descriptor.SubscribedEvents[i].Type == descriptor.SubscribedEvents[j].Type {
			return descriptor.SubscribedEvents[i].Version < descriptor.SubscribedEvents[j].Version
		}
		return descriptor.SubscribedEvents[i].Type < descriptor.SubscribedEvents[j].Type
	})
	sort.Slice(descriptor.IdempotentOperations, func(i, j int) bool {
		return descriptor.IdempotentOperations[i].Operation < descriptor.IdempotentOperations[j].Operation
	})
	sort.Slice(descriptor.Dependencies, func(i, j int) bool {
		if descriptor.Dependencies[i].Module == descriptor.Dependencies[j].Module {
			if descriptor.Dependencies[i].Mode != descriptor.Dependencies[j].Mode {
				return descriptor.Dependencies[i].Mode < descriptor.Dependencies[j].Mode
			}
			return descriptor.Dependencies[i].Contract < descriptor.Dependencies[j].Contract
		}
		return descriptor.Dependencies[i].Module < descriptor.Dependencies[j].Module
	})
	sort.Slice(descriptor.Storage.TableMappings, func(i, j int) bool {
		return descriptor.Storage.TableMappings[i].StandardName < descriptor.Storage.TableMappings[j].StandardName
	})
	return descriptor
}

func validateStorage(storage StorageDefinition, descriptor Descriptor) error {
	mode := storage.Mode
	if mode == "" {
		mode = StorageCanonical
	}
	switch mode {
	case StorageCanonical:
		if len(storage.TableMappings) != 0 {
			return fmt.Errorf("canonical operational storage cannot define table mappings")
		}
		return nil
	case StorageLegacyAdapter:
		if len(storage.TableMappings) == 0 {
			return fmt.Errorf("legacy operational storage requires at least one table mapping")
		}
	default:
		return fmt.Errorf("unknown operational storage mode %q", storage.Mode)
	}

	seen := make(map[string]struct{}, len(storage.TableMappings))
	for index, mapping := range storage.TableMappings {
		if !IsStandardTable(mapping.StandardName) {
			return fmt.Errorf("storage mapping %d has unknown standard table %q", index, mapping.StandardName)
		}
		if !sqlIdentifierPattern.MatchString(mapping.ExistingName) {
			return fmt.Errorf("storage mapping %d has invalid existing table %q", index, mapping.ExistingName)
		}
		if strings.TrimSpace(mapping.AdoptionID) == "" && mapping.StandardName != mapping.ExistingName {
			return fmt.Errorf("storage mapping %d from %q to %q requires an adoption id", index, mapping.ExistingName, mapping.StandardName)
		}
		if _, exists := seen[mapping.StandardName]; exists {
			return fmt.Errorf("duplicate storage mapping for %q", mapping.StandardName)
		}
		seen[mapping.StandardName] = struct{}{}
	}
	for _, table := range RequiredTablesForDescriptor(descriptor) {
		if _, exists := seen[table]; !exists {
			return fmt.Errorf("legacy operational storage requires a mapping for %q", table)
		}
	}
	return nil
}

func knownCapability(capability Capability) bool {
	switch capability {
	case CapabilitySettings, CapabilityScheduler, CapabilityEvents, CapabilityIdempotency, CapabilitySyncClients, CapabilitySaga, CapabilityPurge,
		CapabilityProviderCallbacks, CapabilityAsyncOperations, CapabilityArtifactReferences, CapabilityGovernedTransitions, CapabilityReconciliation, CapabilityAppendOnlyEvidence:
		return true
	default:
		return false
	}
}

func validateResourceCapabilities(capability Capability, definitions []ResourceCapabilityDefinition) error {
	seen := make(map[string]struct{}, len(definitions))
	for index, definition := range definitions {
		operation := strings.TrimSpace(definition.Operation)
		resource := strings.TrimSpace(definition.Resource)
		if !stableNamePattern.MatchString(operation) {
			return fmt.Errorf("%q definition %d has invalid operation %q", capability, index, definition.Operation)
		}
		if !stableNamePattern.MatchString(resource) {
			return fmt.Errorf("%q definition %d has invalid resource %q", capability, index, definition.Resource)
		}
		identity := operation + "\x00" + resource
		if _, exists := seen[identity]; exists {
			return fmt.Errorf("duplicate %q definition for operation %q and resource %q", capability, operation, resource)
		}
		seen[identity] = struct{}{}
	}
	return nil
}

func normalizeResourceCapabilities(definitions []ResourceCapabilityDefinition) []ResourceCapabilityDefinition {
	normalized := append([]ResourceCapabilityDefinition(nil), definitions...)
	sort.Slice(normalized, func(i, j int) bool {
		if normalized[i].Operation == normalized[j].Operation {
			return normalized[i].Resource < normalized[j].Resource
		}
		return normalized[i].Operation < normalized[j].Operation
	})
	return normalized
}

func capabilityForDependency(mode DependencyMode) Capability {
	switch mode {
	case DependencySync:
		return CapabilitySyncClients
	case DependencyEvent:
		return CapabilityEvents
	case DependencySaga:
		return CapabilitySaga
	default:
		return ""
	}
}

func validateEvents(direction string, events []EventDefinition) error {
	seen := map[string]struct{}{}
	for _, event := range events {
		if !stableNamePattern.MatchString(strings.TrimSpace(event.Type)) {
			return fmt.Errorf("event type %q is not a stable key", event.Type)
		}
		if event.Version < 1 {
			return fmt.Errorf("event %q version must be positive", event.Type)
		}
		key := fmt.Sprintf("%s@%d", event.Type, event.Version)
		if _, exists := seen[key]; exists {
			return fmt.Errorf("duplicate %s event contract %q", direction, key)
		}
		seen[key] = struct{}{}
	}
	return nil
}
