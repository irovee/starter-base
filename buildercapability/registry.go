package buildercapability

import (
	"fmt"
	"sort"
	"strings"
)

type Registry struct {
	items map[string]Manifest
}

func NewRegistry() *Registry { return &Registry{items: map[string]Manifest{}} }

func registryKey(key, version string) string {
	return strings.TrimSpace(key) + "@" + strings.TrimSpace(version)
}

func (r *Registry) Register(manifest Manifest) error {
	if r == nil {
		return fmt.Errorf("builder capability registry is nil")
	}
	if err := ValidateManifest(manifest); err != nil {
		return err
	}
	if r.items == nil {
		r.items = map[string]Manifest{}
	}
	key := registryKey(manifest.Key, manifest.Version)
	if _, exists := r.items[key]; exists {
		return fmt.Errorf("builder capability %s is already registered", key)
	}
	r.items[key] = manifest
	return nil
}

func (r *Registry) All() []Manifest {
	if r == nil {
		return nil
	}
	out := make([]Manifest, 0, len(r.items))
	for _, item := range r.items {
		out = append(out, item)
	}
	return Sorted(out)
}

// Lookup returns one exact immutable capability release. Callers must never
// fall forward to a different version because operation schemas are versioned.
func (r *Registry) Lookup(key, version string) (Manifest, bool) {
	if r == nil {
		return Manifest{}, false
	}
	manifest, ok := r.items[registryKey(key, version)]
	return manifest, ok
}

type Selection struct {
	Key     string `json:"key"`
	Version string `json:"version"`
}

type ResolvedSelection struct {
	Capabilities []Manifest `json:"capabilities"`
	Exportable   bool       `json:"exportable"`
}

func (r *Registry) Resolve(selection []Selection, requireExportable bool) (ResolvedSelection, error) {
	if r == nil {
		return ResolvedSelection{}, fmt.Errorf("builder capability registry is nil")
	}
	selected := map[string]Manifest{}
	for _, requested := range selection {
		manifest, ok := r.items[registryKey(requested.Key, requested.Version)]
		if !ok {
			return ResolvedSelection{}, fmt.Errorf("builder capability %s@%s is not registered", requested.Key, requested.Version)
		}
		if previous, exists := selected[manifest.Key]; exists && previous.Version != manifest.Version {
			return ResolvedSelection{}, fmt.Errorf("builder capability %s selected at multiple versions", manifest.Key)
		}
		selected[manifest.Key] = manifest
	}
	for _, manifest := range selected {
		if requireExportable && !manifest.Exportable {
			return ResolvedSelection{}, fmt.Errorf("builder capability %s is not exportable", manifest.Key)
		}
		for _, dependency := range manifest.Dependencies {
			actual, ok := selected[dependency.Key]
			if !ok {
				return ResolvedSelection{}, fmt.Errorf("builder capability %s requires %s@%s", manifest.Key, dependency.Key, dependency.Version)
			}
			if actual.Version != dependency.Version {
				return ResolvedSelection{}, fmt.Errorf("builder capability %s requires %s@%s, selected %s", manifest.Key, dependency.Key, dependency.Version, actual.Version)
			}
		}
		for _, conflict := range manifest.Conflicts {
			if _, exists := selected[conflict]; exists {
				return ResolvedSelection{}, fmt.Errorf("builder capabilities %s and %s conflict", manifest.Key, conflict)
			}
		}
	}
	if err := validateSelectionCollisions(selected); err != nil {
		return ResolvedSelection{}, err
	}
	out := make([]Manifest, 0, len(selected))
	for _, item := range selected {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	exportable := true
	for _, item := range out {
		exportable = exportable && item.Exportable
	}
	return ResolvedSelection{Capabilities: out, Exportable: exportable}, nil
}

func validateSelectionCollisions(selected map[string]Manifest) error {
	resources, routes := map[string]string{}, map[string]string{}
	for _, manifest := range selected {
		for _, resource := range manifest.Resources {
			for _, key := range []string{resource.Key, resource.Table} {
				if key == "" {
					continue
				}
				if owner, exists := resources[key]; exists {
					return fmt.Errorf("builder capabilities %s and %s collide on resource %s", owner, manifest.Key, key)
				}
				resources[key] = manifest.Key
			}
		}
		for _, route := range manifest.Routes {
			key := route.Surface + ":" + route.Path
			if owner, exists := routes[key]; exists {
				return fmt.Errorf("builder capabilities %s and %s collide on route %s", owner, manifest.Key, key)
			}
			routes[key] = manifest.Key
		}
	}
	return nil
}
