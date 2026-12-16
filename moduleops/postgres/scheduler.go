package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/moduleops"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type scheduledJobRow struct {
	ID                  string
	ModuleName          string
	JobKey              string
	TenantID            string
	JobKind             string
	OperationID         string
	IdempotencyKey      string
	PayloadDigest       string
	ScopeType           string
	ScopeKey            string
	Schedule            string
	Timezone            string
	MisfirePolicy       string
	ConcurrencyPolicy   string
	JitterSeconds       int
	PayloadJSON         []byte
	Status              string
	NextRunAt           time.Time
	LockedBy            string
	LockedAt            *time.Time
	LeaseUntil          *time.Time
	Attempts            int
	MaxAttempts         int
	TimeoutSeconds      int
	RetryBackoffSeconds int
	MaxBackoffSeconds   int
	RunID               string
	ResultKind          string
}

const upsertScheduleSQL = `
		INSERT INTO scheduled_jobs (
			id, module_name, job_key, tenant_id, job_kind, scope_type, scope_key,
			schedule, timezone, misfire_policy, concurrency_policy,
			jitter_seconds, payload_json, status, next_run_at,
			max_attempts, timeout_seconds, retry_backoff_seconds, max_backoff_seconds, created_at, updated_at, execution_held, hold_reason
		) VALUES (?, ?, ?, NULLIF(?, '')::uuid, 'recurring', ?, ?, ?, ?, ?, ?, ?, '{}'::jsonb, ?, ?, ?, ?, ?, ?, ?, ?,
 COALESCE((SELECT availability <> 'registered' FROM background_job_catalog WHERE module_name=? AND job_key=?),EXISTS(SELECT 1 FROM background_worker_owners WHERE module_name=?)),
 CASE WHEN EXISTS(SELECT 1 FROM background_worker_owners WHERE module_name=?) THEN COALESCE((SELECT reason_code FROM background_job_catalog WHERE module_name=? AND job_key=?),'job.unreconciled') ELSE '' END)
		ON CONFLICT (module_name, job_key, scope_type, scope_key) WHERE job_kind = 'recurring' DO UPDATE SET
			tenant_id = EXCLUDED.tenant_id,
			schedule = EXCLUDED.schedule,
			timezone = EXCLUDED.timezone,
			misfire_policy = EXCLUDED.misfire_policy,
			concurrency_policy = EXCLUDED.concurrency_policy,
			jitter_seconds = EXCLUDED.jitter_seconds,
			max_attempts = EXCLUDED.max_attempts,
			timeout_seconds = EXCLUDED.timeout_seconds,
			retry_backoff_seconds = EXCLUDED.retry_backoff_seconds,
			max_backoff_seconds = EXCLUDED.max_backoff_seconds,
			status = CASE
				WHEN EXCLUDED.status = 'disabled' AND scheduled_jobs.status <> 'running' THEN 'disabled'
				WHEN EXCLUDED.status = 'pending' AND scheduled_jobs.status IN ('disabled', 'failed', 'complete', 'cancelled') THEN 'pending'
				ELSE scheduled_jobs.status
			END,
			next_run_at = CASE
				WHEN scheduled_jobs.status IN ('pending', 'disabled', 'failed', 'complete', 'cancelled') THEN EXCLUDED.next_run_at
				ELSE scheduled_jobs.next_run_at
			END,
			attempts = CASE
				WHEN EXCLUDED.status = 'pending' AND scheduled_jobs.status IN ('disabled', 'failed', 'complete', 'cancelled') THEN 0
				ELSE scheduled_jobs.attempts
			END,
			updated_at = EXCLUDED.updated_at`

