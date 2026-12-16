package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/irovee/starter-base/entityflow"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
	moduleopspostgres "github.com/irovee/starter-base/moduleops/postgres"
	"github.com/irovee/starter-base/repository"
	"github.com/irovee/starter-base/saga"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var prefixPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

type Store struct {
	db       *gorm.DB
	module   string
	runs     string
	steps    string
	commands string
	history  string
	outbox   moduleops.OutboxWriter
}

func (s *Store) BackgroundScheduler() (moduleops.SchedulerStore, moduleops.RecurringScheduleStore, string, error) {
	store, err := moduleopspostgres.NewStore(s.db, moduleopspostgres.Config{Module: s.module})
	if err != nil {
		return nil, nil, "", err
	}
	return store, store, s.module, nil
}

func NewStore(db *gorm.DB, modulePrefix string) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("saga database is required")
	}
	if !prefixPattern.MatchString(modulePrefix) {
		return nil, fmt.Errorf("invalid saga module prefix %q", modulePrefix)
	}
	return &Store{
		db:       db,
		module:   modulePrefix,
		runs:     modulePrefix + "_saga_runs",
		steps:    modulePrefix + "_saga_steps",
		commands: modulePrefix + "_saga_commands",
		history:  modulePrefix + "_saga_history",
	}, nil
}

// NewStoreWithOutbox builds a saga store whose terminal transitions are
// recorded in the canonical module outbox inside the saga transaction.
func NewStoreWithOutbox(db *gorm.DB, modulePrefix string, outbox moduleops.OutboxWriter) (*Store, error) {
	if outbox == nil {
		return nil, fmt.Errorf("saga terminal outbox writer is required")
	}
	store, err := NewStore(db, modulePrefix)
	if err != nil {
		return nil, err
	}
	store.outbox = outbox
	return store, nil
}

