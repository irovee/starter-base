package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/events/modulelifecycle"
	"github.com/irovee/starter-base/scope"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var purgeIdentifier = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

type purgeRunRow struct {
	ID, EventID, JobID, TenantID, AppID, ModuleName, ManifestVersion, ManifestHash string
	Status, LockedBy                                                               string
	LeaseVersion                                                                   int64
	Generation                                                                     int
	DueAt, LeaseUntil                                                              time.Time
}

type purgeStepRow struct {
	RunID, StepKey, TableName, ScopeType, ScopeColumn, Disposition                      string
	RetentionClass, EligibilityPolicy, RetentionAnchorColumn, AfterRetentionDisposition string
	PolicyEvidenceRef, PolicyDecision, PolicyDecisionDigest, Status                     string
	EligibilityDecisionDigest, EligibilityBlockedReason                                 string
	StepOrder, Attempts                                                                 int
	CursorColumnsJSON, CursorJSON, UpperCursorJSON                                      []byte
	AnonymizeColumnsJSON                                                                []byte
	EligibilityEvidenceJSON                                                             []byte
	ProcessedRows, AffectedRows, RetainedRows                                           int64
	SnapshotAnchor, RetainUntil                                                         *time.Time
}

type purgeCursorRow struct {
	CursorJSON []byte `gorm:"column:cursor_json"`
}

func (store *Store) ClaimPurges(ctx context.Context, workerID string, now time.Time, limit int) ([]modulelifecycle.PurgeLease, error) {
	workerID = strings.TrimSpace(workerID)
	if workerID == "" || now.IsZero() || limit < 1 || limit > 100 {
		return nil, fmt.Errorf("purge worker ID, claim time, and limit from 1 to 100 are required")
	}
	var leases []modulelifecycle.PurgeLease
	err := store.withTx(ctx, func(_ context.Context, tx *gorm.DB) error {
		var rows []purgeRunRow
		if err := tx.Table("module_purge_runs").Where(
			"module_name = ? AND due_at <= ? AND available_at <= ? AND ((status IN ('pending','retry')) OR (status = 'running' AND lease_until <= ?))",
			store.module, now.UTC(), now.UTC(), now.UTC(),
		).Order("available_at, due_at, id").Limit(limit).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Find(&rows).Error; err != nil {
			return fmt.Errorf("claim purge runs: %w", err)
		}
		for _, row := range rows {
			version := row.LeaseVersion + 1
			until := now.UTC().Add(store.leaseDuration)
			result := tx.Table("module_purge_runs").Where("id = ? AND module_name = ?", row.ID, store.module).Updates(map[string]any{
				"status": "running", "locked_by": workerID, "locked_at": now.UTC(), "lease_until": until,
				"lease_version": version, "claim_count": gorm.Expr("claim_count + 1"), "updated_at": now.UTC(),
			})
			if result.Error != nil || result.RowsAffected != 1 {
				return fmt.Errorf("lease purge run %s: row changed concurrently", row.ID)
			}
			request := modulelifecycle.PurgeRequest{JobID: row.JobID, AttemptID: row.ID, Generation: row.Generation, TenantID: row.TenantID, AppID: row.AppID, ModuleKey: row.ModuleName, DueAt: row.DueAt}
			leases = append(leases, modulelifecycle.PurgeLease{RunID: row.ID, EventID: row.EventID, WorkerID: workerID, LeaseVersion: version, LeaseUntil: until, Request: request, ManifestVersion: row.ManifestVersion, ManifestHash: row.ManifestHash})
		}
		return nil
	})
	return leases, err
}

