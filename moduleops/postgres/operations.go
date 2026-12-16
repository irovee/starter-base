package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/scope"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const operationColumns = "id, job_key, job_kind, scope_type, status, schedule, timezone, next_run_at, attempts, max_attempts, operator_paused, operator_revision, locked_by, lease_until, execution_held, hold_reason, COALESCE((SELECT availability FROM background_job_catalog c WHERE c.module_name = scheduled_jobs.module_name AND c.job_key = scheduled_jobs.job_key), 'unavailable') AS availability, COALESCE((SELECT reason_code FROM background_job_catalog c WHERE c.module_name = scheduled_jobs.module_name AND c.job_key = scheduled_jobs.job_key), 'job.unreconciled') AS availability_reason"

func (s *Store) operationQuery(ctx context.Context, q moduleops.OperationQuery) (*gorm.DB, error) {
	if _, err := scope.Parse(q.TenantID); err != nil {
		return nil, fmt.Errorf("valid tenant required: %w", err)
	}
	if q.Limit < 1 || q.Limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	db := s.dbFor(ctx).Table("scheduled_jobs").Where("module_name = ?", s.module)
	if q.Infrastructure {
		db = db.Where("(tenant_id = ? OR tenant_id IS NULL)", q.TenantID)
	} else {
		db = db.Where("tenant_id = ?", q.TenantID)
	}
	if q.JobID != "" {
		if _, err := uuid.Parse(q.JobID); err != nil {
			return nil, fmt.Errorf("invalid job ID")
		}
		db = db.Where("id = ?", q.JobID)
	}
	if q.Status != "" {
		db = db.Where("status = ?", q.Status)
	}
	if q.JobKey != "" {
		db = db.Where("job_key = ?", q.JobKey)
	}
	return db, nil
}
func (s *Store) ListOperations(ctx context.Context, q moduleops.OperationQuery) ([]moduleops.JobSummary, error) {
	db, err := s.operationQuery(ctx, q)
	if err != nil {
		return nil, err
	}
	if q.Cursor != "" {
		if _, err := uuid.Parse(q.Cursor); err != nil {
			return nil, fmt.Errorf("invalid cursor")
		}
		db = db.Where("id < ?", q.Cursor)
	}
	rows := []moduleops.JobSummary{}
	err = db.Select(operationColumns).Order("id DESC").Limit(q.Limit).Scan(&rows).Error
	return rows, err
}
func (s *Store) ListOperationAttempts(ctx context.Context, q moduleops.OperationQuery) ([]moduleops.JobAttempt, error) {
	jobs, err := s.operationQuery(ctx, q)
	if err != nil {
		return nil, err
	}
	db := s.dbFor(ctx).Table("job_runs").Where("job_id IN (?)", jobs.Select("id"))
	if q.Cursor != "" {
		if _, err := uuid.Parse(q.Cursor); err != nil {
			return nil, fmt.Errorf("invalid cursor")
		}
		db = db.Where("id < ?", q.Cursor)
	}
	rows := []moduleops.JobAttempt{}
	err = db.Select("id, job_id, attempt, worker_id, status, started_at, completed_at, heartbeat_at, error_code").Order("id DESC").Limit(q.Limit).Scan(&rows).Error
	return rows, err
}
func (s *Store) InspectWorkerOwner(ctx context.Context) ([]moduleops.WorkerOwner, error) {
	rows := []moduleops.WorkerOwner{}
	err := s.dbFor(ctx).Table("background_worker_owners").Where("module_name = ?", s.module).Scan(&rows).Error
	for i := range rows {
		rows[i].Active = s.now().Before(rows[i].LeaseUntil)
	}
	return rows, err
}