func (store *Store) UpsertSchedule(ctx context.Context, schedule moduleops.RecurringSchedule) error {
	if strings.TrimSpace(schedule.Module) != store.module {
		return fmt.Errorf("schedule module %q does not match store module %q", schedule.Module, store.module)
	}
	if err := validateStableKey("job key", schedule.JobKey); err != nil {
		return err
	}
	if schedule.Concurrency != moduleops.ConcurrencyForbid {
		return fmt.Errorf("recurring schedule %q requires unsupported concurrency policy %q; PostgreSQL scheduler supports forbid", schedule.JobKey, schedule.Concurrency)
	}
	if schedule.MaxAttempts < 1 || schedule.NextRunAt.IsZero() {
		return fmt.Errorf("schedule max attempts and next run time are required")
	}
	if schedule.Jitter < 0 || schedule.Jitter%time.Second != 0 {
		return fmt.Errorf("schedule jitter must be a non-negative whole number of seconds")
	}
	if schedule.Timeout <= 0 || schedule.Timeout%time.Second != 0 || schedule.RetryBackoff < 0 || schedule.RetryBackoff%time.Second != 0 || schedule.MaxBackoff < schedule.RetryBackoff || schedule.MaxBackoff%time.Second != 0 {
		return fmt.Errorf("schedule timeout and retry backoffs must be valid whole-second durations")
	}
	definition := moduleops.ScheduleDefinition{
		Cron: schedule.Cron, Timezone: schedule.Timezone, Scope: schedule.ScopeType,
		Misfire: schedule.MisfirePolicy, Jitter: schedule.Jitter,
	}
	if err := moduleops.ValidateScheduleDefinition(definition); err != nil {
		return err
	}
	scopeKey := strings.TrimSpace(schedule.ScopeKey)
	tenantID := ""
	switch schedule.ScopeType {
	case moduleops.ScheduleScopeGlobal:
		if scopeKey != "" {
			return fmt.Errorf("global schedule scope key must be empty")
		}
	case moduleops.ScheduleScopeTenant:
		if scopeKey == "" {
			return fmt.Errorf("tenant schedule scope key is required")
		}
		tenantID = scopeKey
	case moduleops.ScheduleScopePartitioned:
		if scopeKey == "" {
			return fmt.Errorf("partitioned schedule scope key is required")
		}
	}
	now := store.now().UTC()
	status := "pending"
	if schedule.Disabled {
		status = "disabled"
	}
	return store.withTx(ctx, func(txctx context.Context, _ *gorm.DB) error {
		if err := store.lockJobCatalog(txctx); err != nil && !errors.Is(err, moduleops.ErrJobUnavailable) {
			return err
		}
		if err := store.dbFor(txctx).Exec(upsertScheduleSQL,
			uuid.Must(uuid.NewV7()).String(), store.module, schedule.JobKey, tenantID, schedule.ScopeType, scopeKey,
			schedule.Cron, schedule.Timezone, schedule.MisfirePolicy, schedule.Concurrency,
			int(schedule.Jitter/time.Second), status, schedule.NextRunAt.UTC(), schedule.MaxAttempts,
			int(schedule.Timeout/time.Second), int(schedule.RetryBackoff/time.Second), int(schedule.MaxBackoff/time.Second), now, now, store.module, schedule.JobKey, store.module, store.module, store.module, schedule.JobKey,
		).Error; err != nil {
			return fmt.Errorf("upsert recurring schedule %s: %w", schedule.JobKey, err)
		}
		return nil
	})
}