type runRow struct {
	ID                string `gorm:"primaryKey"`
	TenantID          string
	DefinitionName    string
	DefinitionVersion int
	BusinessKey       string
	IdempotencyKey    string
	ActorID           string
	Status            string
	Input             json.RawMessage `gorm:"type:jsonb"`
	Output            json.RawMessage `gorm:"type:jsonb"`
	ErrorCode         string
	ErrorMessage      string
	Revision          int64
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type stepRow struct {
	ID                 string `gorm:"primaryKey"`
	TenantID           string
	RunID              string
	StepIndex          int
	StepKey            string
	Handler            string
	Compensates        bool
	MaxAttempts        int
	TimeoutNanos       int64
	RetryBackoff       json.RawMessage `gorm:"type:jsonb"`
	Status             string
	WorkKind           string
	Attempt            int
	Output             json.RawMessage `gorm:"type:jsonb"`
	Signal             json.RawMessage `gorm:"type:jsonb"`
	WaitKey            string
	WaitCorrelationKey string
	WaitEventType      string
	WaitEventVersion   int
	WaitExpectedDigest string
	WaitDeadline       *time.Time
	WaitCheckpoint     json.RawMessage `gorm:"type:jsonb"`
	LeaseOwner         string
	LeaseUntil         *time.Time
	AvailableAt        time.Time
	ErrorCode          string
	ErrorMessage       string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type commandRow struct {
	ID            string `gorm:"primaryKey"`
	TenantID      string
	EventID       string
	RunID         string
	CommandType   string
	CommandDigest string
	CreatedAt     time.Time
}

type historyRow struct {
	TenantID   string
	RunID      string
	StepKey    string
	EventType  string
	Data       json.RawMessage `gorm:"type:jsonb"`
	OccurredAt time.Time
}

func (s *Store) dbFor(ctx context.Context) *gorm.DB {
	if tx, ok := repository.GORMTxFromContext(ctx); ok {
		return tx.WithContext(ctx)
	}
	return s.db.WithContext(ctx)
}

func (s *Store) Start(ctx context.Context, run saga.Run, definition saga.Definition) (saga.Run, bool, error) {
	db := s.dbFor(ctx)
	var existing runRow
	if err := db.Table(s.runs).Where("tenant_id = ? AND idempotency_key = ?", run.TenantID, run.IdempotencyKey).Take(&existing).Error; err == nil {
		return s.replayStart(db, existing, run)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return saga.Run{}, false, err
	}
	create := func(tx *gorm.DB) error {
		row := toRunRow(run)
		if err := tx.Table(s.runs).Create(&row).Error; err != nil {
			return err
		}
		for index, definitionStep := range definition.Steps {
			backoff, _ := json.Marshal(definitionStep.RetryBackoff)
			max := definitionStep.MaxAttempts
			if max <= 0 {
				max = 8
			}
			step := stepRow{ID: fmt.Sprintf("%s-%04d", run.ID, index), TenantID: run.TenantID, RunID: run.ID, StepIndex: index, StepKey: definitionStep.Key, Handler: definitionStep.Handler, Compensates: definitionStep.Compensates, MaxAttempts: max, TimeoutNanos: int64(definitionStep.Timeout), RetryBackoff: backoff, Status: string(saga.StepPending), WorkKind: string(saga.WorkExecute), Output: json.RawMessage(`{}`), Signal: json.RawMessage(`{}`), WaitCheckpoint: json.RawMessage(`{}`), AvailableAt: run.CreatedAt, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt}
			if err := tx.Table(s.steps).Create(&step).Error; err != nil {
				return err
			}
		}
		links := run.EntityLinks
		if links == nil {
			links = []entityflow.EntityLink{}
		}
		return s.appendHistory(tx, run.TenantID, run.ID, "", "run.started", map[string]any{"definition": run.DefinitionName, "version": run.DefinitionVersion, "entity_links": links}, run.CreatedAt)
	}
	if _, inTx := repository.GORMTxFromContext(ctx); inTx {
		if err := create(db); err != nil {
			return s.resolveStartConflict(db, run, err)
		}
	} else if err := db.Transaction(create); err != nil {
		return s.resolveStartConflict(db, run, err)
	}
	return run, false, nil
}

func (s *Store) Get(ctx context.Context, tenantID string, id string) (saga.Run, error) {
	var row runRow
	db := s.dbFor(ctx)
	err := db.Table(s.runs).Where("tenant_id = ? AND id = ?", tenantID, id).Take(&row).Error
	if err != nil {
		return saga.Run{}, err
	}
	run := mapRun(row)
	run.EntityLinks, err = s.loadScopedEntityLinks(db, tenantID, id)
	return run, err
}

func (s *Store) Claim(ctx context.Context, opts saga.ClaimOptions, registry *saga.Registry) (saga.Work, error) {
	var claimed stepRow
	var run runRow
	var entityLinks []entityflow.EntityLink
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		var expired []stepRow
		if err := tx.Table(s.steps).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("status = ? AND wait_deadline IS NOT NULL AND wait_deadline <= ?", saga.StepWaitingExternal, opts.Now).Find(&expired).Error; err != nil {
			return err
		}
		for _, step := range expired {
			if err := tx.Table(s.steps).Where("tenant_id = ? AND id = ? AND status = ?", step.TenantID, step.ID, saga.StepWaitingExternal).Updates(map[string]any{"status": saga.StepRetry, "available_at": opts.Now, "error_code": "saga.external_wait_timeout", "error_message": "external wait deadline elapsed", "updated_at": opts.Now}).Error; err != nil {
				return err
			}
			if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ? AND status = ?", step.TenantID, step.RunID, saga.RunWaitingExternal).Updates(map[string]any{"status": saga.RunRunning, "error_code": "saga.external_wait_timeout", "updated_at": opts.Now, "revision": gorm.Expr("revision + 1")}).Error; err != nil {
				return err
			}
			if err := s.appendHistory(tx, step.TenantID, step.RunID, step.StepKey, "external.timeout", map[string]any{"deadline": step.WaitDeadline}, opts.Now); err != nil {
				return err
			}
		}
		query := fmt.Sprintf(`tenant_id IS NOT NULL AND ((status IN ? AND available_at <= ?) OR (status = ? AND lease_until <= ?)) AND run_id IN (SELECT id FROM %s WHERE status IN ?) AND (work_kind = ? OR NOT EXISTS (SELECT 1 FROM %s prior WHERE prior.tenant_id = %s.tenant_id AND prior.run_id = %s.run_id AND prior.step_index < %s.step_index AND prior.status NOT IN ?))`, s.runs, s.steps, s.steps, s.steps, s.steps)
		if err := tx.Table(s.steps).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where(query, []string{string(saga.StepPending), string(saga.StepRetry), string(saga.StepCompensating)}, opts.Now, string(saga.StepLeased), opts.Now, []string{string(saga.RunQueued), string(saga.RunRunning), string(saga.RunCompensating)}, saga.WorkCompensate, []saga.StepStatus{saga.StepCompleted, saga.StepCompensated}).Order("created_at, step_index").Take(&claimed).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return saga.ErrNoWork
			}
			return err
		}
		if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", claimed.TenantID, claimed.RunID).Take(&run).Error; err != nil {
			return err
		}
		links, linkErr := s.loadScopedEntityLinks(tx, claimed.TenantID, claimed.RunID)
		if linkErr != nil {
			return linkErr
		}
		entityLinks = links
		claimed.Attempt++
		leaseUntil := opts.Now.Add(opts.LeaseTTL)
		if err := tx.Table(s.steps).Where("tenant_id = ? AND id = ?", claimed.TenantID, claimed.ID).Updates(map[string]any{"status": saga.StepLeased, "attempt": claimed.Attempt, "lease_owner": opts.WorkerID, "lease_until": leaseUntil, "updated_at": opts.Now}).Error; err != nil {
			return err
		}
		if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", run.TenantID, run.ID).Updates(map[string]any{"status": map[bool]saga.RunStatus{true: saga.RunCompensating, false: saga.RunRunning}[claimed.WorkKind == string(saga.WorkCompensate)], "updated_at": opts.Now, "revision": gorm.Expr("revision + 1")}).Error; err != nil {
			return err
		}
		return s.appendHistory(tx, claimed.TenantID, claimed.RunID, claimed.StepKey, "step.leased", map[string]any{"attempt": claimed.Attempt, "kind": claimed.WorkKind, "worker_id": opts.WorkerID}, opts.Now)
	})
	if err != nil {
		return saga.Work{}, err
	}
	definition, ok := registry.Definition(run.DefinitionName, run.DefinitionVersion)
	if !ok {
		return saga.Work{}, fmt.Errorf("saga definition is unavailable")
	}
	if claimed.StepIndex < 0 || claimed.StepIndex >= len(definition.Steps) {
		return saga.Work{}, fmt.Errorf("persisted saga step index is invalid")
	}
	results, err := s.priorResults(ctx, claimed.TenantID, claimed.RunID, claimed.StepIndex)
	if err != nil {
		return saga.Work{}, err
	}
	mappedRun := mapRun(run)
	mappedRun.EntityLinks = append([]entityflow.EntityLink(nil), entityLinks...)
	return saga.Work{Run: mappedRun, EntityLinks: append([]entityflow.EntityLink(nil), entityLinks...), Step: definition.Steps[claimed.StepIndex], Kind: saga.WorkKind(claimed.WorkKind), Attempt: claimed.Attempt, LeaseOwner: opts.WorkerID, PriorResults: results, Signal: claimed.Signal}, nil
}

func (s *Store) Complete(ctx context.Context, work saga.Work, output json.RawMessage, now time.Time) error {
	return s.finishStep(ctx, work, map[string]any{"status": saga.StepCompleted, "output": output, "lease_owner": "", "lease_until": nil, "updated_at": now}, now, false)
}

func (s *Store) Wait(ctx context.Context, work saga.Work, eventType, correlationKey string, now time.Time) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.updateHeld(tx, work, map[string]any{"status": saga.StepWaiting, "wait_key": correlationKey + "|" + eventType, "lease_owner": "", "lease_until": nil, "updated_at": now}); err != nil {
			return err
		}
		if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", work.Run.TenantID, work.Run.ID).Updates(map[string]any{"status": saga.RunWaiting, "updated_at": now, "revision": gorm.Expr("revision + 1")}).Error; err != nil {
			return err
		}
		return s.appendHistory(tx, work.Run.TenantID, work.Run.ID, work.Step.Key, "step.waiting", map[string]any{"event_type": eventType, "correlation_key": correlationKey}, now)
	})
}