func (store *Store) ExecutePurgeBatch(ctx context.Context, lease modulelifecycle.PurgeLease, batchSize int, dependencies modulelifecycle.PurgeExecutionDependencies, now time.Time) (outcome modulelifecycle.PurgeBatchOutcome, err error) {
	if err := validatePurgeLease(lease); err != nil {
		return outcome, err
	}
	if batchSize < 1 || batchSize > 10000 || now.IsZero() {
		return outcome, fmt.Errorf("purge batch size and execution time are invalid")
	}
	err = store.withTx(ctx, func(txContext context.Context, tx *gorm.DB) error {
		run, err := store.lockPurgeRun(tx, lease)
		if err != nil {
			return err
		}
		step, err := nextPurgeStep(tx, run.ID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return store.completePurgeTx(txContext, tx, run, lease.Request, now)
		}
		if err != nil {
			return err
		}
		columns, err := decodeStringArray(step.CursorColumnsJSON)
		if err != nil || len(columns) == 0 {
			return fmt.Errorf("decode cursor columns for step %s", step.StepKey)
		}
		if err := validatePurgeIdentifiers(step, columns); err != nil {
			return err
		}
		if len(step.UpperCursorJSON) == 0 {
			upper, err := loadUpperCursor(tx, step, columns, scopeValue(run, step))
			if err != nil {
				return err
			}
			if len(upper) == 0 {
				if err := completeEmptyStep(tx, step, now); err != nil {
					return err
				}
				outcome.StepCompleted = true
				return store.finishRunOrReleaseTx(txContext, tx, run, lease.Request, now, &outcome)
			}
			step.UpperCursorJSON = upper
			updates := map[string]any{"upper_cursor_json": string(upper)}
			if step.RetentionClass != "" {
				anchor, err := loadSnapshotAnchor(tx, step, columns, scopeValue(run, step), upper)
				if err != nil {
					return err
				}
				step.SnapshotAnchor = &anchor
				updates["snapshot_anchor"] = anchor
			}
			if err := tx.Table("module_purge_steps").Where("run_id = ? AND step_key = ?", step.RunID, step.StepKey).Updates(updates).Error; err != nil {
				return fmt.Errorf("persist purge upper cursor: %w", err)
			}
		}
		cursors, err := loadPurgeCursors(tx, step, columns, scopeValue(run, step), batchSize)
		if err != nil {
			return err
		}
		if len(cursors) == 0 {
			if err := completeEmptyStep(tx, step, now); err != nil {
				return err
			}
			outcome.StepCompleted = true
			return store.finishRunOrReleaseTx(txContext, tx, run, lease.Request, now, &outcome)
		}
		processed := int64(len(cursors))
		disposition, err := executeDisposition(txContext, tx, lease, step, columns, cursors, dependencies)
		if err != nil {
			return err
		}
		completed := len(cursors) < batchSize || cursorsEqual(cursors[len(cursors)-1], step.UpperCursorJSON)
		status := "pending"
		if completed {
			status = "completed"
		}
		lastCursor := cursors[len(cursors)-1]
		updates := map[string]any{
			"status": status, "cursor_json": string(lastCursor), "processed_rows": gorm.Expr("processed_rows + ?", processed),
			"affected_rows": gorm.Expr("affected_rows + ?", disposition.affected), "retained_rows": gorm.Expr("retained_rows + ?", disposition.retained),
			"attempts": 0, "last_error": "", "updated_at": now.UTC(),
		}
		if disposition.evidence.Reference != "" {
			updates["policy_evidence_ref"] = disposition.evidence.Reference
			updates["policy_decision"] = disposition.evidence.Decision
			updates["policy_decision_digest"] = disposition.evidence.DecisionDigest
			updates["retain_until"] = disposition.evidence.RetainUntil
		}
		if disposition.eligibility != nil {
			references, _ := json.Marshal(disposition.eligibility.Decision.EvidenceRefs)
			updates["eligibility_evidence_json"] = string(references)
			updates["eligibility_decision_digest"] = disposition.eligibility.DecisionDigest
			updates["eligibility_blocked_reason"] = disposition.eligibility.Decision.BlockedReason
		}
		result := tx.Table("module_purge_steps").Where("run_id = ? AND step_key = ? AND status IN ('pending','running')", step.RunID, step.StepKey).Updates(updates)
		if result.Error != nil || result.RowsAffected != 1 {
			return fmt.Errorf("persist purge step %s progress", step.StepKey)
		}
		outcome.ProcessedRows, outcome.AffectedRows, outcome.StepCompleted = processed, disposition.affected, completed
		return store.finishRunOrReleaseTx(txContext, tx, run, lease.Request, now, &outcome)
	})
	return outcome, err
}