func (store *Store) EnqueueOneOff(ctx context.Context, job moduleops.OneOffJob) (moduleops.OneOffJobReservation, error) {
	if err := store.validateOneOffJob(job); err != nil {
		return moduleops.OneOffJobReservation{}, err
	}
	var receipt moduleops.OneOffJobReservation
	err := store.withTx(ctx, func(txctx context.Context, _ *gorm.DB) error {
		if err := store.lockJobCatalog(txctx); err != nil {
			return err
		}
		if err := store.requireRunnableJob(txctx, job.JobKey); err != nil {
			return err
		}
		var err error
		receipt, err = store.enqueueOneOff(txctx, job)
		return err
	})
	return receipt, err
}
func (store *Store) enqueueOneOff(ctx context.Context, job moduleops.OneOffJob) (moduleops.OneOffJobReservation, error) {
	jobID := uuid.Must(uuid.NewV7()).String()
	now := store.now().UTC()
	result := store.dbFor(ctx).Exec(`
		INSERT INTO scheduled_jobs (
			id, module_name, job_key, tenant_id, job_kind, operation_id, idempotency_key, payload_digest,
			scope_type, scope_key, schedule, timezone, misfire_policy, concurrency_policy,
			jitter_seconds, payload_json, status, next_run_at, max_attempts, created_at, updated_at
		) VALUES (?, ?, ?, ?::uuid, 'one_off', ?::uuid, ?, ?, 'tenant', ?, '', 'UTC', 'run_once', 'forbid', 0, ?::jsonb, 'pending', ?, ?, ?, ?)
		ON CONFLICT (module_name, tenant_id, job_key, idempotency_key) WHERE job_kind = 'one_off' DO NOTHING`,
		jobID, store.module, job.JobKey, job.TenantID, job.OperationID, job.IdempotencyKey, job.PayloadDigest,
		job.TenantID, string(job.Payload), job.AvailableAt.UTC(), job.MaxAttempts, now, now)
	if result.Error != nil {
		return moduleops.OneOffJobReservation{}, fmt.Errorf("enqueue one-off job: %w", result.Error)
	}
	if result.RowsAffected == 1 {
		return moduleops.OneOffJobReservation{JobID: jobID}, nil
	}
	var existing scheduledJobRow
	if err := store.dbFor(ctx).Table("scheduled_jobs").Where("module_name = ? AND tenant_id = ?::uuid AND job_key = ? AND idempotency_key = ? AND job_kind = 'one_off'", store.module, job.TenantID, job.JobKey, job.IdempotencyKey).Take(&existing).Error; err != nil {
		return moduleops.OneOffJobReservation{}, fmt.Errorf("load duplicate one-off job: %w", err)
	}
	if existing.PayloadDigest != job.PayloadDigest || existing.OperationID != job.OperationID {
		return moduleops.OneOffJobReservation{}, fmt.Errorf("one-off idempotency key conflicts with another payload")
	}
	return moduleops.OneOffJobReservation{JobID: existing.ID, Duplicate: true}, nil
}

func (store *Store) CancelOneOff(ctx context.Context, tenantID, jobID string, cancelledAt time.Time) error {
	if strings.TrimSpace(tenantID) == "" || strings.TrimSpace(jobID) == "" || cancelledAt.IsZero() {
		return fmt.Errorf("one-off tenant, job, and cancellation time are required")
	}
	result := store.dbFor(ctx).Table("scheduled_jobs").Where("id = ?::uuid AND tenant_id = ?::uuid AND module_name = ? AND job_kind = 'one_off' AND status IN ('pending','retry')", jobID, tenantID, store.module).Updates(map[string]any{"status": "cancelled", "updated_at": cancelledAt.UTC()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("one-off job cannot be cancelled in its current state")
	}
	return nil
}

func (store *Store) AssertLease(ctx context.Context, lease moduleops.JobLease) error {
	if err := store.validateJobLease(lease); err != nil {
		return err
	}
	var count int64
	err := store.dbFor(ctx).Table("scheduled_jobs").Where("id = ?::uuid AND module_name = ? AND status = 'running' AND locked_by = ? AND attempts = ? AND lease_until > ?", lease.JobID, store.module, lease.WorkerID, lease.Attempt, store.now().UTC()).Count(&count).Error
	if err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("job lease is no longer owned")
	}
	return nil
}