func (s *Store) WaitExternal(ctx context.Context, work saga.Work, wait saga.ExternalWait, now time.Time) error {
	if err := wait.Validate(now); err != nil {
		return err
	}
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.updateHeld(tx, work, map[string]any{"status": saga.StepWaitingExternal, "wait_correlation_key": wait.CorrelationKey, "wait_event_type": wait.EventType, "wait_event_version": wait.EventVersion, "wait_expected_digest": wait.ExpectedDigest, "wait_deadline": wait.Deadline.UTC(), "wait_checkpoint": wait.Checkpoint, "lease_owner": "", "lease_until": nil, "updated_at": now}); err != nil {
			return err
		}
		if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", work.Run.TenantID, work.Run.ID).Updates(map[string]any{"status": saga.RunWaitingExternal, "updated_at": now, "revision": gorm.Expr("revision + 1")}).Error; err != nil {
			return err
		}
		if err := s.appendHistory(tx, work.Run.TenantID, work.Run.ID, work.Step.Key, "step.waiting_external", map[string]any{"correlation_key": wait.CorrelationKey, "event_type": wait.EventType, "event_version": wait.EventVersion, "expected_digest": wait.ExpectedDigest, "deadline": wait.Deadline.UTC()}, now); err != nil {
			return err
		}
		return s.appendExternalWaitOutbox(ctx, tx, work, wait, now)
	})
}

func (s *Store) Retry(ctx context.Context, work saga.Work, code, message string, next, now time.Time) error {
	status := saga.StepRetry
	if work.Kind == saga.WorkCompensate {
		status = saga.StepCompensating
	}
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.updateHeld(tx, work, map[string]any{"status": status, "available_at": next, "error_code": code, "error_message": truncate(message), "lease_owner": "", "lease_until": nil, "updated_at": now}); err != nil {
			return err
		}
		return s.appendHistory(tx, work.Run.TenantID, work.Run.ID, work.Step.Key, "step.retry_scheduled", map[string]any{"attempt": work.Attempt, "next_attempt_at": next, "code": code}, now)
	})
}

func (s *Store) Fail(ctx context.Context, work saga.Work, code, message string, now time.Time) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.updateHeld(tx, work, map[string]any{"status": saga.StepFailed, "error_code": code, "error_message": truncate(message), "lease_owner": "", "lease_until": nil, "updated_at": now}); err != nil {
			return err
		}
		if err := s.appendHistory(tx, work.Run.TenantID, work.Run.ID, work.Step.Key, "step.failed", map[string]any{"attempt": work.Attempt, "code": code}, now); err != nil {
			return err
		}
		return s.beginCompensation(ctx, tx, work.Run, work.Step, now, code, message)
	})
}

func (s *Store) CompleteCompensation(ctx context.Context, work saga.Work, now time.Time) error {
	return s.finishStep(ctx, work, map[string]any{"status": saga.StepCompensated, "lease_owner": "", "lease_until": nil, "updated_at": now}, now, true)
}

func (s *Store) FailCompensation(ctx context.Context, work saga.Work, code, message string, now time.Time) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.updateHeld(tx, work, map[string]any{"status": saga.StepFailed, "error_code": code, "error_message": truncate(message), "lease_owner": "", "lease_until": nil, "updated_at": now}); err != nil {
			return err
		}
		if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", work.Run.TenantID, work.Run.ID).Updates(map[string]any{"status": saga.RunManualIntervention, "error_code": code, "error_message": truncate(message), "updated_at": now, "revision": gorm.Expr("revision + 1")}).Error; err != nil {
			return err
		}
		if err := s.appendHistory(tx, work.Run.TenantID, work.Run.ID, work.Step.Key, "compensation.failed", map[string]any{"attempt": work.Attempt, "code": code}, now); err != nil {
			return err
		}
		return s.appendTerminalOutbox(ctx, tx, work.Run.TenantID, work.Run.ID, saga.RunManualIntervention, now)
	})
}

func (s *Store) Signal(ctx context.Context, tenantID string, eventID, waitKey string, payload json.RawMessage, now time.Time) (saga.Run, bool, error) {
	var run runRow
	replay := false
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		var existing commandRow
		if err := tx.Table(s.commands).Where("tenant_id = ? AND event_id = ?", tenantID, eventID).Take(&existing).Error; err == nil {
			replay = true
			return tx.Table(s.runs).Where("tenant_id = ? AND id = ?", tenantID, existing.RunID).Take(&run).Error
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var step stepRow
		if err := tx.Table(s.steps).Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND status = ? AND wait_key = ?", tenantID, saga.StepWaiting, waitKey).Take(&step).Error; err != nil {
			return err
		}
		if err := tx.Table(s.steps).Where("tenant_id = ? AND id = ?", tenantID, step.ID).Updates(map[string]any{"status": saga.StepPending, "signal": payload, "wait_key": "", "available_at": now, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", tenantID, step.RunID).Updates(map[string]any{"status": saga.RunRunning, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := tx.Table(s.commands).Create(&commandRow{ID: commandID(tenantID, eventID), TenantID: tenantID, EventID: eventID, RunID: step.RunID, CommandType: "signal", CreatedAt: now}).Error; err != nil {
			return err
		}
		if err := s.appendHistory(tx, tenantID, step.RunID, step.StepKey, "signal.received", map[string]any{"event_id": eventID}, now); err != nil {
			return err
		}
		return tx.Table(s.runs).Where("tenant_id = ? AND id = ?", tenantID, step.RunID).Take(&run).Error
	})
	return mapRun(run), replay, err
}

