package saga

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/irovee/starter-base/entityflow"
	"github.com/irovee/starter-base/repository"
)

var ErrInspectionNotFound = errors.New("saga run not found")

// RecordReference is authored by the business handler, never inferred from
// output JSON or resolved through another module's database.
type RecordReference struct {
	Module   string `json:"module"`
	Resource string `json:"resource"`
	RecordID string `json:"record_id"`
}
type TraceEvent struct {
	Sequence   int64     `json:"sequence" gorm:"column:sequence_id"`
	StepKey    string    `json:"step_key"`
	EventType  string    `json:"event_type"`
	OccurredAt time.Time `json:"occurred_at"`
}
type StepRecordReferences struct {
	StepKey string            `json:"step_key"`
	Records []RecordReference `json:"records"`
}
type Trace struct {
	RecoveryInspection
	Events         []TraceEvent           `json:"events"`
	Records        []StepRecordReferences `json:"records"`
	RecordCoverage string                 `json:"record_coverage"`
	NextSequence   int64                  `json:"next_sequence,omitempty"`
}
type InspectionQuery struct {
	Cursor     string
	Limit      int
	Status     string
	Definition string
}
type InspectionStore interface {
	ListRuns(context.Context, string, InspectionQuery) ([]RecoveryRun, error)
	InspectTrace(context.Context, string, string, int64, int) (Trace, error)
}
type RecordCompletionStore interface {
	CompleteWithRecords(context.Context, Work, json.RawMessage, []RecordReference, []entityflow.EntityLink, time.Time) error
}

func (r *Registry) Definitions() []Definition {
	r.mu.RLock()
	defer r.mu.RUnlock()
	definitions := make([]Definition, 0, len(r.definitions))
	for _, definition := range r.definitions {
		copy := definition
		copy.Steps = append([]StepDefinition{}, definition.Steps...)
		for i := range copy.Steps {
			copy.Steps[i].RetryBackoff = append([]time.Duration{}, copy.Steps[i].RetryBackoff...)
		}
		definitions = append(definitions, copy)
	}
	sort.Slice(definitions, func(i, j int) bool {
		if definitions[i].Name == definitions[j].Name {
			return definitions[i].Version < definitions[j].Version
		}
		return definitions[i].Name < definitions[j].Name
	})
	return definitions
}
func (s *Service) Definitions() []Definition { return s.registry.Definitions() }

// ListSagaRunsByEntity adapts saga inspection to the EntityFlow reader port.
// The supplied tenant must exactly match the tenant already authenticated on
// context; it never selects or retargets authority.
func (s *Service) ListRunsByEntity(ctx context.Context, ref entityflow.Ref, limit int) ([]entityflow.SagaRunEvidence, error) {
	authenticated, ok := repository.ScopeTenantID(ctx)
	if !ok {
		return nil, fmt.Errorf("authenticated tenant required")
	}
	store, ok := s.store.(entityflow.SagaEvidenceReader)
	if !ok {
		return nil, fmt.Errorf("saga entity inspection is unavailable")
	}
	return store.ListSagaRunsByEntity(ctx, authenticated, ref, limit)
}

func (s *Service) ListSagaRunsByEntity(ctx context.Context, tenantID string, ref entityflow.Ref, limit int) ([]entityflow.SagaRunEvidence, error) {
	authenticated, ok := repository.ScopeTenantID(ctx)
	if !ok || authenticated != tenantID {
		return nil, fmt.Errorf("authenticated tenant context mismatch")
	}
	return s.ListRunsByEntity(ctx, ref, limit)
}

func (s *Service) List(ctx context.Context, q InspectionQuery) ([]RecoveryRun, error) {
	id, ok := repository.ScopeTenantID(ctx)
	if !ok {
		return nil, fmt.Errorf("authenticated tenant required")
	}
	if q.Limit < 1 || q.Limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	store, ok := s.store.(InspectionStore)
	if !ok {
		return nil, fmt.Errorf("saga inspection is unavailable")
	}
	return store.ListRuns(ctx, id, q)
}
func (s *Service) Trace(ctx context.Context, id string, after int64, limit int) (Trace, error) {
	tenantID, ok := repository.ScopeTenantID(ctx)
	if !ok || tenantID == "" {
		return Trace{}, fmt.Errorf("authenticated tenant required")
	}
	if id == "" || after < 0 || limit < 1 || limit > 100 {
		return Trace{}, fmt.Errorf("run and bounded history query required")
	}
	store, ok := s.store.(InspectionStore)
	if !ok {
		return Trace{}, fmt.Errorf("saga inspection is unavailable")
	}
	return store.InspectTrace(ctx, tenantID, id, after, limit)
}

// OperationsService publishes the worker's exact registry and repository to
// Base registration without creating a competing saga implementation.
func (w *Worker) OperationsService() *Service {
	return &Service{store: w.store, registry: w.registry, now: w.now}
}

// CancelCommand binds cancellation to the observed run revision and a durable
// operator intent. Business compensation continues through the existing saga.
type CancelCommand struct {
	RunID            string `json:"run_id"`
	CommandID        string `json:"command_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	ActorID          string `json:"actor_id"`
	Reason           string `json:"reason"`
}
type GovernedCancelStore interface {
	CancelGoverned(context.Context, string, CancelCommand, time.Time) (RecoveryInspection, bool, error)
}

func (s *Service) CancelGoverned(ctx context.Context, c CancelCommand) (RecoveryInspection, bool, error) {
	id, ok := repository.ScopeTenantID(ctx)
	if !ok {
		return RecoveryInspection{}, false, fmt.Errorf("authenticated tenant required")
	}
	if c.RunID == "" || c.CommandID == "" || c.ActorID == "" || c.Reason == "" || len(c.Reason) > 1024 || c.ExpectedRevision < 1 {
		return RecoveryInspection{}, false, fmt.Errorf("cancellation identity, actor, reason and revision required")
	}
	store, ok := s.store.(GovernedCancelStore)
	if !ok {
		return RecoveryInspection{}, false, fmt.Errorf("governed saga cancellation unavailable")
	}
	return store.CancelGoverned(ctx, id, c, s.now())
}