func (store *Store) FailPurgeBatch(ctx context.Context, lease modulelifecycle.PurgeLease, failedAt, retryAt time.Time, maxAttempts int, reason string) error {
	if err := validatePurgeLease(lease); err != nil {
		return err
	}
	if failedAt.IsZero() || retryAt.Before(failedAt) || maxAttempts < 1 || strings.TrimSpace(reason) == "" {
		return fmt.Errorf("purge failure timing, attempts, and reason are required")
	}
	return store.withTx(ctx, func(txContext context.Context, tx *gorm.DB) error {
		run, err := store.lockPurgeRun(tx, lease)
		if err != nil {
			return err
		}
		step, err := nextPurgeStep(tx, run.ID)
		if err != nil {
			return fmt.Errorf("load failed purge step: %w", err)
		}
		attempts := step.Attempts + 1
		if attempts < maxAttempts {
			if err := tx.Table("module_purge_steps").Where("run_id = ? AND step_key = ?", step.RunID, step.StepKey).Updates(map[string]any{"attempts": attempts, "last_error": truncate(reason, 2048), "updated_at": failedAt.UTC()}).Error; err != nil {
				return err
			}
			return tx.Table("module_purge_runs").Where("id = ?", run.ID).Updates(map[string]any{"status": "retry", "attempts": attempts, "available_at": retryAt.UTC(), "locked_by": "", "locked_at": nil, "lease_until": nil, "last_error": truncate(reason, 2048), "updated_at": failedAt.UTC()}).Error
		}
		digest := digestValue(run.ManifestHash, step.StepKey, "purge.batch_failed", attempts)
		failed, err := modulelifecycle.NewPurgeFailed(lease.Request, modulelifecycle.PurgeFailure{ManifestVersion: run.ManifestVersion, ManifestHash: run.ManifestHash, FailedStep: step.StepKey, ErrorCode: "purge.batch_failed", Attempts: attempts, ResultDigest: digest}, failedAt)
		if err != nil {
			return err
		}
		if err := strictPurgeOutbox(tx, store.module, run.ID, failed, failedAt); err != nil {
			return err
		}
		if err := tx.Table("module_purge_steps").Where("run_id = ? AND step_key = ?", step.RunID, step.StepKey).Updates(map[string]any{"status": "failed", "attempts": attempts, "last_error": truncate(reason, 2048), "updated_at": failedAt.UTC()}).Error; err != nil {
			return err
		}
		if err := tx.Table("module_purge_runs").Where("id = ?", run.ID).Updates(map[string]any{"status": "failed", "attempts": attempts, "locked_by": "", "locked_at": nil, "lease_until": nil, "result_digest": digest, "last_error": truncate(reason, 2048), "completed_at": failedAt.UTC(), "updated_at": failedAt.UTC()}).Error; err != nil {
			return err
		}
		return tx.Table("event_inbox").Where("event_id = ? AND status = 'processing'", run.EventID).Updates(map[string]any{"status": "processed", "processed_at": failedAt.UTC(), "error_message": truncate(reason, 2048)}).Error
	})
}

func (store *Store) lockPurgeRun(tx *gorm.DB, lease modulelifecycle.PurgeLease) (purgeRunRow, error) {
	var run purgeRunRow
	err := tx.Table("module_purge_runs").Where("id = ? AND module_name = ? AND status = 'running' AND locked_by = ? AND lease_version = ?", lease.RunID, store.module, lease.WorkerID, lease.LeaseVersion).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&run).Error
	if err != nil {
		return run, fmt.Errorf("purge lease is no longer owned: %w", err)
	}
	return run, nil
}

func nextPurgeStep(tx *gorm.DB, runID string) (purgeStepRow, error) {
	var step purgeStepRow
	err := tx.Table("module_purge_steps").Where("run_id = ? AND status <> 'completed'", runID).Order("step_order").Clauses(clause.Locking{Strength: "UPDATE"}).Take(&step).Error
	return step, err
}

func validatePurgeLease(lease modulelifecycle.PurgeLease) error {
	if strings.TrimSpace(lease.RunID) == "" || strings.TrimSpace(lease.EventID) == "" || strings.TrimSpace(lease.WorkerID) == "" || lease.LeaseVersion < 1 {
		return fmt.Errorf("valid purge lease is required")
	}
	return lease.Request.Validate()
}