func (s *Store) ResumeExternal(ctx context.Context, tenantID string, fact saga.ExternalFact, now time.Time) (saga.Run, bool, error) {
	if strings.TrimSpace(tenantID) == "" {
		return saga.Run{}, false, fmt.Errorf("tenant is required")
	}
	if err := fact.Validate(); err != nil {
		return saga.Run{}, false, err
	}
	encoded, _ := json.Marshal(fact)
	factHash := fmt.Sprintf("%x", sha256.Sum256(encoded))
	var run runRow
	replay := false
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		var existing commandRow
		if err := tx.Table(s.commands).Where("tenant_id = ? AND event_id = ?", tenantID, fact.EventID).Take(&existing).Error; err == nil {
			if existing.CommandType != "resume_external" || existing.CommandDigest != factHash || existing.RunID != fact.RunID {
				return fmt.Errorf("external event ID was reused with conflicting evidence")
			}
			replay = true
			return tx.Table(s.runs).Where("tenant_id = ? AND id = ?", tenantID, fact.RunID).Take(&run).Error
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var step stepRow
		if err := tx.Table(s.steps).Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND run_id = ? AND step_key = ?", tenantID, fact.RunID, fact.StepKey).Take(&step).Error; err != nil {
			return err
		}
		if saga.StepStatus(step.Status) != saga.StepWaitingExternal {
			return fmt.Errorf("external fact is out of order; step status is %q", step.Status)
		}
		if step.WaitCorrelationKey != fact.CorrelationKey || step.WaitEventType != fact.EventType || step.WaitEventVersion != fact.EventVersion || step.WaitExpectedDigest != fact.Digest {
			return fmt.Errorf("external fact does not match pinned wait contract")
		}
		if step.WaitDeadline == nil || now.After(*step.WaitDeadline) || fact.OccurredAt.After(*step.WaitDeadline) {
			return fmt.Errorf("external fact arrived after the pinned deadline")
		}
		if err := tx.Table(s.runs).Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ? AND status = ?", tenantID, fact.RunID, saga.RunWaitingExternal).Take(&run).Error; err != nil {
			return err
		}
		if err := tx.Table(s.commands).Create(&commandRow{ID: commandID(tenantID, fact.EventID), TenantID: tenantID, EventID: fact.EventID, RunID: fact.RunID, CommandType: "resume_external", CommandDigest: factHash, CreatedAt: now}).Error; err != nil {
			return err
		}
		if fact.Outcome == saga.ExternalSucceeded {
			result := tx.Table(s.steps).Where("tenant_id = ? AND id = ? AND status = ?", tenantID, step.ID, saga.StepWaitingExternal).Updates(map[string]any{"status": saga.StepCompleted, "output": fact.Payload, "signal": fact.Payload, "wait_correlation_key": "", "wait_event_type": "", "wait_event_version": 0, "wait_expected_digest": "", "wait_deadline": nil, "updated_at": now})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("external wait changed concurrently")
			}
			var remaining int64
			if err := tx.Table(s.steps).Where("tenant_id = ? AND run_id = ? AND status IN ?", tenantID, fact.RunID, []saga.StepStatus{saga.StepPending, saga.StepRetry, saga.StepWaiting, saga.StepWaitingExternal, saga.StepLeased}).Count(&remaining).Error; err != nil {
				return err
			}
			runStatus := saga.RunRunning
			if remaining == 0 {
				runStatus = saga.RunCompleted
			}
			if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", tenantID, fact.RunID).Updates(map[string]any{"status": runStatus, "output": fact.Payload, "updated_at": now, "revision": gorm.Expr("revision + 1")}).Error; err != nil {
				return err
			}
			if err := s.appendHistory(tx, tenantID, fact.RunID, fact.StepKey, "external.completed", map[string]any{"event_id": fact.EventID, "digest": fact.Digest}, now); err != nil {
				return err
			}
			if runStatus == saga.RunCompleted {
				if err := s.appendHistory(tx, tenantID, fact.RunID, "", "run.completed", nil, now); err != nil {
					return err
				}
				if err := s.appendTerminalOutbox(ctx, tx, tenantID, fact.RunID, saga.RunCompleted, now); err != nil {
					return err
				}
			}
		} else {
			code := "saga.external_failed"
			if fact.Outcome == saga.ExternalRejected {
				code = "saga.external_rejected"
			}
			result := tx.Table(s.steps).Where("tenant_id = ? AND id = ? AND status = ?", tenantID, step.ID, saga.StepWaitingExternal).Updates(map[string]any{"status": saga.StepFailed, "signal": fact.Payload, "error_code": code, "error_message": string(fact.Outcome), "updated_at": now})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("external wait changed concurrently")
			}
			if err := s.beginCompensation(ctx, tx, mapRun(run), saga.StepDefinition{Key: fact.StepKey}, now, code, string(fact.Outcome)); err != nil {
				return err
			}
		}
		return tx.Table(s.runs).Where("tenant_id = ? AND id = ?", tenantID, fact.RunID).Take(&run).Error
	})
	return mapRun(run), replay, err
}

func (s *Store) Cancel(ctx context.Context, tenantID string, id, reason string, now time.Time) (saga.Run, error) {
	var row runRow
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Table(s.runs).Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", tenantID, id).Take(&row).Error; err != nil {
			return err
		}
		switch saga.RunStatus(row.Status) {
		case saga.RunCompleted, saga.RunCompensated, saga.RunFailed, saga.RunCancelled, saga.RunManualIntervention:
			return fmt.Errorf("saga run in terminal status %q cannot be cancelled", row.Status)
		}
		var activeLeases int64
		if err := tx.Table(s.steps).Where("tenant_id = ? AND run_id = ? AND status = ? AND lease_until > ?", tenantID, id, saga.StepLeased, now).Count(&activeLeases).Error; err != nil {
			return err
		}
		if activeLeases > 0 {
			return fmt.Errorf("saga run has an active step lease; retry cancellation after the lease expires")
		}
		workRun := mapRun(row)
		if err := s.beginCompensation(ctx, tx, workRun, saga.StepDefinition{}, now, "saga.cancelled", reason); err != nil {
			return err
		}
		return tx.Table(s.runs).Where("tenant_id = ? AND id = ?", tenantID, id).Take(&row).Error
	})
	return mapRun(row), err
}

