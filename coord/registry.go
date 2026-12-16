package coord

import (
	"fmt"
	"sort"
	"sync"
)

// HandlerFunc executes one outbox event for its schema. It must be
// idempotent by the event's idempotency key.
type HandlerFunc func(ctx TxContext, payload []byte) error

// TxContext carries the handler's schema transaction. Handlers touch
// exactly one schema; the coordinator enforces the boundary.
type TxContext interface {
	Schema() string
}

// EventRegistration binds an event type to its producer and consumers.
type EventRegistration struct {
	// Type is the event type, e.g. "sales.order.placed".
	Type string
	// Producer is the originating module name.
	Producer string
	// Consumers maps module name to its handler.
	Consumers map[string]HandlerFunc
}

// Registry is the single source of truth for cross-module events.
// CI fails unregistered event types and registered-but-unhandled events.
type Registry struct {
	mu     sync.RWMutex
	events map[string]EventRegistration
}

// NewRegistry returns an empty event registry.
func NewRegistry() *Registry {
	return &Registry{events: map[string]EventRegistration{}}
}

// Register adds an event type. Duplicate types and empty consumers fail.
func (r *Registry) Register(reg EventRegistration) error {
	if reg.Type == "" {
		return fmt.Errorf("coord: event registration requires a type")
	}
	if reg.Producer == "" {
		return fmt.Errorf("coord: event %q requires a producer", reg.Type)
	}
	if len(reg.Consumers) == 0 {
		return fmt.Errorf("coord: event %q must declare at least one consumer", reg.Type)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.events[reg.Type]; exists {
		return fmt.Errorf("coord: event %q already registered", reg.Type)
	}
	r.events[reg.Type] = reg
	return nil
}

// Lookup returns the registration for an event type.
func (r *Registry) Lookup(eventType string) (EventRegistration, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	reg, ok := r.events[eventType]
	return reg, ok
}

// Types returns all registered event types in sorted order.
func (r *Registry) Types() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.events))
	for t := range r.events {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}
