package basemetadata

import (
	"fmt"
	"sort"
)

// Registry stores resource definitions keyed by stable resource name.
//
// Architecture role:
//   - Gives generated modules a single metadata entrypoint for validation,
//     metadata endpoints, Swagger generation, and production-grade checks.
type Registry struct {
	resources map[string]ResourceDefinition
}

// NewRegistry validates and registers resource definitions.
func NewRegistry(resources ...ResourceDefinition) (*Registry, error) {
	registry := &Registry{resources: map[string]ResourceDefinition{}}
	for _, resource := range resources {
		if err := registry.Register(resource); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

// MustRegistry validates resources and panics on invalid generated metadata.
//
// AI-MAINTENANCE-NOTE:
// Generated domain packages may use MustRegistry so invalid metadata fails
// immediately in tests and bootstrap. Do not use it to hide validation errors in
// user-controlled runtime paths.
func MustRegistry(resources ...ResourceDefinition) *Registry {
	registry, err := NewRegistry(resources...)
	if err != nil {
		panic(err)
	}
	return registry
}

// Register adds one validated resource definition.
func (r *Registry) Register(resource ResourceDefinition) error {
	if r.resources == nil {
		r.resources = map[string]ResourceDefinition{}
	}
	if err := ValidateResourceDefinition(resource); err != nil {
		return err
	}
	if _, ok := r.resources[resource.Name]; ok {
		return fmt.Errorf("resource %s is already registered", resource.Name)
	}
	r.resources[resource.Name] = resource
	return nil
}

// Resources returns registered resources in stable name order.
func (r *Registry) Resources() []ResourceDefinition {
	if r == nil || len(r.resources) == 0 {
		return nil
	}
	names := make([]string, 0, len(r.resources))
	for name := range r.resources {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]ResourceDefinition, 0, len(names))
	for _, name := range names {
		out = append(out, r.resources[name])
	}
	return out
}

// Get returns a registered resource definition by name.
func (r *Registry) Get(name string) (ResourceDefinition, bool) {
	if r == nil {
		return ResourceDefinition{}, false
	}
	resource, ok := r.resources[name]
	return resource, ok
}
