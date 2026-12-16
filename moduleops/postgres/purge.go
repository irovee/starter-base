package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/events/modulelifecycle"
	"gorm.io/gorm"
)

func (store *Store) AcceptPurge(ctx context.Context, envelope events.Envelope, request modulelifecycle.PurgeRequest, manifest modulelifecycle.PurgeManifest, now time.Time) (bool, error) {
	if err := manifest.Validate(); err != nil {
		return false, err
	}
	if manifest.Module != store.module || request.ModuleKey != store.module {
		return false, fmt.Errorf("purge module does not match operations store module %q", store.module)
	}
	manifestHash, err := manifest.Hash()
	if err != nil {
		return false, err
	}
	envelopeDigest, err := events.Digest(envelope)
	if err != nil {
		return false, fmt.Errorf("digest purge envelope: %w", err)
	}
	payloadDigest, err := events.PayloadDigest(envelope)
	if err != nil {
		return false, fmt.Errorf("digest purge payload: %w", err)
	}
	accepted := false
	err = store.withTx(ctx, func(_ context.Context, tx *gorm.DB) error {
		if err := validatePurgeManifestSchema(tx, manifest); err != nil {
			return err
		}
		var existing struct {
			EventID, SourceModule, EventType, TenantID, EnvelopeDigest, PayloadDigest string
			EventVersion                                                              int
		}
		err := tx.Table("event_inbox").Where("event_id = ?", envelope.EventID).Take(&existing).Error
		if err == nil {
			if existing.SourceModule != envelope.SourceModule || existing.EventType != envelope.EventType || existing.EventVersion != envelope.Version || existing.TenantID != envelope.TenantID || existing.EnvelopeDigest != envelopeDigest || existing.PayloadDigest != payloadDigest {
				return fmt.Errorf("purge inbox identity conflict for event %q", envelope.EventID)
			}
			return nil
		}
		if err != gorm.ErrRecordNotFound {
			return fmt.Errorf("read purge inbox event: %w", err)
		}
		result := tx.Exec(`
			INSERT INTO event_inbox (event_id, source_module, event_type, event_version, tenant_id, envelope_digest, payload_digest, status, received_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'processing', ?)
			ON CONFLICT (event_id) DO NOTHING`,
			envelope.EventID, envelope.SourceModule, envelope.EventType, envelope.Version, envelope.TenantID, envelopeDigest, payloadDigest, now,
		)
		if result.Error != nil {
			return fmt.Errorf("reserve purge inbox event: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			if err := tx.Table("event_inbox").Where("event_id = ?", envelope.EventID).Take(&existing).Error; err != nil {
				return fmt.Errorf("read concurrently reserved purge inbox event: %w", err)
			}
			if existing.SourceModule != envelope.SourceModule || existing.EventType != envelope.EventType || existing.EventVersion != envelope.Version || existing.TenantID != envelope.TenantID || existing.EnvelopeDigest != envelopeDigest || existing.PayloadDigest != payloadDigest {
				return fmt.Errorf("purge inbox identity conflict for event %q", envelope.EventID)
			}
			return nil
		}
		runID := request.ExecutionID()
		if err := tx.Exec(`
			INSERT INTO module_purge_runs
				(id, event_id, job_id, generation, tenant_id, app_id, module_name, manifest_version, manifest_hash, status, due_at, available_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?, ?)`,
			runID, envelope.EventID, request.JobID, request.ExecutionGeneration(), request.TenantID, request.AppID,
			store.module, manifest.Version, manifestHash, request.DueAt.UTC(), now, now, now,
		).Error; err != nil {
			return fmt.Errorf("create purge run: %w", err)
		}
		for _, step := range manifest.Steps {
			columns, err := json.Marshal(step.AnonymizeColumns)
			if err != nil {
				return fmt.Errorf("encode purge step %q anonymization columns: %w", step.Key, err)
			}
			cursorColumns, err := json.Marshal(step.CursorColumns)
			if err != nil {
				return fmt.Errorf("encode purge step %q cursor columns: %w", step.Key, err)
			}
			if err := tx.Exec(`
				INSERT INTO module_purge_steps
					(run_id, step_key, table_name, scope_type, scope_column, step_order, disposition,
					 retention_class, eligibility_policy, anonymize_columns_json, cursor_columns_json, retention_anchor_column,
					 after_retention_disposition, status, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?::jsonb, ?, ?, 'pending', ?, ?)`,
				runID, step.Key, step.Table, step.Scope, step.ScopeColumn, step.Order, step.Disposition,
				strings.TrimSpace(step.RetentionClass), strings.TrimSpace(step.EligibilityPolicy), string(columns), string(cursorColumns),
				step.RetentionAnchorColumn, step.AfterRetentionDisposition, now, now,
			).Error; err != nil {
				return fmt.Errorf("create purge step %q: %w", step.Key, err)
			}
		}
		accepted = true
		return nil
	})
	return accepted, err
}

func validatePurgeManifestSchema(tx *gorm.DB, manifest modulelifecycle.PurgeManifest) error {
	for _, step := range manifest.Steps {
		var unique struct{ Valid bool }
		if err := tx.Raw(`
			SELECT EXISTS (
				SELECT 1
				FROM pg_index i
				JOIN pg_class t ON t.oid = i.indrelid
				JOIN pg_namespace n ON n.oid = t.relnamespace
				JOIN LATERAL unnest(i.indkey) WITH ORDINALITY AS keys(attnum, ord) ON true
				JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = keys.attnum
				WHERE n.nspname = current_schema() AND t.relname = ? AND i.indisunique
				GROUP BY i.indexrelid
				HAVING string_agg(a.attname, ',' ORDER BY keys.ord) = ? AND bool_and(a.attnotnull)
			) AS valid`, step.Table, strings.Join(step.CursorColumns, ",")).Scan(&unique).Error; err != nil {
			return fmt.Errorf("validate purge cursor for %s: %w", step.Key, err)
		}
		if !unique.Valid {
			return fmt.Errorf("purge step %q cursor columns must exactly match a non-null unique key", step.Key)
		}
		columns := []string{step.ScopeColumn}
		for _, rule := range step.AnonymizeColumns {
			columns = append(columns, rule.Column)
		}
		var count int64
		if err := tx.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name IN ?`, step.Table, columns).Scan(&count).Error; err != nil {
			return fmt.Errorf("validate purge columns for %s: %w", step.Key, err)
		}
		seen := map[string]struct{}{}
		for _, column := range columns {
			seen[column] = struct{}{}
		}
		if count != int64(len(seen)) {
			return fmt.Errorf("purge step %q references missing scope or anonymization columns", step.Key)
		}
	}
	return nil
}

var _ modulelifecycle.DurablePurgeStore = (*Store)(nil)