func (store *Store) ClaimAndRenew(ctx context.Context, workerID string, now time.Time, leaseDuration time.Duration, limit int, eligibleJobKeys []string, active []moduleops.JobLease) (moduleops.ClaimCycle, error) {
	if strings.TrimSpace(workerID) == "" || now.IsZero() || leaseDuration <= 0 || limit < 0 || limit > 100 {
		return moduleops.ClaimCycle{}, fmt.Errorf("scheduler worker ID, current time, positive lease duration, and limit from 0 to 100 are required")
	}
	for _, lease := range active {
		if err := store.validateJobLease(lease); err != nil {
			return moduleops.ClaimCycle{}, err
		}
		if lease.WorkerID != workerID {
			return moduleops.ClaimCycle{}, fmt.Errorf("active lease worker does not match claim worker")
		}
	}

	var cycle moduleops.ClaimCycle
	err := store.withTx(ctx, func(txctx context.Context, _ *gorm.DB) error {
		owned, err := store.acquireCatalogOwner(txctx, workerID, now, leaseDuration)
		if err != nil {
			return err
		}
		if !owned {
			cycle.Renewed = map[string]time.Time{}
			return nil
		}
		cycle, err = store.claimAndRenew(txctx, workerID, now, leaseDuration, limit, eligibleJobKeys, active)
		return err
	})
	return cycle, err
}
func (store *Store) claimAndRenew(ctx context.Context, workerID string, now time.Time, leaseDuration time.Duration, limit int, eligibleJobKeys []string, active []moduleops.JobLease) (moduleops.ClaimCycle, error) {
	workerID = strings.TrimSpace(workerID)
	if workerID == "" || now.IsZero() || leaseDuration <= 0 || limit < 0 || limit > 100 {
		return moduleops.ClaimCycle{}, fmt.Errorf("scheduler worker ID, current time, positive lease duration, and limit from 0 to 100 are required")
	}
	now = now.UTC()
	leaseUntil := now.Add(leaseDuration)
	type activeLease struct {
		JobID   string `json:"job_id"`
		RunID   string `json:"run_id"`
		Attempt int    `json:"attempt"`
	}
	activeRows := make([]activeLease, 0, len(active))
	for _, lease := range active {
		if err := store.validateJobLease(lease); err != nil {
			return moduleops.ClaimCycle{}, err
		}
		if lease.WorkerID != workerID {
			return moduleops.ClaimCycle{}, fmt.Errorf("active lease worker does not match claim worker")
		}
		activeRows = append(activeRows, activeLease{JobID: lease.JobID, RunID: lease.RunID, Attempt: lease.Attempt})
	}
	activeJSON, err := json.Marshal(activeRows)
	if err != nil {
		return moduleops.ClaimCycle{}, fmt.Errorf("encode active scheduler leases: %w", err)
	}
	eligibleJSON, err := json.Marshal(append([]string{}, eligibleJobKeys...))
	if err != nil {
		return moduleops.ClaimCycle{}, fmt.Errorf("encode eligible scheduler job keys: %w", err)
	}
	// GORM expands slice arguments that appear directly after an opening
	// parenthesis. Bind the encoded documents as strings so each JSON document
	// remains one parameter for PostgreSQL's explicit jsonb casts.
	activeJSONText := string(activeJSON)
	eligibleJSONText := string(eligibleJSON)
	rows := make([]scheduledJobRow, 0, limit)
	err = store.dbFor(ctx).Raw(`
		WITH owner AS (
   INSERT INTO background_worker_owners (module_name, worker_id, generation, heartbeat_at, lease_until)
   VALUES (?, ?, 1, ?, ?)
   ON CONFLICT (module_name) DO UPDATE SET
    worker_id = EXCLUDED.worker_id,
    generation = CASE WHEN background_worker_owners.worker_id = EXCLUDED.worker_id
      AND background_worker_owners.lease_until > EXCLUDED.heartbeat_at
      THEN background_worker_owners.generation ELSE background_worker_owners.generation + 1 END,
    heartbeat_at = EXCLUDED.heartbeat_at, lease_until = EXCLUDED.lease_until
   WHERE background_worker_owners.worker_id = EXCLUDED.worker_id
      OR background_worker_owners.lease_until <= EXCLUDED.heartbeat_at
   RETURNING module_name
  ), eligible_job_keys AS MATERIALIZED (
			SELECT jsonb_array_elements_text(?::jsonb) AS job_key
		), active_leases AS MATERIALIZED (
			SELECT job_id, run_id, attempt
			FROM jsonb_to_recordset(?::jsonb) AS lease(job_id uuid, run_id uuid, attempt integer)
		), renewed_jobs AS (
			UPDATE scheduled_jobs AS job SET lease_until = ?, updated_at = ?
			FROM active_leases AS lease
			WHERE job.id = lease.job_id AND job.module_name = ? AND job.status = 'running'
			  AND job.locked_by = ? AND job.attempts = lease.attempt
    AND job.lease_until > ? AND EXISTS (SELECT 1 FROM owner)
			RETURNING job.*
		), renewed_runs AS (
			UPDATE job_runs AS run SET heartbeat_at = ?
			FROM active_leases AS lease JOIN renewed_jobs AS job ON job.id = lease.job_id
			WHERE run.id = lease.run_id AND run.job_id = lease.job_id AND run.status = 'running'
			RETURNING run.id, run.job_id
		), candidates AS MATERIALIZED (
			SELECT id, status, locked_by, attempts, max_attempts,
			       -- Attempt numbering resumes from the live attempts counter.
			       -- Completed-run history must not accumulate here: recurring
			       -- jobs reset attempts on every success, so folding history
			       -- in would permanently exhaust them after max_attempts
			       -- cumulative runs. attempts alone preserves crash-resume
			       -- numbering because a claim always persists next_attempt.
			       attempts + 1 AS next_attempt
			FROM scheduled_jobs
			WHERE module_name = ? AND NOT operator_paused AND NOT execution_held AND EXISTS (SELECT 1 FROM owner)
 AND EXISTS (SELECT 1 FROM background_job_catalog AS policy WHERE policy.module_name=scheduled_jobs.module_name AND policy.job_key=scheduled_jobs.job_key AND policy.availability='registered')
			  AND (?::jsonb = '[]'::jsonb OR job_key IN (SELECT job_key FROM eligible_job_keys))
			  AND NOT EXISTS (SELECT 1 FROM active_leases WHERE active_leases.job_id = scheduled_jobs.id)
			  AND (((status IN ('pending', 'retry')) AND next_run_at <= ?)
			       OR (status = 'running' AND lease_until <= ?))
			ORDER BY next_run_at, id LIMIT ? FOR UPDATE SKIP LOCKED
		), expired_runs AS (
			UPDATE job_runs AS run SET status = 'failed', completed_at = ?, heartbeat_at = ?,
				error_code = 'lease_expired', error_message = 'worker lease expired before completion'
			FROM candidates AS candidate WHERE candidate.status = 'running'
				AND run.job_id = candidate.id AND run.worker_id = candidate.locked_by AND run.status = 'running'
		), exhausted AS (
			UPDATE scheduled_jobs AS job SET status = 'failed', locked_by = '', locked_at = NULL,
				lease_until = NULL, updated_at = ?
			FROM candidates AS candidate WHERE job.id = candidate.id
				AND candidate.next_attempt > candidate.max_attempts RETURNING job.id
		), claimed AS (
			UPDATE scheduled_jobs AS job SET status = 'running', attempts = candidate.next_attempt,
				locked_by = ?, locked_at = ?, lease_until = ?, updated_at = ?
			FROM candidates AS candidate WHERE job.id = candidate.id
				AND candidate.next_attempt <= candidate.max_attempts RETURNING job.*
		), created_runs AS (
			INSERT INTO job_runs (id, job_id, attempt, worker_id, status, started_at, heartbeat_at, created_at)
			SELECT uuidv7(), id, attempts, ?, 'running', ?, ?, ? FROM claimed RETURNING id, job_id
		)
		SELECT claimed.*, created_runs.id AS run_id, 'claimed' AS result_kind FROM claimed
		JOIN created_runs ON created_runs.job_id = claimed.id
		UNION ALL
		SELECT renewed_jobs.*, renewed_runs.id AS run_id, 'renewed' AS result_kind FROM renewed_jobs
		JOIN renewed_runs ON renewed_runs.job_id = renewed_jobs.id`,
		store.module, workerID, now, leaseUntil,
		eligibleJSONText, activeJSONText, leaseUntil, now, store.module, workerID, now, now,
		store.module, eligibleJSONText, now, now, limit, now, now, now,
		workerID, now, leaseUntil, now, workerID, now, now, now,
	).Scan(&rows).Error
	if err != nil {
		return moduleops.ClaimCycle{}, fmt.Errorf("claim and renew scheduled jobs: %w", err)
	}
	result := moduleops.ClaimCycle{Leases: make([]moduleops.JobLease, 0, len(rows)), Renewed: make(map[string]time.Time, len(active))}
	for _, row := range rows {
		lease := moduleops.JobLease{
			JobID: row.ID, RunID: row.RunID, WorkerID: workerID, Module: store.module, JobKey: row.JobKey,
			TenantID: row.TenantID, Payload: append([]byte(nil), row.PayloadJSON...), Attempt: row.Attempts, LeaseUntil: leaseUntil,
		}
		if row.ResultKind == "renewed" {
			result.Renewed[row.ID] = leaseUntil
			continue
		}
		result.Leases = append(result.Leases, lease)
	}
	return result, nil
}