// ListJobHealth returns one row per scheduled job with its most recent
// runs (newest first, bounded). It reads only job metadata and run
// outcomes across tenants for health introspection; payloads, arguments,
// and tenant IDs are never selected.
func (s *Store) ListJobHealth(ctx context.Context, runsPerJob int) ([]moduleops.JobHealth, error) {
	if runsPerJob < 1 {
		runsPerJob = 1
	}
	if runsPerJob > 5 {
		runsPerJob = 5
	}
	type jobRow struct {
		ID       string     `gorm:"column:id"`
		JobKey   string     `gorm:"column:job_key"`
		Kind     string     `gorm:"column:job_kind"`
		Schedule string     `gorm:"column:schedule"`
		Status   string     `gorm:"column:status"`
		NextRun  *time.Time `gorm:"column:next_run_at"`
	}
	var jobs []jobRow
	if err := s.dbFor(ctx).Raw(`SELECT DISTINCT ON (job_key) id, job_key, job_kind, schedule, status, next_run_at FROM scheduled_jobs WHERE module_name = ? ORDER BY job_key, updated_at DESC, id DESC`, s.module).Scan(&jobs).Error; err != nil {
		return nil, err
	}
	for i := range jobs {
		jobs[i].JobKey = strings.TrimSpace(jobs[i].JobKey)
	}
	slices.SortFunc(jobs, func(a, b jobRow) int { return strings.Compare(a.JobKey, b.JobKey) })
	out := make([]moduleops.JobHealth, 0, len(jobs))
	for _, job := range jobs {
		type runRow struct {
			StartedAt  time.Time  `gorm:"column:started_at"`
			FinishedAt *time.Time `gorm:"column:completed_at"`
			Outcome    string     `gorm:"column:status"`
			ErrorCode  string     `gorm:"column:error_code"`
		}
		var runs []runRow
		if err := s.dbFor(ctx).Table("job_runs").
			Select("started_at, completed_at, status, COALESCE(error_code,'') AS error_code").
			Where("job_id = ?", job.ID).
			Order("id DESC").Limit(runsPerJob).
			Scan(&runs).Error; err != nil {
			return nil, err
		}
		health := moduleops.JobHealth{JobKey: job.JobKey, Kind: job.Kind, Schedule: job.Schedule, Status: job.Status, NextRun: job.NextRun, LastRuns: []moduleops.JobRunHealth{}}
		for _, run := range runs {
			health.LastRuns = append(health.LastRuns, moduleops.JobRunHealth{StartedAt: run.StartedAt, FinishedAt: run.FinishedAt, Outcome: run.Outcome, ErrorCode: run.ErrorCode})
		}
		out = append(out, health)
	}
	return out, nil
}

type operationCommandRow struct {
	ID, ModuleName, TenantID, JobID, Action string
	ExpectedRevision, ResultingRevision     int64
	ActorID, Reason, Digest                 string
	CreatedAt                               time.Time
}