func (s *Store) InspectRecovery(ctx context.Context, tenantID string, runID string) (saga.RecoveryInspection, error) {
	if strings.TrimSpace(tenantID) == "" || strings.TrimSpace(runID) == "" {
		return saga.RecoveryInspection{}, fmt.Errorf("tenant and saga run ID are required")
	}
	return s.inspectRecovery(s.dbFor(ctx), tenantID, runID)
}

func (s *Store) ResumeRetry(ctx context.Context, tenantID string, command saga.ResumeCommand, now time.Time) (saga.RecoveryInspection, bool, error) {
	if strings.TrimSpace(tenantID) == "" {
		return saga.RecoveryInspection{}, false, fmt.Errorf("tenant is required")
	}
	if err := command.Validate(); err != nil {
		return saga.RecoveryInspection{}, false, err
	}
	if s.outbox == nil {
		return saga.RecoveryInspection{}, false, fmt.Errorf("governed saga commands require an outbox")
	}
	encoded, _ := json.Marshal(command)
	digest := fmt.Sprintf("%x", sha256.Sum256(encoded))
	var inspection saga.RecoveryInspection
	replay := false
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", tenantID+":"+command.IdempotencyKey).Error; err != nil {
			return err
		}
		var existing commandRow
		if err := tx.Table(s.commands).Where("tenant_id = ? AND event_id = ?", tenantID, command.IdempotencyKey).Take(&existing).Error; err == nil {
			if existing.CommandType != "operator_resume" || existing.CommandDigest != digest || existing.RunID != command.RunID {
				return fmt.Errorf("saga recovery idempotency key was reused with a different command")
			}
			replay = true
			var inspectErr error
			inspection, inspectErr = s.inspectRecovery(tx, tenantID, command.RunID)
			return inspectErr
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		var run runRow
		if err := tx.Table(s.runs).Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", tenantID, command.RunID).Take(&run).Error; err != nil {
			return err
		}
		if run.Revision != command.ExpectedRevision {
			return fmt.Errorf("saga recovery version conflict: expected %d, current %d", command.ExpectedRevision, run.Revision)
		}
		var step stepRow
		if err := tx.Table(s.steps).Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND run_id = ? AND step_key = ?", tenantID, command.RunID, command.StepKey).Take(&step).Error; err != nil {
			return err
		}
		if step.LeaseUntil != nil && step.LeaseUntil.After(now) {
			return fmt.Errorf("saga recovery cannot resume an actively leased step")
		}
		nextStepStatus, nextRunStatus, transitionErr := recoveryTransition(run, step, now)
		if transitionErr != nil {
			return transitionErr
		}
		stepUpdates := map[string]any{"status": nextStepStatus, "available_at": now, "lease_owner": "", "lease_until": nil, "updated_at": now}
		if step.Status == string(saga.StepFailed) && step.WorkKind == string(saga.WorkExecute) {
			stepUpdates["attempt"] = max(step.MaxAttempts-1, 0)
		}
		result := tx.Table(s.steps).Where("tenant_id = ? AND id = ? AND status = ?", tenantID, step.ID, step.Status).Updates(stepUpdates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("saga recovery step changed concurrently")
		}
		runResult := tx.Table(s.runs).Where("tenant_id = ? AND id = ? AND revision = ?", tenantID, command.RunID, command.ExpectedRevision).Updates(map[string]any{"status": nextRunStatus, "updated_at": now, "revision": gorm.Expr("revision + 1")})
		if runResult.Error != nil {
			return runResult.Error
		}
		if runResult.RowsAffected != 1 {
			return fmt.Errorf("saga recovery run changed concurrently")
		}
		if err := tx.Table(s.commands).Create(&commandRow{ID: commandID(tenantID, command.IdempotencyKey), TenantID: tenantID, EventID: command.IdempotencyKey, RunID: command.RunID, CommandType: "operator_resume", CommandDigest: digest, CreatedAt: now}).Error; err != nil {
			return err
		}
		if err := s.appendHistory(tx, tenantID, command.RunID, command.StepKey, "operator.retry_resumed", map[string]any{"actor_id": command.ActorID, "reason": command.Reason, "source_evidence": command.SourceEvidence, "command_digest": digest}, now); err != nil {
			return err
		}
		if err := s.appendOperatorOutbox(ctx, tx, tenantID, command.RunID, command.IdempotencyKey, "retry", command.ActorID, command.Reason, digest, now); err != nil {
			return err
		}
		var inspectErr error
		inspection, inspectErr = s.inspectRecovery(tx, tenantID, command.RunID)
		return inspectErr
	})
	return inspection, replay, err
}

func recoveryTransition(run runRow, step stepRow, now time.Time) (saga.StepStatus, saga.RunStatus, error) {
	stepStatus := saga.StepStatus(step.Status)
	runStatus := saga.RunStatus(run.Status)
	switch {
	case (stepStatus == saga.StepRetry || stepStatus == saga.StepCompensating) && !step.AvailableAt.After(now):
		// Re-publish no facts and preserve the persisted attempt and work kind.
		return stepStatus, runStatus, nil
	case stepStatus == saga.StepFailed && runStatus == saga.RunManualIntervention && saga.WorkKind(step.WorkKind) == saga.WorkCompensate:
		return saga.StepCompensating, saga.RunCompensating, nil
	// A failed execute step in a failed run is always terminal: Fail schedules
	// no retry, whether retries were exhausted (attempt >= maxAttempts) or the
	// step failed permanent on an early attempt. Operator resume is its only
	// path, so eligibility must not require exhaustion.
	case stepStatus == saga.StepFailed && runStatus == saga.RunFailed && saga.WorkKind(step.WorkKind) == saga.WorkExecute:
		return saga.StepRetry, saga.RunRunning, nil
	default:
		return "", "", fmt.Errorf("saga recovery step is not eligible internal work: run=%q step=%q kind=%q available_at=%s", run.Status, step.Status, step.WorkKind, step.AvailableAt.UTC().Format(time.RFC3339Nano))
	}
}

