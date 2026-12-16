package coord

import (
	"fmt"
	"sort"
	"sync"
)

// JointApproval records that one use-case may span the given schemas in
// a single RDBMS transaction under inline-joint mode. Approval is per
// use-case, never per schema pair.
type JointApproval struct {
	// UseCase identifies the approved cross-schema use-case,
	// e.g. "sales.checkout.place".
	UseCase string
	// Schemas are the schemas the use-case may join. Two or more.
	Schemas []string
	// SagaRequired is always true: no joint-mode use-case ships without
	// a validated saga definition for queue+saga execution.
	SagaRequired bool
}

// PairRegistry declares which schema combinations may join and tracks
// per-use-case approvals. Startup validation fails undeclared pairs;
// CI reports the joint inventory so it never grows unnoticed.
type PairRegistry struct {
	mu        sync.RWMutex
	pairs     map[string][]string
	approvals map[string]JointApproval
}

// NewPairRegistry returns an empty joint-pair registry.
func NewPairRegistry() *PairRegistry {
	return &PairRegistry{
		pairs:     map[string][]string{},
		approvals: map[string]JointApproval{},
	}
}

// pairKey canonicalizes a schema set for map lookup.
func pairKey(schemas []string) string {
	cp := append([]string(nil), schemas...)
	sort.Strings(cp)
	key := ""
	for i, s := range cp {
		if i > 0 {
			key += "+"
		}
		key += s
	}
	return key
}

// DeclarePair allowlists a schema combination for joint transactions.
func (r *PairRegistry) DeclarePair(schemas ...string) error {
	if len(schemas) < 2 {
		return fmt.Errorf("coord: joint pair requires at least two schemas")
	}
	seen := map[string]struct{}{}
	for _, s := range schemas {
		if s == "" {
			return fmt.Errorf("coord: joint pair schema must not be empty")
		}
		seen[s] = struct{}{}
	}
	if len(seen) < 2 {
		return fmt.Errorf("coord: joint pair requires at least two distinct schemas")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pairs[pairKey(schemas)] = append([]string(nil), schemas...)
	return nil
}

// ApproveUseCase records a per-use-case joint approval. The schema set
// must be a subset of a declared pair.
func (r *PairRegistry) ApproveUseCase(useCase string, schemas ...string) error {
	if useCase == "" {
		return fmt.Errorf("coord: joint approval requires a use-case name")
	}
	if len(schemas) < 2 {
		return fmt.Errorf("coord: joint approval %q requires at least two schemas", useCase)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := pairKey(schemas)
	covered := false
	for pair := range r.pairs {
		if coversPair(pair, key) {
			covered = true
			break
		}
	}
	if !covered {
		return fmt.Errorf("coord: joint approval %q covers undeclared schemas %v", useCase, schemas)
	}
	r.approvals[useCase] = JointApproval{UseCase: useCase, Schemas: append([]string(nil), schemas...), SagaRequired: true}
	return nil
}

// coversPair reports whether a declared pair contains every schema in key.
func coversPair(pair, key string) bool {
	have := map[string]struct{}{}
	cur := ""
	for _, c := range pair + "+" {
		if c == '+' {
			have[cur] = struct{}{}
			cur = ""
			continue
		}
		cur += string(c)
	}
	for _, part := range splitKey(key) {
		if _, ok := have[part]; !ok {
			return false
		}
	}
	return true
}

func splitKey(key string) []string {
	var out []string
	cur := ""
	for _, c := range key + "+" {
		if c == '+' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(c)
	}
	return out
}

// ApprovedUseCases returns all joint approvals in sorted order for the
// CI joint-mode inventory report.
func (r *PairRegistry) ApprovedUseCases() []JointApproval {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]JointApproval, 0, len(r.approvals))
	for _, a := range r.approvals {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UseCase < out[j].UseCase })
	return out
}

// ValidateSchemas fails when a schema set is not covered by a declared
// pair. Single-schema sets always pass.
func (r *PairRegistry) ValidateSchemas(schemas []string) error {
	if len(schemas) < 2 {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	key := pairKey(schemas)
	for pair := range r.pairs {
		if coversPair(pair, key) {
			return nil
		}
	}
	return fmt.Errorf("coord: schema set %v is not a declared joint pair", schemas)
}