func validatePurgeIdentifiers(step purgeStepRow, columns []string) error {
	identifiers := append([]string{step.TableName, step.ScopeColumn}, columns...)
	if step.RetentionClass != "" {
		identifiers = append(identifiers, step.RetentionAnchorColumn)
	}
	for _, value := range identifiers {
		if !purgeIdentifier.MatchString(value) {
			return fmt.Errorf("unsafe purge identifier %q", value)
		}
	}
	return nil
}

func decodeStringArray(raw []byte) ([]string, error) {
	var values []string
	err := json.Unmarshal(raw, &values)
	return values, err
}

func cursorExpressions(columns []string) []string {
	values := make([]string, len(columns))
	for i, column := range columns {
		values[i] = fmt.Sprintf("%s::text", column)
	}
	return values
}

func cursorOrder(columns []string, descending bool) string {
	values := cursorExpressions(columns)
	if descending {
		for index := range values {
			values[index] += " DESC"
		}
	}
	return strings.Join(values, ",")
}

func cursorValues(raw []byte) ([]string, error) { return decodeStringArray(raw) }

func tuplePredicate(columns []string, operator string, raw []byte) (string, []any, error) {
	values, err := cursorValues(raw)
	if err != nil || len(values) != len(columns) {
		return "", nil, fmt.Errorf("invalid persisted purge cursor")
	}
	placeholders := make([]string, len(values))
	args := make([]any, len(values))
	for i, value := range values {
		placeholders[i], args[i] = "?", value
	}
	return fmt.Sprintf("ROW(%s) %s ROW(%s)", strings.Join(cursorExpressions(columns), ","), operator, strings.Join(placeholders, ",")), args, nil
}

func loadUpperCursor(tx *gorm.DB, step purgeStepRow, columns []string, scope string) ([]byte, error) {
	query := fmt.Sprintf("SELECT jsonb_build_array(%s) AS cursor_json FROM %s WHERE %s = ? ORDER BY %s LIMIT 1 FOR UPDATE", strings.Join(cursorExpressions(columns), ","), step.TableName, step.ScopeColumn, cursorOrder(columns, true))
	var row purgeCursorRow
	err := tx.Raw(query, scope).Scan(&row).Error
	return row.CursorJSON, err
}

func loadSnapshotAnchor(tx *gorm.DB, step purgeStepRow, columns []string, scope string, upper []byte) (time.Time, error) {
	predicate, args, err := tuplePredicate(columns, "<=", upper)
	if err != nil {
		return time.Time{}, err
	}
	query := fmt.Sprintf("SELECT MAX(%s) FROM %s WHERE %s = ? AND %s", step.RetentionAnchorColumn, step.TableName, step.ScopeColumn, predicate)
	var anchor *time.Time
	if err := tx.Raw(query, append([]any{scope}, args...)...).Scan(&anchor).Error; err != nil {
		return time.Time{}, fmt.Errorf("load retention snapshot anchor: %w", err)
	}
	if anchor == nil || anchor.IsZero() {
		return time.Time{}, fmt.Errorf("retention snapshot anchor is required for step %s", step.StepKey)
	}
	return anchor.UTC(), nil
}

func loadPurgeCursors(tx *gorm.DB, step purgeStepRow, columns []string, scope string, limit int) ([][]byte, error) {
	where, args := []string{step.ScopeColumn + " = ?"}, []any{scope}
	if len(step.CursorJSON) > 0 {
		predicate, values, err := tuplePredicate(columns, ">", step.CursorJSON)
		if err != nil {
			return nil, err
		}
		where, args = append(where, predicate), append(args, values...)
	}
	predicate, values, err := tuplePredicate(columns, "<=", step.UpperCursorJSON)
	if err != nil {
		return nil, err
	}
	where, args = append(where, predicate), append(args, values...)
	query := fmt.Sprintf("SELECT jsonb_build_array(%s) AS cursor_json FROM %s WHERE %s ORDER BY %s LIMIT ? FOR UPDATE", strings.Join(cursorExpressions(columns), ","), step.TableName, strings.Join(where, " AND "), strings.Join(cursorExpressions(columns), ","))
	args = append(args, limit)
	var rows []purgeCursorRow
	if err := tx.Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make([][]byte, len(rows))
	for i := range rows {
		result[i] = rows[i].CursorJSON
	}
	return result, nil
}