func (s *Store) ExecuteOperation(ctx context.Context, c moduleops.OperationCommand) (moduleops.OperationReceipt, error) {
	if strings.TrimSpace(c.ActorID) == "" || strings.TrimSpace(c.Reason) == "" || len(c.Reason) > 1024 || c.ExpectedRevision < 1 {
		return moduleops.OperationReceipt{}, fmt.Errorf("actor, reason and positive revision required")
	}
	id, err := uuid.Parse(c.ID)
	if err != nil || id.Version() != 7 {
		return moduleops.OperationReceipt{}, fmt.Errorf("command_id must be a UUIDv7")
	}
	if _, err := scope.Parse(c.TenantID); err != nil {
		return moduleops.OperationReceipt{}, err
	}
	// Include server-derived identity in replay binding; client JSON omits it.
	encoded, err := json.Marshal([]any{c.ID, s.module, c.TenantID, c.JobID, c.Action, c.ExpectedRevision, c.ActorID, c.Reason, c.Infrastructure})
	if err != nil {
		return moduleops.OperationReceipt{}, err
	}
	sum := sha256.Sum256(encoded)
	digest := hex.EncodeToString(sum[:])
	receipt := moduleops.OperationReceipt{CommandID: c.ID, JobID: c.JobID}
	err = s.withTx(ctx, func(txctx context.Context, tx *gorm.DB) error {
		// All commands emit outbox evidence; acquire the catalog lock before job
		// rows to preserve the same order as owner reconciliation.
		if err := s.lockJobCatalog(txctx); err != nil && !errors.Is(err, moduleops.ErrJobUnavailable) {
			return err
		}
		// Fixed transaction-local RLS setting is derived from authenticated context.
		if err := tx.Exec("SELECT set_config('app.tenant_id', ?, true)", c.TenantID).Error; err != nil {
			return err
		}
		// Serialize command identity before checking its immutable receipt.
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", s.module+":"+c.ID).Error; err != nil {
			return err
		}
		var previous operationCommandRow
		found := tx.Table("background_operation_commands").Where("id = ?", c.ID).Take(&previous).Error
		if found == nil {
			if previous.Digest != digest {
				return moduleops.ErrOperationConflict
			}
			receipt.Revision = previous.ResultingRevision
			receipt.Duplicate = true
			return nil
		}
		if !errors.Is(found, gorm.ErrRecordNotFound) {
			return found
		}
		query, err := s.operationQuery(txctx, moduleops.OperationQuery{TenantID: c.TenantID, Infrastructure: c.Infrastructure, JobID: c.JobID, Limit: 1})
		if err != nil {
			return err
		}
		var job moduleops.JobSummary
		if err := query.Select(operationColumns).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&job).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return moduleops.ErrOperationNotFound
			}
			return err
		}
		if c.Action == "resume" || c.Action == "trigger" || c.Action == "retry" {
			if err := s.requireRunnableJob(txctx, job.JobKey); err != nil {
				return err
			}
		}
		if job.Revision != c.ExpectedRevision || !slices.Contains(moduleops.JobActions(job), c.Action) {
			return moduleops.ErrOperationConflict
		}
		now := s.now().UTC()
		update := map[string]any{"operator_revision": job.Revision + 1, "updated_at": now, "updated_by": c.ActorID}
		switch c.Action {
		case "pause":
			update["operator_paused"] = true
		case "resume":
			update["operator_paused"] = false
			update["execution_held"] = false
			update["hold_reason"] = ""
			if job.ExecutionHeld && job.Status == "disabled" {
				update["status"] = "pending"
			}
		case "trigger":
			update["next_run_at"] = now
		case "retry":
			update["status"] = "retry"
			update["execution_held"] = false
			update["hold_reason"] = ""
			update["next_run_at"] = now
			update["max_attempts"] = job.Attempts + 1
		case "cancel":
			update["status"] = "cancelled"
		default:
			return moduleops.ErrOperationConflict
		}
		if err := tx.Table("scheduled_jobs").Where("id = ? AND module_name = ?", job.ID, s.module).Updates(update).Error; err != nil {
			return err
		}
		row := operationCommandRow{ID: c.ID, ModuleName: s.module, TenantID: c.TenantID, JobID: job.ID, Action: c.Action, ExpectedRevision: job.Revision, ResultingRevision: job.Revision + 1, ActorID: c.ActorID, Reason: c.Reason, Digest: digest, CreatedAt: now}
		if err := tx.Table("background_operation_commands").Create(&row).Error; err != nil {
			return err
		}
		// The immutable receipt is local audit evidence; the outbox publishes the
		// same evidence atomically for external audit consumers.
		envelope := events.Envelope{EventID: c.ID, EventType: s.module + ".background_operation.executed", Version: 1, OccurredAt: now, TenantID: c.TenantID, ActorUserID: c.ActorID, CorrelationID: c.ID, SourceModule: s.module, Data: map[string]any{"command_id": c.ID, "job_id": job.ID, "action": c.Action, "revision": job.Revision + 1, "reason": c.Reason}}
		if err := s.AddOutbox(txctx, moduleops.OutboxRecord{ID: c.ID, AggregateID: job.ID, Envelope: envelope, AvailableAt: now}); err != nil {
			return err
		}
		receipt.Revision = job.Revision + 1
		return nil
	})
	return receipt, err
}
