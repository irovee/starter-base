package events

import (
	"fmt"
	"sort"
	"strings"
)

// Contract identifies one exact producer contract without a handler.
type Contract struct {
	SourceModule string `json:"source_module"`
	EventType    string `json:"event_type"`
	Version      int    `json:"version"`
}

// ConsumerGroupSpec is the Base-owned declaration for one independently
// isolated queue family. Configuration and ownership are validated before a
// module starts any background worker.
type ConsumerGroupSpec struct {
	OwnerModule     string
	ConsumerGroup   string
	QueueFamily     string
	QueueURL        string
	DeadLetterURL   string
	Audience        string
	Enabled         bool
	Routes          []Route
	DeclaredRoutes  []Contract
	Consumer        Consumer
	DeadLetter      Consumer
	TerminalHandler Handler
}

// ConsumerReadiness is render-only evidence. It never probes a cloud provider.
type ConsumerReadiness struct {
	OwnerModule   string     `json:"owner_module"`
	ConsumerGroup string     `json:"consumer_group"`
	QueueFamily   string     `json:"queue_family"`
	Audience      string     `json:"audience"`
	Enabled       bool       `json:"enabled"`
	Routes        []Contract `json:"routes"`
}

// ConsumerComposition is the validated immutable runtime registration.
type ConsumerComposition struct{ specs []ConsumerGroupSpec }

func ComposeConsumerGroups(specs ...ConsumerGroupSpec) (*ConsumerComposition, error) {
	groups, families, ownership := map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}
	for i := range specs {
		s := &specs[i]
		s.OwnerModule, s.ConsumerGroup, s.QueueFamily = strings.TrimSpace(s.OwnerModule), strings.TrimSpace(s.ConsumerGroup), strings.TrimSpace(s.QueueFamily)
		s.Audience, s.QueueURL, s.DeadLetterURL = strings.TrimSpace(s.Audience), strings.TrimSpace(s.QueueURL), strings.TrimSpace(s.DeadLetterURL)
		if s.OwnerModule == "" || s.ConsumerGroup == "" || s.QueueFamily == "" || s.Audience == "" {
			return nil, fmt.Errorf("consumer group %d requires owner module, group, queue family and audience", i)
		}
		if _, ok := groups[s.ConsumerGroup]; ok {
			return nil, fmt.Errorf("duplicate consumer group %q", s.ConsumerGroup)
		}
		if _, ok := families[s.QueueFamily]; ok {
			return nil, fmt.Errorf("duplicate queue family %q", s.QueueFamily)
		}
		groups[s.ConsumerGroup], families[s.QueueFamily] = struct{}{}, struct{}{}
		if s.Enabled && (s.QueueURL == "" || s.DeadLetterURL == "" || s.Consumer == nil || s.DeadLetter == nil || s.TerminalHandler == nil) {
			return nil, fmt.Errorf("enabled consumer group %q requires queue, DLQ, consumers and terminal handler", s.ConsumerGroup)
		}
		declared := map[string]struct{}{}
		for _, c := range s.DeclaredRoutes {
			key, err := contractKey(c.SourceModule, c.EventType, c.Version)
			if err != nil {
				return nil, fmt.Errorf("consumer group %q declared route: %w", s.ConsumerGroup, err)
			}
			if _, ok := declared[key]; ok {
				return nil, fmt.Errorf("consumer group %q duplicates declared route %s", s.ConsumerGroup, key)
			}
			declared[key] = struct{}{}
		}
		registered := map[string]struct{}{}
		for _, r := range s.Routes {
			key, err := contractKey(r.SourceModule, r.EventType, r.Version)
			if err != nil || r.Handler == nil {
				return nil, fmt.Errorf("consumer group %q has invalid route", s.ConsumerGroup)
			}
			if _, ok := registered[key]; ok {
				return nil, fmt.Errorf("consumer group %q duplicates route %s", s.ConsumerGroup, key)
			}
			registered[key] = struct{}{}
			// Disabled groups retain their declared routes for readiness and
			// configuration diagnostics, but they do not own runtime delivery.
			// Counting them as active owners prevents a replacement queue family
			// from starting during a governed cutover.
			if s.Enabled {
				ownerKey := s.OwnerModule + "\x00" + key
				if _, ok := ownership[ownerKey]; ok {
					return nil, fmt.Errorf("duplicate consumer ownership %s/%s", s.OwnerModule, key)
				}
				ownership[ownerKey] = struct{}{}
			}
		}
		if len(declared) != len(registered) {
			return nil, fmt.Errorf("consumer group %q declared and registered route counts differ", s.ConsumerGroup)
		}
		for key := range declared {
			if _, ok := registered[key]; !ok {
				return nil, fmt.Errorf("consumer group %q is missing declared route %s", s.ConsumerGroup, key)
			}
		}
	}
	return &ConsumerComposition{specs: append([]ConsumerGroupSpec(nil), specs...)}, nil
}

func contractKey(source, eventType string, version int) (string, error) {
	source, eventType = strings.TrimSpace(source), strings.TrimSpace(eventType)
	if source == "" || eventType == "" || version < 1 {
		return "", fmt.Errorf("source, event type and positive version are required")
	}
	return fmt.Sprintf("%s/%s/v%d", source, eventType, version), nil
}

func (c *ConsumerComposition) Specs() []ConsumerGroupSpec {
	if c == nil {
		return nil
	}
	return append([]ConsumerGroupSpec(nil), c.specs...)
}

func (c *ConsumerComposition) Readiness() []ConsumerReadiness {
	if c == nil {
		return nil
	}
	out := make([]ConsumerReadiness, 0, len(c.specs))
	for _, s := range c.specs {
		routes := make([]Contract, 0, len(s.Routes))
		for _, r := range s.Routes {
			routes = append(routes, Contract{SourceModule: r.SourceModule, EventType: r.EventType, Version: r.Version})
		}
		sort.Slice(routes, func(i, j int) bool {
			a, _ := contractKey(routes[i].SourceModule, routes[i].EventType, routes[i].Version)
			b, _ := contractKey(routes[j].SourceModule, routes[j].EventType, routes[j].Version)
			return a < b
		})
		out = append(out, ConsumerReadiness{OwnerModule: s.OwnerModule, ConsumerGroup: s.ConsumerGroup, QueueFamily: s.QueueFamily, Audience: s.Audience, Enabled: s.Enabled, Routes: routes})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ConsumerGroup < out[j].ConsumerGroup })
	return out
}