// Claim is retained as a repository diagnostic boundary. Production workers
// use ClaimAndRenew so only one periodic SQL statement reaches the database.
func (store *Store) Claim(ctx context.Context, workerID string, now time.Time, limit int) ([]moduleops.JobLease, error) {
	cycle, err := store.ClaimAndRenew(ctx, workerID, now, store.leaseDuration, limit, nil, nil)
	return cycle.Leases, err
}

func (store *Store) Renew(ctx context.Context, lease moduleops.JobLease, until time.Time) error {
	if err := store.validateJobLease(lease); err != nil {
		return err
	}
	if until.IsZero() || !until.After(store.now().UTC()) {
		return fmt.Errorf("job lease renewal must extend into the future")
	}
	return store.withTx(ctx, func(_ context.Context, tx *gorm.DB) error {
		result := tx.Table("scheduled_jobs").Where(
			"id = ? AND module_name = ? AND status = 'running' AND locked_by = ? AND attempts = ?",
			lease.JobID, store.module, lease.WorkerID, lease.Attempt,
		).Updates(map[string]any{"lease_until": until.UTC(), "updated_at": store.now().UTC()})
		if result.Error != nil {
			return fmt.Errorf("renew scheduled job %s: %w", lease.JobID, result.Error)
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("renew scheduled job %s: lease is no longer owned", lease.JobID)
		}
		result = tx.Table("job_runs").Where("id = ? AND job_id = ? AND status = 'running'", lease.RunID, lease.JobID).
			Update("heartbeat_at", store.now().UTC())
		if result.Error != nil {
			return fmt.Errorf("heartbeat job run %s: %w", lease.RunID, result.Error)
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("heartbeat job run %s: run is no longer active", lease.RunID)
		}
		return nil
	})
}