type dispositionResult struct {
	affected    int64
	retained    int64
	evidence    modulelifecycle.RetentionEvidence
	eligibility *modulelifecycle.PurgeEligibilityEvaluation
}

func executeDisposition(ctx context.Context, tx *gorm.DB, lease modulelifecycle.PurgeLease, step purgeStepRow, columns []string, cursors [][]byte, dependencies modulelifecycle.PurgeExecutionDependencies) (dispositionResult, error) {
	var eligibility *modulelifecycle.PurgeEligibilityEvaluation
	if step.EligibilityPolicy != "" {
		tenantID, err := scope.Parse(lease.Request.TenantID)
		if err != nil {
			return dispositionResult{}, fmt.Errorf("parse trusted purge tenant: %w", err)
		}
		if dependencies.Eligibility == nil {
			return dispositionResult{}, fmt.Errorf("purge eligibility policy %q has no registered evaluator", step.EligibilityPolicy)
		}
		evaluation, err := dependencies.Eligibility.Evaluate(ctx, step.EligibilityPolicy, modulelifecycle.PurgeEligibilityContext{
			TenantID: tenantID, AppID: lease.Request.AppID, ModuleKey: lease.Request.ModuleKey, ResourceKey: step.StepKey,
			ManifestVersion: lease.ManifestVersion, ManifestHash: lease.ManifestHash, Cutoff: lease.Request.DueAt,
		})
		if err != nil {
			return dispositionResult{}, err
		}
		eligibility = &evaluation
		if !evaluation.Decision.Eligible {
			if evaluation.Decision.RetainWithEvidence {
				return dispositionResult{retained: int64(len(cursors)), eligibility: eligibility}, nil
			}
			return dispositionResult{}, fmt.Errorf("purge eligibility blocked by %s: %s", step.EligibilityPolicy, evaluation.Decision.BlockedReason)
		}
	}
	match, args, err := cursorMatch(columns, cursors)
	if err != nil {
		return dispositionResult{}, err
	}
	scope := lease.Request.TenantID
	if step.ScopeType == string(modulelifecycle.PurgeAppScope) {
		scope = lease.Request.AppID
	}
	args = append([]any{scope}, args...)
	where := fmt.Sprintf("%s = ? AND (%s)", step.ScopeColumn, match)
	disposition := modulelifecycle.PurgeDisposition(step.Disposition)
	var evidence modulelifecycle.RetentionEvidence
	if step.RetentionClass != "" {
		if dependencies.Retention == nil || step.SnapshotAnchor == nil {
			return dispositionResult{}, fmt.Errorf("retention evidence provider and snapshot anchor are required")
		}
		evidence, err = dependencies.Retention.ResolveRetentionEvidence(ctx, modulelifecycle.RetentionEvidenceRequest{
			Request: lease.Request, ManifestVersion: lease.ManifestVersion, ManifestHash: lease.ManifestHash, SnapshotAnchor: *step.SnapshotAnchor,
			Step: modulelifecycle.PurgeStep{Key: step.StepKey, Table: step.TableName, Scope: modulelifecycle.PurgeScope(step.ScopeType), ScopeColumn: step.ScopeColumn, CursorColumns: columns, Order: step.StepOrder, Disposition: disposition, RetentionClass: step.RetentionClass, EligibilityPolicy: step.EligibilityPolicy, RetentionAnchorColumn: step.RetentionAnchorColumn, AfterRetentionDisposition: modulelifecycle.PurgeDisposition(step.AfterRetentionDisposition)},
		})
		if evidence.Reference == "" || evidence.DecisionDigest == "" || (evidence.Decision != "retain" && evidence.Decision != "dispose") || (evidence.Disposition != "delete" && evidence.Disposition != "anonymize") {
			return dispositionResult{}, fmt.Errorf("valid Audit retention decision evidence is required")
		}
		if err != nil {
			return dispositionResult{}, err
		}
		if evidence.Decision == "retain" {
			return dispositionResult{retained: int64(len(cursors)), evidence: evidence, eligibility: eligibility}, nil
		}
		if disposition == modulelifecycle.PurgeRetainIndefinitely {
			return dispositionResult{}, fmt.Errorf("indefinite retention cannot be disposed")
		}
		if string(step.AfterRetentionDisposition) != evidence.Disposition {
			return dispositionResult{}, fmt.Errorf("Audit disposition %q does not match manifest disposition %q", evidence.Disposition, step.AfterRetentionDisposition)
		}
		disposition = modulelifecycle.PurgeDisposition(step.AfterRetentionDisposition)
	}
	switch disposition {
	case modulelifecycle.PurgeDelete:
		result := tx.Exec(fmt.Sprintf("DELETE FROM %s WHERE %s", step.TableName, where), args...)
		return dispositionResult{affected: result.RowsAffected, evidence: evidence, eligibility: eligibility}, result.Error
	case modulelifecycle.PurgeAnonymize:
		var rules []modulelifecycle.AnonymizeColumn
		if err := json.Unmarshal(step.AnonymizeColumnsJSON, &rules); err != nil {
			return dispositionResult{}, err
		}
		sets, setArgs := make([]string, 0, len(rules)), make([]any, 0, len(rules))
		for _, rule := range rules {
			if !purgeIdentifier.MatchString(rule.Column) {
				return dispositionResult{}, fmt.Errorf("unsafe anonymize column")
			}
			if rule.SetNull {
				sets = append(sets, rule.Column+" = NULL")
			} else {
				sets, setArgs = append(sets, rule.Column+" = ?"), append(setArgs, rule.Replacement)
			}
		}
		result := tx.Exec(fmt.Sprintf("UPDATE %s SET %s WHERE %s", step.TableName, strings.Join(sets, ", "), where), append(setArgs, args...)...)
		if result.Error != nil {
			return dispositionResult{}, result.Error
		}
		return dispositionResult{affected: result.RowsAffected, evidence: evidence, eligibility: eligibility}, nil
	case modulelifecycle.PurgeRetainWithEvidence:
		return dispositionResult{}, fmt.Errorf("retain_with_evidence requires a retain or after-retention disposition decision")
	case modulelifecycle.PurgeRetainIndefinitely:
		return dispositionResult{}, fmt.Errorf("retain_indefinitely requires a retain decision")
	default:
		return dispositionResult{}, fmt.Errorf("unsupported purge disposition %q", disposition)
	}
}

