package saga

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/irovee/starter-base/entityflow"
	"github.com/irovee/starter-base/repository"
	baseusecase "github.com/irovee/starter-base/usecase"
)

type Service struct {
	store    Store
	registry *Registry
	now      func() time.Time
}

func NewService(store Store, registry *Registry) (*Service, error) {
	if store == nil || registry == nil {
		return nil, fmt.Errorf("saga store and registry are required")
	}
	return &Service{store: store, registry: registry, now: func() time.Time { return time.Now().UTC() }}, nil
}

func (s *Service) Start(ctx context.Context, command StartCommand) (Run, bool, error) {
	tenantID, ok := repository.ScopeTenantID(ctx)
	if !ok {
		return Run{}, false, fmt.Errorf("tenant_id is required")
	}
	definition, ok := s.registry.Definition(command.DefinitionName, command.DefinitionVersion)
	if !ok {
		return Run{}, false, fmt.Errorf("saga definition %s@%d is not registered", command.DefinitionName, command.DefinitionVersion)
	}
	if strings.TrimSpace(command.BusinessKey) == "" || strings.TrimSpace(command.IdempotencyKey) == "" {
		return Run{}, false, fmt.Errorf("saga business key and idempotency key are required")
	}
	if definition.EntityScoped && len(command.EntityLinks) == 0 {
		return Run{}, false, fmt.Errorf("saga %s@%d requires explicit entity links", definition.Name, definition.Version)
	}
	if err := entityflow.ValidateEntityLinks(command.EntityLinks); err != nil {
		return Run{}, false, err
	}
	now := s.now()
	run := Run{ID: baseusecase.DefaultIDGenerator(), TenantID: tenantID, DefinitionName: definition.Name, DefinitionVersion: definition.Version, BusinessKey: command.BusinessKey, EntityLinks: slices.Clone(command.EntityLinks), IdempotencyKey: command.IdempotencyKey, ActorID: command.ActorID, Status: RunQueued, Input: command.Input, Revision: 1, CreatedAt: now, UpdatedAt: now}
	return s.store.Start(ctx, run, definition)
}

func (s *Service) Get(ctx context.Context, runID string) (Run, error) {
	tenantID, ok := repository.ScopeTenantID(ctx)
	if !ok {
		return Run{}, fmt.Errorf("tenant_id is required")
	}
	if strings.TrimSpace(runID) == "" {
		return Run{}, fmt.Errorf("saga run ID is required")
	}
	return s.store.Get(ctx, tenantID, runID)
}

func (s *Service) Signal(ctx context.Context, eventID, correlationKey, eventType string, payload []byte) (Run, bool, error) {
	tenantID, ok := repository.ScopeTenantID(ctx)
	if !ok {
		return Run{}, false, fmt.Errorf("tenant_id is required")
	}
	if strings.TrimSpace(eventID) == "" || strings.TrimSpace(correlationKey) == "" || strings.TrimSpace(eventType) == "" {
		return Run{}, false, fmt.Errorf("saga event ID, correlation key, and event type are required")
	}
	return s.store.Signal(ctx, tenantID, eventID, correlationKey+"|"+eventType, payload, s.now())
}

func (s *Service) ResumeExternal(ctx context.Context, fact ExternalFact) (Run, bool, error) {
	tenantID, ok := repository.ScopeTenantID(ctx)
	if !ok {
		return Run{}, false, fmt.Errorf("tenant_id is required")
	}
	if err := fact.Validate(); err != nil {
		return Run{}, false, err
	}
	return s.store.ResumeExternal(ctx, tenantID, fact, s.now())
}

func (s *Service) Cancel(ctx context.Context, runID, reason string) (Run, error) {
	tenantID, ok := repository.ScopeTenantID(ctx)
	if !ok {
		return Run{}, fmt.Errorf("tenant_id is required")
	}
	if strings.TrimSpace(runID) == "" || strings.TrimSpace(reason) == "" {
		return Run{}, fmt.Errorf("saga run ID and cancellation reason are required")
	}
	return s.store.Cancel(ctx, tenantID, runID, reason, s.now())
}

func (s *Service) InspectRecovery(ctx context.Context, runID string) (RecoveryInspection, error) {
	tenantID, ok := repository.ScopeTenantID(ctx)
	if !ok {
		return RecoveryInspection{}, fmt.Errorf("tenant_id is required")
	}
	if strings.TrimSpace(runID) == "" {
		return RecoveryInspection{}, fmt.Errorf("saga run ID is required")
	}
	store, ok := s.store.(RecoveryStore)
	if !ok {
		return RecoveryInspection{}, fmt.Errorf("saga store does not support governed recovery")
	}
	inspection, err := store.InspectRecovery(ctx, tenantID, runID)
	if err != nil {
		return RecoveryInspection{}, err
	}
	if _, ok := s.registry.Definition(inspection.Run.DefinitionName, inspection.Run.DefinitionVersion); !ok {
		return RecoveryInspection{}, fmt.Errorf("persisted saga definition is unavailable")
	}
	return inspection, nil
}

func (s *Service) ResumeRetry(ctx context.Context, command ResumeCommand) (RecoveryInspection, bool, error) {
	tenantID, ok := repository.ScopeTenantID(ctx)
	if !ok {
		return RecoveryInspection{}, false, fmt.Errorf("tenant_id is required")
	}
	if err := command.Validate(); err != nil {
		return RecoveryInspection{}, false, err
	}
	store, ok := s.store.(RecoveryStore)
	if !ok {
		return RecoveryInspection{}, false, fmt.Errorf("saga store does not support governed recovery")
	}
	inspection, err := store.InspectRecovery(ctx, tenantID, command.RunID)
	if err != nil {
		return RecoveryInspection{}, false, err
	}
	if _, ok := s.registry.Definition(inspection.Run.DefinitionName, inspection.Run.DefinitionVersion); !ok {
		return RecoveryInspection{}, false, fmt.Errorf("persisted saga definition is unavailable")
	}
	return store.ResumeRetry(ctx, tenantID, command, s.now())
}