func (store *Store) Complete(ctx context.Context, lease moduleops.JobLease, completedAt time.Time) error {
	if completedAt.IsZero() {
		return fmt.Errorf("job completion time is required")
	}
	return store.finishJob(ctx, lease, completedAt.UTC(), false, nil, "")
}

func (store *Store) Fail(ctx context.Context, lease moduleops.JobLease, failedAt time.Time, retryAt *time.Time, reason string) error {
	if failedAt.IsZero() {
		return fmt.Errorf("job failure time is required")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return fmt.Errorf("job failure reason is required")
	}
	if retryAt != nil && retryAt.Before(failedAt) {
		return fmt.Errorf("job retry time cannot precede failure time")
	}
	return store.finishJob(ctx, lease, failedAt.UTC(), true, retryAt, reason)
}

func (store *Store) finishJob(ctx context.Context, lease moduleops.JobLease, occurredAt time.Time, failed bool, retryAt *time.Time, reason string) error {
	if err := store.validateJobLease(lease); err != nil {
		return err
	}
	return store.withTx(ctx, func(_ context.Context, tx *gorm.DB) error {
		var row scheduledJobRow
		if err := tx.Table("scheduled_jobs").Where(
			"id = ? AND module_name = ? AND status = 'running' AND locked_by = ? AND attempts = ?",
			lease.JobID, store.module, lease.WorkerID, lease.Attempt,
		).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("finish scheduled job %s: lease is no longer owned", lease.JobID)
			}
			return fmt.Errorf("load scheduled job %s: %w", lease.JobID, err)
		}
		jobStatus := "complete"
		scheduleUpdates := map[string]any{"locked_by": "", "locked_at": nil, "lease_until": nil, "updated_at": occurredAt}
		if failed && retryAt != nil && lease.Attempt < row.MaxAttempts {
			jobStatus = "failed"
			scheduleUpdates["status"] = "retry"
			scheduleUpdates["next_run_at"] = retryAt.UTC()
		} else if failed {
			jobStatus = "failed"
			scheduleUpdates["status"] = "failed"
		} else if row.JobKind == "one_off" {
			scheduleUpdates["status"] = "complete"
		} else {
			base := occurredAt
			if moduleops.MisfirePolicy(row.MisfirePolicy) == moduleops.MisfireCatchUp {
				base = row.NextRunAt
			}
			next, err := moduleops.NextCronOccurrence(row.Schedule, row.Timezone, base)
			if err != nil {
				return fmt.Errorf("calculate next run for scheduled job %s: %w", row.ID, err)
			}
			next = next.Add(deterministicJitter(row.ID, next, row.JitterSeconds))
			scheduleUpdates["status"] = "pending"
			scheduleUpdates["next_run_at"] = next
			scheduleUpdates["attempts"] = 0
		}
		if err := tx.Table("scheduled_jobs").Where("id = ?", row.ID).Updates(scheduleUpdates).Error; err != nil {
			return fmt.Errorf("finish scheduled job %s: %w", row.ID, err)
		}
		runUpdates := map[string]any{"status": jobStatus, "completed_at": occurredAt, "heartbeat_at": occurredAt}
		if jobStatus == "failed" {
			runUpdates["error_code"] = "job_failed"
			runUpdates["error_message"] = truncate(reason, 2048)
		}
		result := tx.Table("job_runs").Where("id = ? AND job_id = ? AND status = 'running'", lease.RunID, row.ID).Updates(runUpdates)
		if result.Error != nil {
			return fmt.Errorf("finish job run %s: %w", lease.RunID, result.Error)
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("finish job run %s: run is no longer active", lease.RunID)
		}
		return nil
	})
}