func (s *Store) inspectRecovery(db *gorm.DB, tenantID string, runID string) (saga.RecoveryInspection, error) {
	var run runRow
	if err := db.Table(s.runs).Where("tenant_id = ? AND id = ?", tenantID, runID).Take(&run).Error; err != nil {
		return saga.RecoveryInspection{}, err
	}
	var rows []stepRow
	if err := db.Table(s.steps).Where("tenant_id = ? AND run_id = ?", tenantID, runID).Order("step_index ASC").Find(&rows).Error; err != nil {
		return saga.RecoveryInspection{}, err
	}
	steps := make([]saga.RecoveryStep, 0, len(rows))
	for _, row := range rows {
		steps = append(steps, saga.RecoveryStep{Key: row.StepKey, Status: saga.StepStatus(row.Status), Kind: saga.WorkKind(row.WorkKind), Attempt: row.Attempt, MaxAttempts: row.MaxAttempts, AvailableAt: row.AvailableAt, LeaseUntil: row.LeaseUntil, ErrorCode: row.ErrorCode, WaitEvent: row.WaitEventType, WaitVersion: row.WaitEventVersion, WaitDeadline: row.WaitDeadline})
	}
	entityLinks, err := s.loadScopedEntityLinks(db, tenantID, runID)
	if err != nil {
		return saga.RecoveryInspection{}, err
	}
	view := saga.RecoveryRun{ID: run.ID, TenantID: run.TenantID, DefinitionName: run.DefinitionName, DefinitionVersion: run.DefinitionVersion, BusinessKey: run.BusinessKey, EntityLinks: entityLinks, Status: saga.RunStatus(run.Status), Revision: run.Revision, ErrorCode: run.ErrorCode, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt}
	return saga.RecoveryInspection{Run: view, Steps: steps}, nil
}

func (s *Store) finishStep(ctx context.Context, work saga.Work, values map[string]any, now time.Time, compensation bool) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.updateHeld(tx, work, values); err != nil {
			return err
		}
		event := "step.completed"
		if compensation {
			event = "step.compensated"
		}
		if err := s.appendHistory(tx, work.Run.TenantID, work.Run.ID, work.Step.Key, event, nil, now); err != nil {
			return err
		}
		if compensation {
			return s.queuePreviousCompensation(ctx, tx, work.Run, work.Step.Key, now)
		}
		var pending int64
		if err := tx.Table(s.steps).Where("tenant_id = ? AND run_id = ? AND status IN ?", work.Run.TenantID, work.Run.ID, []saga.StepStatus{saga.StepPending, saga.StepRetry, saga.StepWaiting, saga.StepWaitingExternal, saga.StepLeased}).Count(&pending).Error; err != nil {
			return err
		}
		if pending == 0 {
			if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", work.Run.TenantID, work.Run.ID).Updates(map[string]any{"status": saga.RunCompleted, "output": values["output"], "updated_at": now, "revision": gorm.Expr("revision + 1")}).Error; err != nil {
				return err
			}
			if err := s.appendHistory(tx, work.Run.TenantID, work.Run.ID, "", "run.completed", nil, now); err != nil {
				return err
			}
			return s.appendTerminalOutbox(ctx, tx, work.Run.TenantID, work.Run.ID, saga.RunCompleted, now)
		}
		return nil
	})
}

func (s *Store) beginCompensation(ctx context.Context, tx *gorm.DB, run saga.Run, _ saga.StepDefinition, now time.Time, code, message string) error {
	var previous stepRow
	err := tx.Table(s.steps).Where("tenant_id = ? AND run_id = ? AND status = ? AND compensates = ?", run.TenantID, run.ID, saga.StepCompleted, true).Order("step_index DESC").Take(&previous).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		terminal := saga.RunFailed
		event := "run.failed"
		if code == "saga.cancelled" {
			terminal = saga.RunCancelled
			event = "run.cancelled"
		}
		if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", run.TenantID, run.ID).Updates(map[string]any{"status": terminal, "error_code": code, "error_message": truncate(message), "updated_at": now, "revision": gorm.Expr("revision + 1")}).Error; err != nil {
			return err
		}
		if err := s.appendHistory(tx, run.TenantID, run.ID, "", event, map[string]any{"code": code}, now); err != nil {
			return err
		}
		return s.appendTerminalOutbox(ctx, tx, run.TenantID, run.ID, terminal, now)
	}
	if err != nil {
		return err
	}
	if err := tx.Table(s.steps).Where("tenant_id = ? AND id = ?", run.TenantID, previous.ID).Updates(map[string]any{"status": saga.StepCompensating, "work_kind": saga.WorkCompensate, "attempt": 0, "available_at": now, "updated_at": now}).Error; err != nil {
		return err
	}
	if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", run.TenantID, run.ID).Updates(map[string]any{"status": saga.RunCompensating, "error_code": code, "error_message": truncate(message), "updated_at": now, "revision": gorm.Expr("revision + 1")}).Error; err != nil {
		return err
	}
	return s.appendHistory(tx, run.TenantID, run.ID, previous.StepKey, "compensation.started", map[string]any{"code": code}, now)
}

func (s *Store) queuePreviousCompensation(ctx context.Context, tx *gorm.DB, run saga.Run, currentKey string, now time.Time) error {
	var current stepRow
	if err := tx.Table(s.steps).Where("tenant_id = ? AND run_id = ? AND step_key = ?", run.TenantID, run.ID, currentKey).Take(&current).Error; err != nil {
		return err
	}
	var previous stepRow
	err := tx.Table(s.steps).Where("tenant_id = ? AND run_id = ? AND step_index < ? AND status = ? AND compensates = ?", run.TenantID, run.ID, current.StepIndex, saga.StepCompleted, true).Order("step_index DESC").Take(&previous).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		terminal := saga.RunCompensated
		event := "run.compensated"
		var persisted runRow
		if loadErr := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", run.TenantID, run.ID).Take(&persisted).Error; loadErr != nil {
			return loadErr
		}
		if persisted.ErrorCode == "saga.cancelled" {
			terminal = saga.RunCancelled
			event = "run.cancelled"
		}
		if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", run.TenantID, run.ID).Updates(map[string]any{"status": terminal, "updated_at": now, "revision": gorm.Expr("revision + 1")}).Error; err != nil {
			return err
		}
		if err := s.appendHistory(tx, run.TenantID, run.ID, "", event, nil, now); err != nil {
			return err
		}
		return s.appendTerminalOutbox(ctx, tx, run.TenantID, run.ID, terminal, now)
	}
	if err != nil {
		return err
	}
	return tx.Table(s.steps).Where("tenant_id = ? AND id = ?", run.TenantID, previous.ID).Updates(map[string]any{"status": saga.StepCompensating, "work_kind": saga.WorkCompensate, "attempt": 0, "available_at": now, "updated_at": now}).Error
}