func cursorMatch(columns []string, cursors [][]byte) (string, []any, error) {
	groups, args := make([]string, 0, len(cursors)), []any{}
	for _, raw := range cursors {
		values, err := cursorValues(raw)
		if err != nil || len(values) != len(columns) {
			return "", nil, fmt.Errorf("invalid batch cursor")
		}
		parts := make([]string, len(columns))
		for i, column := range columns {
			parts[i] = column + "::text = ?"
			args = append(args, values[i])
		}
		groups = append(groups, "("+strings.Join(parts, " AND ")+")")
	}
	return strings.Join(groups, " OR "), args, nil
}

func cursorsEqual(left, right []byte) bool {
	leftValues, leftErr := cursorValues(left)
	rightValues, rightErr := cursorValues(right)
	return leftErr == nil && rightErr == nil && slices.Equal(leftValues, rightValues)
}

func scopeValue(run purgeRunRow, step purgeStepRow) string {
	if step.ScopeType == string(modulelifecycle.PurgeAppScope) {
		return run.AppID
	}
	return run.TenantID
}

func completeEmptyStep(tx *gorm.DB, step purgeStepRow, now time.Time) error {
	return tx.Table("module_purge_steps").Where("run_id = ? AND step_key = ?", step.RunID, step.StepKey).Updates(map[string]any{"status": "completed", "attempts": 0, "last_error": "", "updated_at": now.UTC()}).Error
}

func (store *Store) finishRunOrReleaseTx(ctx context.Context, tx *gorm.DB, run purgeRunRow, request modulelifecycle.PurgeRequest, now time.Time, outcome *modulelifecycle.PurgeBatchOutcome) error {
	var remaining int64
	if err := tx.Table("module_purge_steps").Where("run_id = ? AND status <> 'completed'", run.ID).Count(&remaining).Error; err != nil {
		return err
	}
	if remaining > 0 {
		return tx.Table("module_purge_runs").Where("id = ?", run.ID).Updates(map[string]any{"status": "pending", "attempts": 0, "available_at": now.UTC(), "locked_by": "", "locked_at": nil, "lease_until": nil, "last_error": "", "updated_at": now.UTC()}).Error
	}
	if err := store.completePurgeTx(ctx, tx, run, request, now); err != nil {
		return err
	}
	outcome.RunCompleted = true
	return nil
}