func (store *Store) validateJobLease(lease moduleops.JobLease) error {
	if strings.TrimSpace(lease.JobID) == "" || strings.TrimSpace(lease.RunID) == "" ||
		strings.TrimSpace(lease.WorkerID) == "" || lease.Attempt < 1 {
		return fmt.Errorf("valid job lease is required")
	}
	if strings.TrimSpace(lease.Module) != "" && strings.TrimSpace(lease.Module) != store.module {
		return fmt.Errorf("job lease module %q does not match store module %q", lease.Module, store.module)
	}
	return nil
}

func deterministicJitter(jobID string, occurrence time.Time, maximumSeconds int) time.Duration {
	if maximumSeconds <= 0 {
		return 0
	}
	digest := sha256.Sum256([]byte(jobID + "\x00" + occurrence.UTC().Format(time.RFC3339Nano)))
	seconds := binary.BigEndian.Uint64(digest[:8]) % uint64(maximumSeconds+1)
	return time.Duration(seconds) * time.Second
}

func (store *Store) validateOneOffJob(job moduleops.OneOffJob) error {
	if strings.TrimSpace(job.Module) != store.module || strings.TrimSpace(job.TenantID) == "" || strings.TrimSpace(job.OperationID) == "" || strings.TrimSpace(job.IdempotencyKey) == "" || strings.TrimSpace(job.PayloadDigest) == "" {
		return fmt.Errorf("one-off job module, tenant, operation, idempotency key, and payload digest are required")
	}
	if err := validateStableKey("job key", job.JobKey); err != nil {
		return err
	}
	if job.AvailableAt.IsZero() || job.MaxAttempts < 1 || job.MaxAttempts > 100 {
		return fmt.Errorf("one-off job availability and max attempts from 1 to 100 are required")
	}

	return nil
}
