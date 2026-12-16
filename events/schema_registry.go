package events

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var ErrSchemaNotRegistered = errors.New("event schema is not registered")

// PayloadValidator validates the exact payload shape owned by an event publisher.
type PayloadValidator interface {
	Validate(map[string]any) error
}

// PayloadValidatorFunc adapts a function to PayloadValidator.
type PayloadValidatorFunc func(map[string]any) error

func (f PayloadValidatorFunc) Validate(payload map[string]any) error {
	if f == nil {
		return errors.New("event payload validator function is nil")
	}
	return f(payload)
}

// SchemaDefinition identifies one immutable event contract version.
type SchemaDefinition struct {
	EventType    string
	Version      int
	SourceModule string
	SchemaID     string
	Payload      PayloadValidator
}

// SchemaRegistry validates envelopes against exact registered versions.
type SchemaRegistry interface {
	Register(SchemaDefinition) error
	Validate(Envelope) error
	Definitions() []SchemaDefinition
}

// MemorySchemaRegistry is an immutable-definition in-memory registry.
type MemorySchemaRegistry struct {
	mu          sync.RWMutex
	definitions map[string]SchemaDefinition
}

func NewSchemaRegistry(definitions ...SchemaDefinition) (*MemorySchemaRegistry, error) {
	registry := &MemorySchemaRegistry{definitions: map[string]SchemaDefinition{}}
	for _, definition := range definitions {
		if err := registry.Register(definition); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

func (r *MemorySchemaRegistry) Register(definition SchemaDefinition) error {
	if err := validateSchemaDefinition(definition); err != nil {
		return err
	}
	key := schemaKey(definition.EventType, definition.Version)
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.definitions[key]; exists {
		return fmt.Errorf("event schema %s version %d is already registered", definition.EventType, definition.Version)
	}
	r.definitions[key] = definition
	return nil
}

func (r *MemorySchemaRegistry) Validate(envelope Envelope) error {
	if err := envelope.Validate(); err != nil {
		return err
	}
	r.mu.RLock()
	definition, ok := r.definitions[schemaKey(envelope.EventType, envelope.Version)]
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("%w: %s version %d", ErrSchemaNotRegistered, envelope.EventType, envelope.Version)
	}
	if envelope.SourceModule != definition.SourceModule {
		return fmt.Errorf("event source module %q does not match schema owner %q", envelope.SourceModule, definition.SourceModule)
	}
	if definition.Payload != nil {
		if err := definition.Payload.Validate(envelope.Data); err != nil {
			return fmt.Errorf("event payload does not match %s: %w", definition.SchemaID, err)
		}
	}
	return nil
}

func (r *MemorySchemaRegistry) Definitions() []SchemaDefinition {
	r.mu.RLock()
	definitions := make([]SchemaDefinition, 0, len(r.definitions))
	for _, definition := range r.definitions {
		definitions = append(definitions, definition)
	}
	r.mu.RUnlock()
	sort.Slice(definitions, func(i, j int) bool {
		if definitions[i].EventType == definitions[j].EventType {
			return definitions[i].Version < definitions[j].Version
		}
		return definitions[i].EventType < definitions[j].EventType
	})
	return definitions
}

func validateSchemaDefinition(definition SchemaDefinition) error {
	if strings.TrimSpace(definition.EventType) == "" || definition.Version <= 0 || strings.TrimSpace(definition.SourceModule) == "" || strings.TrimSpace(definition.SchemaID) == "" {
		return errors.New("event type, positive version, source module, and schema id are required")
	}
	if !strings.HasPrefix(definition.EventType, definition.SourceModule+".") || strings.Count(definition.EventType, ".") < 2 {
		return errors.New("event type must use the source module prefix and <module>.<resource>.<action>")
	}
	return nil
}

func schemaKey(eventType string, version int) string { return fmt.Sprintf("%s:%d", eventType, version) }
