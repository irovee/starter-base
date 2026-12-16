// Package config loads the three machine-readable deployment files.
// registry.yaml (modules), relay.yaml (relay mode + joint pairs), and
// events.yaml (event catalog) are the machine surface; CONTRACT.md
// stays the prose that explains them. CI validates both directions:
// config must match code, code must match config.
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Registry is registry.yaml: the module inventory. The harness refuses
// to mount unlisted modules and refuses to boot with listed-but-missing
// modules.
type Registry struct {
	Modules []RegistryModule `yaml:"modules"`
}

// RegistryModule is one deployable module.
type RegistryModule struct {
	Name   string `yaml:"name"`
	Prefix string `yaml:"prefix"`
	Schema string `yaml:"schema"`
}

// Relay is relay.yaml: the coordinator mode plus declared joint pairs
// and per-use-case approvals. Startup validation fails undeclared pairs.
type Relay struct {
	Mode      string          `yaml:"mode"`
	Pairs     [][]string      `yaml:"pairs"`
	Approvals []JointApproval `yaml:"approvals"`
}

// JointApproval is one per-use-case joint approval.
type JointApproval struct {
	UseCase string   `yaml:"useCase"`
	Schemas []string `yaml:"schemas"`
}

// Events is events.yaml: the cross-module event catalog with producers,
// consumers, and saga versions.
type Events struct {
	Events []EventEntry `yaml:"events"`
}

// EventEntry is one registered event type.
type EventEntry struct {
	Type      string            `yaml:"type"`
	Producer  string            `yaml:"producer"`
	Consumers map[string]string `yaml:"consumers"`
	Saga      *SagaEntry        `yaml:"saga,omitempty"`
}

// SagaEntry versions the steps for queue+saga execution.
type SagaEntry struct {
	Version int        `yaml:"version"`
	Steps   []SagaStep `yaml:"steps"`
}

// SagaStep is one step plus its compensation.
type SagaStep struct {
	Key        string `yaml:"key"`
	Handler    string `yaml:"handler"`
	Compensate string `yaml:"compensate"`
}

func load(path string, out any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("config: read %s: %w", path, err)
	}
	if err := yaml.Unmarshal(b, out); err != nil {
		return fmt.Errorf("config: parse %s: %w", path, err)
	}
	return nil
}

// LoadRegistry reads registry.yaml.
func LoadRegistry(path string) (*Registry, error) {
	var r Registry
	if err := load(path, &r); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, m := range r.Modules {
		if m.Name == "" || m.Prefix == "" || m.Schema == "" {
			return nil, fmt.Errorf("config: registry module requires name, prefix, schema")
		}
		if m.Prefix != "/"+m.Name+"/v1" {
			return nil, fmt.Errorf("config: registry prefix %q must be /%s/v1", m.Prefix, m.Name)
		}
		if m.Schema != m.Name {
			return nil, fmt.Errorf("config: registry schema %q must equal module %q", m.Schema, m.Name)
		}
		if seen[m.Name] {
			return nil, fmt.Errorf("config: duplicate registry module %q", m.Name)
		}
		seen[m.Name] = true
	}
	return &r, nil
}

// LoadRelay reads relay.yaml.
func LoadRelay(path string) (*Relay, error) {
	var r Relay
	if err := load(path, &r); err != nil {
		return nil, err
	}
	valid := map[string]bool{
		"inline-joint": true, "inline-immediate": true, "inline-deferred": true,
		"inline-cron": true, "queue+saga": true,
	}
	if !valid[r.Mode] {
		return nil, fmt.Errorf("config: unknown relay mode %q", r.Mode)
	}
	for _, p := range r.Pairs {
		if len(p) < 2 {
			return nil, fmt.Errorf("config: joint pair requires at least two schemas")
		}
	}
	for _, a := range r.Approvals {
		if a.UseCase == "" || len(a.Schemas) < 2 {
			return nil, fmt.Errorf("config: joint approval requires useCase and >=2 schemas")
		}
	}
	return &r, nil
}

// LoadEvents reads events.yaml.
func LoadEvents(path string) (*Events, error) {
	var e Events
	if err := load(path, &e); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, ev := range e.Events {
		if ev.Type == "" || ev.Producer == "" {
			return nil, fmt.Errorf("config: event requires type and producer")
		}
		if len(ev.Consumers) == 0 {
			return nil, fmt.Errorf("config: event %q must declare at least one consumer", ev.Type)
		}
		if seen[ev.Type] {
			return nil, fmt.Errorf("config: duplicate event %q", ev.Type)
		}
		seen[ev.Type] = true
		if ev.Saga != nil {
			if ev.Saga.Version <= 0 || len(ev.Saga.Steps) == 0 {
				return nil, fmt.Errorf("config: event %q saga needs version and steps", ev.Type)
			}
			for _, s := range ev.Saga.Steps {
				if s.Key == "" || s.Handler == "" || s.Compensate == "" {
					return nil, fmt.Errorf("config: event %q saga step requires key, handler, compensate", ev.Type)
				}
			}
		}
	}
	return &e, nil
}