func (s *Store) resolveStartConflict(db *gorm.DB, run saga.Run, original error) (saga.Run, bool, error) {
	var existing runRow
	if err := db.Table(s.runs).Where("tenant_id = ? AND idempotency_key = ?", run.TenantID, run.IdempotencyKey).Take(&existing).Error; err != nil {
		return saga.Run{}, false, original
	}
	return s.replayStart(db, existing, run)
}

func (s *Store) replayStart(db *gorm.DB, existing runRow, requested saga.Run) (saga.Run, bool, error) {
	result, replay, err := replayResult(existing, requested)
	if err != nil {
		return saga.Run{}, false, err
	}
	startLinks, err := s.loadScopedStartEntityLinks(db, existing.TenantID, existing.ID)
	if err != nil {
		return saga.Run{}, false, err
	}
	if !equalEntityLinks(startLinks, requested.EntityLinks) {
		return saga.Run{}, false, fmt.Errorf("saga idempotency key was already used for different entity links")
	}
	result.EntityLinks, err = s.loadScopedEntityLinks(db, existing.TenantID, existing.ID)
	if err != nil {
		return saga.Run{}, false, err
	}
	return result, replay, nil
}

func replayResult(existing runRow, requested saga.Run) (saga.Run, bool, error) {
	if existing.DefinitionName != requested.DefinitionName || existing.DefinitionVersion != requested.DefinitionVersion || existing.BusinessKey != requested.BusinessKey || !jsonEqual(existing.Input, requested.Input) {
		return saga.Run{}, false, fmt.Errorf("saga idempotency key was already used for a different command")
	}
	return mapRun(existing), true, nil
}

func jsonEqual(left, right json.RawMessage) bool {
	var l any
	var r any
	if json.Unmarshal(left, &l) != nil || json.Unmarshal(right, &r) != nil {
		return string(left) == string(right)
	}
	lb, _ := json.Marshal(l)
	rb, _ := json.Marshal(r)
	return string(lb) == string(rb)
}

func (s *Store) appendHistory(tx *gorm.DB, tenantID string, runID, stepKey, eventType string, data any, now time.Time) error {
	payload := json.RawMessage(`{}`)
	if data != nil {
		encoded, err := json.Marshal(data)
		if err != nil {
			return err
		}
		payload = encoded
	}
	return tx.Table(s.history).Create(&historyRow{TenantID: tenantID, RunID: runID, StepKey: stepKey, EventType: eventType, Data: payload, OccurredAt: now}).Error
}

func (s *Store) appendTerminalOutbox(ctx context.Context, tx *gorm.DB, tenantID string, runID string, status saga.RunStatus, now time.Time) error {
	if s.outbox == nil {
		return nil
	}
	var row runRow
	if err := tx.Table(s.runs).Where("tenant_id = ? AND id = ?", tenantID, runID).Take(&row).Error; err != nil {
		return err
	}
	eventID := fmt.Sprintf("saga:%s:%s", runID, status)
	envelope := events.Envelope{
		EventID:      eventID,
		EventType:    fmt.Sprintf("%s.saga.%s", s.module, status),
		Version:      1,
		OccurredAt:   now.UTC(),
		TenantID:     tenantID,
		SourceModule: s.module,
		Data: map[string]any{
			"run_id":             row.ID,
			"definition_name":    row.DefinitionName,
			"definition_version": row.DefinitionVersion,
			"business_key":       row.BusinessKey,
			"status":             row.Status,
			"revision":           row.Revision,
			"error_code":         row.ErrorCode,
		},
	}
	links, err := s.loadScopedEntityLinks(tx, tenantID, runID)
	if err != nil {
		return err
	}
	metadata, err := entityflow.MetadataForEntityLinks(links, entityflow.Execution{WorkflowID: fmt.Sprintf("%s@%d", row.DefinitionName, row.DefinitionVersion), ExecutionID: runID})
	if err != nil {
		return err
	}
	envelope.Metadata = metadata
	txCtx := repository.ContextWithGORMTx(ctx, tx)
	return s.outbox.AddOutbox(txCtx, moduleops.OutboxRecord{ID: eventID, AggregateID: runID, Envelope: envelope})
}

func (s *Store) appendExternalWaitOutbox(ctx context.Context, tx *gorm.DB, work saga.Work, wait saga.ExternalWait, now time.Time) error {
	if s.outbox == nil {
		return nil
	}
	eventID := fmt.Sprintf("saga:%s:%s:waiting_external:%d", work.Run.ID, work.Step.Key, work.Attempt)
	envelope := events.Envelope{EventID: eventID, EventType: fmt.Sprintf("%s.saga.waiting_external", s.module), Version: 1, OccurredAt: now.UTC(), TenantID: work.Run.TenantID, SourceModule: s.module, Data: map[string]any{"run_id": work.Run.ID, "step_key": work.Step.Key, "correlation_key": wait.CorrelationKey, "event_type": wait.EventType, "event_version": wait.EventVersion, "expected_digest": wait.ExpectedDigest, "deadline": wait.Deadline.UTC(), "checkpoint": json.RawMessage(wait.Checkpoint)}}
	metadata, err := entityflow.MetadataForEntityLinks(work.Run.EntityLinks, entityflow.Execution{WorkflowID: fmt.Sprintf("%s@%d/%s", work.Run.DefinitionName, work.Run.DefinitionVersion, work.Step.Key), ExecutionID: work.Run.ID})
	if err != nil {
		return err
	}
	envelope.Metadata = metadata
	return s.outbox.AddOutbox(repository.ContextWithGORMTx(ctx, tx), moduleops.OutboxRecord{ID: eventID, AggregateID: work.Run.ID, Envelope: envelope})
}

