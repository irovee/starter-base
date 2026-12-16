package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm/clause"
)

// FenceLease locks scheduler ownership for a bounded aggregate transaction.
// JSONB equality binds semantic payload identity without depending on storage
// whitespace. The module must also bind that payload to its business command.
func (store *Store) FenceLease(ctx context.Context, lease moduleops.JobLease) error {
	if err := store.validateJobLease(lease); err != nil {
		return err
	}
	if lease.Module != store.module || lease.JobKey == "" || !json.Valid(lease.Payload) {
		return fmt.Errorf("complete job lease identity and JSON payload required")
	}
	tx, ok := repository.GORMTxFromContext(ctx)
	if !ok {
		return fmt.Errorf("job lease fence requires a repository transaction")
	}
	// The catalog owner always precedes scheduled job locks. This lets a
	// fenced business transaction append outbox evidence without lock inversion.
	if err := store.lockJobCatalog(ctx); err != nil {
		return err
	}
	tx = tx.WithContext(ctx)
	var job scheduledJobRow
	if err := tx.Table("scheduled_jobs").Where(`id = ?::uuid AND module_name = ?
		AND COALESCE(tenant_id::text, '') = ? AND job_key = ?
		AND payload_json = ?::jsonb AND status = 'running'
		AND locked_by = ? AND attempts = ?`, lease.JobID, lease.Module,
		lease.TenantID, lease.JobKey, string(lease.Payload), lease.WorkerID, lease.Attempt).
		Clauses(clause.Locking{Strength: "UPDATE"}).Take(&job).Error; err != nil {
		return fmt.Errorf("fence scheduled job: %w", err)
	}
	var run struct{ ID string }
	if err := tx.Table("job_runs").Select("id").Where(`id = ?::uuid AND job_id = ?::uuid
		AND worker_id = ? AND attempt = ? AND status = 'running'`,
		lease.RunID, lease.JobID, lease.WorkerID, lease.Attempt).
		Clauses(clause.Locking{Strength: "UPDATE"}).Take(&run).Error; err != nil {
		return fmt.Errorf("fence job run: %w", err)
	}
	// Evaluate the database clock after BOTH locks. Transaction-start time and
	// a client timestamp captured before waiting could accept an expired lease.
	var active bool
	if err := tx.Raw("SELECT lease_until > clock_timestamp() FROM scheduled_jobs WHERE id = ?::uuid", lease.JobID).Scan(&active).Error; err != nil {
		return fmt.Errorf("check fenced lease expiry: %w", err)
	}
	if !active {
		return fmt.Errorf("job lease has expired")
	}
	return nil
}

var _ moduleops.JobLeaseFencer = (*Store)(nil)
