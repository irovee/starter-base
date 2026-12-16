package saga

import (
	"fmt"
	"sync"
)

type Registry struct {
	mu          sync.RWMutex
	definitions map[string]Definition
	handlers    map[string]Handler
}

func NewRegistry() *Registry {
	return &Registry{definitions: map[string]Definition{}, handlers: map[string]Handler{}}
}

func definitionKey(name string, version int) string { return fmt.Sprintf("%s@%d", name, version) }

func (r *Registry) RegisterDefinition(definition Definition) error {
	if r == nil {
		return fmt.Errorf("saga registry is required")
	}
	if err := definition.Validate(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := definitionKey(definition.Name, definition.Version)
	if _, exists := r.definitions[key]; exists {
		return fmt.Errorf("saga definition %s is already registered", key)
	}
	r.definitions[key] = definition
	return nil
}

func (r *Registry) RegisterHandler(name string, handler Handler) error {
	if r == nil || name == "" || handler == nil {
		return fmt.Errorf("saga handler name and implementation are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.handlers[name]; exists {
		return fmt.Errorf("saga handler %q is already registered", name)
	}
	r.handlers[name] = handler
	return nil
}

func (r *Registry) Definition(name string, version int) (Definition, bool) {
	if r == nil {
		return Definition{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.definitions[definitionKey(name, version)]
	return d, ok
}

func (r *Registry) Handler(name string) (Handler, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[name]
	return h, ok
}

func (r *Registry) ValidateReady() error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for key, definition := range r.definitions {
		for _, step := range definition.Steps {
			if _, ok := r.handlers[step.Handler]; !ok {
				return fmt.Errorf("saga definition %s references unregistered handler %q", key, step.Handler)
			}
		}
	}
	return nil
}