func (s *Store) updateHeld(db *gorm.DB, work saga.Work, values map[string]any) error {
	result := db.Table(s.steps).Where("tenant_id = ? AND run_id = ? AND step_key = ? AND status = ? AND lease_owner = ?", work.Run.TenantID, work.Run.ID, work.Step.Key, saga.StepLeased, work.LeaseOwner).Updates(values)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("saga step lease is no longer held")
	}
	return nil
}
func (s *Store) priorResults(ctx context.Context, tenantID string, runID string, index int) (map[string]json.RawMessage, error) {
	var rows []stepRow
	if err := s.dbFor(ctx).Table(s.steps).Where("tenant_id = ? AND run_id = ? AND step_index < ? AND status IN ?", tenantID, runID, index, []saga.StepStatus{saga.StepCompleted, saga.StepCompensated}).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	for _, row := range rows {
		out[row.StepKey] = row.Output
	}
	return out, nil
}
func toRunRow(run saga.Run) runRow {
	return runRow{ID: run.ID, TenantID: run.TenantID, DefinitionName: run.DefinitionName, DefinitionVersion: run.DefinitionVersion, BusinessKey: run.BusinessKey, IdempotencyKey: run.IdempotencyKey, ActorID: run.ActorID, Status: string(run.Status), Input: nonNilJSON(run.Input), Output: nonNilJSON(run.Output), ErrorCode: run.ErrorCode, ErrorMessage: run.ErrorMessage, Revision: run.Revision, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt}
}
func mapRun(row runRow) saga.Run {
	return saga.Run{ID: row.ID, TenantID: row.TenantID, DefinitionName: row.DefinitionName, DefinitionVersion: row.DefinitionVersion, BusinessKey: row.BusinessKey, IdempotencyKey: row.IdempotencyKey, ActorID: row.ActorID, Status: saga.RunStatus(row.Status), Input: row.Input, Output: row.Output, ErrorCode: row.ErrorCode, ErrorMessage: row.ErrorMessage, Revision: row.Revision, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}
func truncate(value string) string {
	if len(value) > 2000 {
		return value[:2000]
	}
	return value
}

func nonNilJSON(value json.RawMessage) json.RawMessage {
	if len(value) == 0 {
		return json.RawMessage(`{}`)
	}
	return value
}

func commandID(tenantID string, eventID string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(tenantID+"\x00"+eventID)))
}

// loadScopedEntityLinks reads the exact start/link history records for one
// run using an opaque scope-string tenant. It mirrors loadEntityLinks without
// importing a tenant identity package; tenant-scoped history rows store the
// same canonical string either way, so the query is unchanged.
func (s *Store) loadScopedEntityLinks(db *gorm.DB, tenantID string, runID string) ([]entityflow.EntityLink, error) {
	links, err := s.loadScopedEntityLinksForRuns(db, tenantID, []string{runID})
	if err != nil {
		return nil, err
	}
	return links[runID], nil
}

// loadScopedStartEntityLinks reads only the run.started history record using
// an opaque scope-string tenant. It mirrors loadStartEntityLinks without
// importing a tenant identity package.
func (s *Store) loadScopedStartEntityLinks(db *gorm.DB, tenantID string, runID string) ([]entityflow.EntityLink, error) {
	var row entityLinksHistoryRow
	if err := db.Table(s.history).
		Select("run_id, event_type, data").
		Where("tenant_id = ? AND run_id = ? AND event_type = ?", tenantID, runID, "run.started").
		Take(&row).Error; err != nil {
		return nil, err
	}
	var data struct {
		Definition  string                  `json:"definition"`
		Version     int                     `json:"version"`
		EntityLinks []entityflow.EntityLink `json:"entity_links"`
	}
	decoder := json.NewDecoder(bytes.NewReader(row.Data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&data); err != nil {
		return nil, fmt.Errorf("decode start entity links for saga %s: %w", runID, err)
	}
	if err := entityflow.ValidateEntityLinks(data.EntityLinks); err != nil {
		return nil, fmt.Errorf("validate start entity links for saga %s: %w", runID, err)
	}
	return data.EntityLinks, nil
}

func (s *Store) loadScopedEntityLinksForRuns(db *gorm.DB, tenantID string, runIDs []string) (map[string][]entityflow.EntityLink, error) {
	result := make(map[string][]entityflow.EntityLink, len(runIDs))
	if len(runIDs) == 0 {
		return result, nil
	}
	var rows []entityLinksHistoryRow
	if err := db.Table(s.history).
		Select("run_id, event_type, data").
		Where("tenant_id = ? AND run_id IN ? AND event_type IN ?", tenantID, runIDs, []string{"run.started", entityLinksAddedEvent}).
		Order("run_id ASC, sequence_id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		var data struct {
			Definition  string                  `json:"definition"`
			Version     int                     `json:"version"`
			EntityLinks []entityflow.EntityLink `json:"entity_links"`
		}
		decoder := json.NewDecoder(bytes.NewReader(row.Data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&data); err != nil {
			return nil, fmt.Errorf("decode %s entity links for saga %s: %w", row.EventType, row.RunID, err)
		}
		if err := entityflow.ValidateEntityLinks(data.EntityLinks); err != nil {
			return nil, fmt.Errorf("validate %s entity links for saga %s: %w", row.EventType, row.RunID, err)
		}
		links := mergeEntityLinks(result[row.RunID], data.EntityLinks)
		if len(links) > maxSagaEntityLinks {
			return nil, fmt.Errorf("saga %s exceeds the entity-link limit", row.RunID)
		}
		result[row.RunID] = links
	}
	return result, nil
}