func (store *Store) completePurgeTx(ctx context.Context, tx *gorm.DB, run purgeRunRow, request modulelifecycle.PurgeRequest, now time.Time) error {
	var steps []purgeStepRow
	if err := tx.Table("module_purge_steps").Where("run_id = ?", run.ID).Order("step_order").Find(&steps).Error; err != nil {
		return err
	}
	result := modulelifecycle.PurgeResult{ManifestVersion: run.ManifestVersion, ManifestHash: run.ManifestHash}
	for _, step := range steps {
		effectiveDisposition := step.Disposition
		if step.PolicyDecision == "dispose" {
			effectiveDisposition = step.AfterRetentionDisposition
		}
		if effectiveDisposition == string(modulelifecycle.PurgeDelete) {
			result.DeletedRows += step.AffectedRows
		}
		if effectiveDisposition == string(modulelifecycle.PurgeAnonymize) {
			result.AnonymizedRows += step.AffectedRows
		}
		result.RetainedRows += step.RetainedRows
		if step.PolicyEvidenceRef != "" {
			result.RetentionEvidenceRefs = append(result.RetentionEvidenceRefs, step.PolicyEvidenceRef)
		}
		var eligibilityRefs []string
		if len(step.EligibilityEvidenceJSON) != 0 {
			if err := json.Unmarshal(step.EligibilityEvidenceJSON, &eligibilityRefs); err != nil {
				return fmt.Errorf("decode purge eligibility evidence for %s: %w", step.StepKey, err)
			}
			result.RetentionEvidenceRefs = append(result.RetentionEvidenceRefs, eligibilityRefs...)
		}
	}
	result.ResultDigest = digestValue(run.ManifestHash, steps)
	completed, err := modulelifecycle.NewPurgeCompletedWithResult(request, result, now)
	if err != nil {
		return err
	}
	if err := strictPurgeOutbox(tx, store.module, run.ID, completed, now); err != nil {
		return err
	}
	evidence, _ := json.Marshal(result.RetentionEvidenceRefs)
	update := tx.Table("module_purge_runs").Where("id = ? AND status = 'running'", run.ID).Updates(map[string]any{"status": "completed", "deleted_rows": result.DeletedRows, "anonymized_rows": result.AnonymizedRows, "retained_rows": result.RetainedRows, "retention_evidence_json": string(evidence), "result_digest": result.ResultDigest, "locked_by": "", "locked_at": nil, "lease_until": nil, "completed_at": now.UTC(), "updated_at": now.UTC(), "last_error": ""})
	if update.Error != nil || update.RowsAffected != 1 {
		return fmt.Errorf("complete purge run: lease changed")
	}
	return tx.Table("event_inbox").Where("event_id = ? AND status = 'processing'", run.EventID).Updates(map[string]any{"status": "processed", "processed_at": now.UTC(), "error_message": ""}).Error
}

func strictPurgeOutbox(tx *gorm.DB, module, aggregateID string, envelope events.Envelope, now time.Time) error {
	raw, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	metadata, err := json.Marshal(envelope.Metadata)
	if err != nil {
		return err
	}
	if envelope.Metadata == nil {
		metadata = []byte("{}")
	}
	result := tx.Exec(`
		INSERT INTO event_outbox
			(id, module_name, tenant_id, event_type, event_version, aggregate_id, payload_json,
			 metadata_json, status, attempts, available_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?::jsonb, ?::jsonb, 'pending', 0, ?, ?, ?)`,
		envelope.EventID, module, envelope.TenantID, envelope.EventType, envelope.Version, aggregateID,
		string(raw), string(metadata), now.UTC(), now.UTC(), now.UTC(),
	)
	if result.Error != nil || result.RowsAffected != 1 {
		return fmt.Errorf("create terminal purge outbox event: %w", result.Error)
	}
	return nil
}

func digestValue(values ...any) string {
	raw, _ := json.Marshal(values)
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

var _ modulelifecycle.PurgeExecutionStore = (*Store)(nil)
