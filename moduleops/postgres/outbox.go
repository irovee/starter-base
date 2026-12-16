package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/scope"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// deterministicUUIDv7 creates a stable UUIDv7 for idempotent terminal-delivery
// evidence. The timestamp supplies UUIDv7 ordering and the scope is hashed
// into the random bits. It is a local port of the identity contract so this
// package does not import the identity owner package.
func deterministicUUIDv7(at time.Time, scopeValue string) (uuid.UUID, error) {
	if strings.TrimSpace(scopeValue) == "" {
		return uuid.Nil, fmt.Errorf("deterministic UUIDv7 scope is required")
	}
	digest := sha256.Sum256([]byte(scopeValue))
	return newDeterministicUUIDv7At(at, bytes.NewReader(digest[:]))
}

func newDeterministicUUIDv7At(at time.Time, entropy io.Reader) (uuid.UUID, error) {
	if entropy == nil {
		return uuid.Nil, fmt.Errorf("entropy reader is required")
	}
	millis := at.UTC().UnixMilli()
	if millis < 0 || uint64(millis) > 0x0000ffffffffffff {
		return uuid.Nil, fmt.Errorf("timestamp is outside UUIDv7 range")
	}
	var id uuid.UUID
	if _, err := io.ReadFull(entropy, id[:]); err != nil {
		return uuid.Nil, fmt.Errorf("read UUIDv7 entropy: %w", err)
	}
	var timestamp [8]byte
	binary.BigEndian.PutUint64(timestamp[:], uint64(millis))
	copy(id[0:6], timestamp[2:8])
	id[6] = (id[6] & 0x0f) | 0x70
	id[8] = (id[8] & 0x3f) | 0x80
	return id, nil
}

type outboxRow struct {
	ID          string
	PayloadJSON []byte
	Attempts    int
}

type outboxInsertRow struct {
	ID           string    `gorm:"column:id;primaryKey"`
	ModuleName   string    `gorm:"column:module_name"`
	TenantID     *string   `gorm:"column:tenant_id"`
	EventType    string    `gorm:"column:event_type"`
	EventVersion int       `gorm:"column:event_version"`
	AggregateID  string    `gorm:"column:aggregate_id"`
	PayloadJSON  string    `gorm:"column:payload_json"`
	MetadataJSON string    `gorm:"column:metadata_json"`
	Status       string    `gorm:"column:status"`
	Attempts     int       `gorm:"column:attempts"`
	AvailableAt  time.Time `gorm:"column:available_at"`
	CreatedAt    time.Time `gorm:"column:created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at"`
}

func (store *Store) AddOutbox(ctx context.Context, record moduleops.OutboxRecord) error {
	envelope := record.Envelope.Normalize(store.now)
	if err := envelope.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(envelope.SourceModule) != store.module {
		return fmt.Errorf("outbox source module %q does not match store module %q", envelope.SourceModule, store.module)
	}
	payload, err := json.Marshal(envelope)
	if err != nil {
		return fmt.Errorf("marshal outbox envelope: %w", err)
	}
	metadataValues := envelope.Metadata
	if metadataValues == nil {
		metadataValues = map[string]any{}
	}
	metadata, err := json.Marshal(metadataValues)
	if err != nil {
		return fmt.Errorf("marshal outbox metadata: %w", err)
	}
	availableAt := record.AvailableAt.UTC()
	if record.AvailableAt.IsZero() {
		availableAt = store.now().UTC()
	}
	now := store.now().UTC()
	id := strings.TrimSpace(record.ID)
	if id == "" {
		id = uuid.Must(uuid.NewV7()).String()
	}
	tenantID := strings.TrimSpace(envelope.TenantID)
	var tenantValue *string
	scopeType, scopeKey := "global", store.module
	if tenantID != "" {
		tenantValue = &tenantID
		scopeType, scopeKey = "tenant", tenantID
	}
	row := outboxInsertRow{
		ID: id, ModuleName: store.module, TenantID: tenantValue,
		EventType: envelope.EventType, EventVersion: envelope.Version, AggregateID: strings.TrimSpace(record.AggregateID),
		PayloadJSON: string(payload), MetadataJSON: string(metadata), Status: "pending", Attempts: 0,
		AvailableAt: availableAt, CreatedAt: now, UpdatedAt: now,
	}
	return store.withTx(ctx, func(txCtx context.Context, tx *gorm.DB) error {
		// Serialize publication admission with owner policy changes. Before the first
		// owner exists, publication is persisted held by the INSERT below.
		if err := store.lockJobCatalog(txCtx); err != nil && !errors.Is(err, moduleops.ErrJobUnavailable) {
			return err
		}

		result := tx.Table("event_outbox").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).Create(&row)
		if result.Error != nil {
			return fmt.Errorf("add outbox event: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return nil
		}
		digest, err := events.Digest(envelope)
		if err != nil {
			return fmt.Errorf("digest outbox envelope: %w", err)
		}
		jobPayload, err := json.Marshal(map[string]string{"outbox_id": id})
		if err != nil {
			return fmt.Errorf("marshal outbox job pointer: %w", err)
		}
		jobID := uuid.Must(uuid.NewV7()).String()
		if err := tx.WithContext(txCtx).Exec(`
			INSERT INTO scheduled_jobs (
				id, module_name, job_key, tenant_id, job_kind, idempotency_key, payload_digest,
				scope_type, scope_key, schedule, timezone, misfire_policy, concurrency_policy,
				payload_json, status, next_run_at, max_attempts, timeout_seconds,
				retry_backoff_seconds, max_backoff_seconds, created_at, updated_at, execution_held, hold_reason
			) VALUES (?, ?, ?, ?::uuid, 'one_off', ?, ?, ?, ?, '', 'UTC', 'run_once', 'allow',
				?::jsonb, 'pending', ?, 8, 60, 1, 60, ?, ?,
 COALESCE((SELECT availability <> 'registered' FROM background_job_catalog WHERE module_name=? AND job_key=?), true),
 COALESCE((SELECT reason_code FROM background_job_catalog WHERE module_name=? AND job_key=?), 'job.unreconciled'))
			ON CONFLICT (module_name, tenant_id, job_key, idempotency_key) WHERE job_kind = 'one_off' DO NOTHING`,
			jobID, store.module, moduleops.OutboxPublishJobKey, row.TenantID, id, digest, scopeType, scopeKey,
			string(jobPayload), availableAt, now, now, store.module, moduleops.OutboxPublishJobKey, store.module, moduleops.OutboxPublishJobKey,
		).Error; err != nil {
			return fmt.Errorf("enqueue outbox publication work: %w", err)
		}
		return nil
	})
}

func (store *Store) ClaimOutboxByID(ctx context.Context, id, workerID string, now time.Time) (moduleops.OutboxLease, error) {
	id, workerID = strings.TrimSpace(id), strings.TrimSpace(workerID)
	if id == "" || workerID == "" || now.IsZero() {
		return moduleops.OutboxLease{}, fmt.Errorf("outbox ID, worker ID, and claim time are required")
	}
	var lease moduleops.OutboxLease
	err := store.withTx(ctx, func(_ context.Context, tx *gorm.DB) error {
		var row outboxRow
		if err := tx.Table("event_outbox").Select("id, payload_json, attempts").
			Where("id = ? AND module_name = ? AND status IN ('pending','failed')", id, store.module).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error; err != nil {
			return fmt.Errorf("load outbox event %s: %w", id, err)
		}
		attempt := row.Attempts + 1
		result := tx.Table("event_outbox").Where("id = ? AND module_name = ?", id, store.module).Updates(map[string]any{
			"status": "publishing", "attempts": attempt, "locked_by": workerID, "locked_at": now.UTC(),
			"lease_until": now.UTC().Add(store.leaseDuration), "updated_at": now.UTC(),
		})
		if result.Error != nil || result.RowsAffected != 1 {
			return fmt.Errorf("claim outbox event %s: %w", id, result.Error)
		}
		var envelope events.Envelope
		if err := json.Unmarshal(row.PayloadJSON, &envelope); err != nil {
			return fmt.Errorf("decode outbox event %s: %w", id, err)
		}
		if err := envelope.Validate(); err != nil {
			return fmt.Errorf("validate outbox event %s: %w", id, err)
		}
		lease = moduleops.OutboxLease{ID: id, WorkerID: workerID, Envelope: envelope, Attempt: attempt}
		return nil
	})
	return lease, err
}

func (store *Store) ClaimOutbox(ctx context.Context, workerID string, now time.Time, limit int) ([]moduleops.OutboxLease, error) {
	workerID = strings.TrimSpace(workerID)
	if workerID == "" {
		return nil, fmt.Errorf("outbox worker ID is required")
	}
	if now.IsZero() {
		return nil, fmt.Errorf("outbox claim time is required")
	}
	if limit < 1 || limit > 100 {
		return nil, fmt.Errorf("outbox claim limit must be from 1 to 100")
	}
	leases := make([]moduleops.OutboxLease, 0, limit)
	err := store.withTx(ctx, func(_ context.Context, tx *gorm.DB) error {
		var rows []outboxRow
		if err := tx.Table("event_outbox").Select("id, payload_json, attempts").
			Where("module_name = ? AND (((status = 'pending' OR status = 'failed') AND available_at <= ?) OR (status = 'publishing' AND lease_until <= ?))", store.module, now.UTC(), now.UTC()).
			Order("available_at ASC, created_at ASC, id ASC").Limit(limit).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Scan(&rows).Error; err != nil {
			return fmt.Errorf("claim outbox rows: %w", err)
		}
		for _, row := range rows {
			attempt := row.Attempts + 1
			result := tx.Table("event_outbox").Where("id = ? AND module_name = ?", row.ID, store.module).Updates(map[string]any{
				"status": "publishing", "attempts": attempt, "locked_by": workerID, "locked_at": now.UTC(),
				"lease_until": now.UTC().Add(store.leaseDuration), "updated_at": now.UTC(),
			})
			if result.Error != nil {
				return fmt.Errorf("lease outbox event %s: %w", row.ID, result.Error)
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("lease outbox event %s: row changed concurrently", row.ID)
			}
			var envelope events.Envelope
			if err := json.Unmarshal(row.PayloadJSON, &envelope); err != nil {
				return fmt.Errorf("decode outbox event %s: %w", row.ID, err)
			}
			if err := envelope.Validate(); err != nil {
				return fmt.Errorf("validate outbox event %s: %w", row.ID, err)
			}
			leases = append(leases, moduleops.OutboxLease{ID: row.ID, WorkerID: workerID, Envelope: envelope, Attempt: attempt})
		}
		return nil
	})
	return leases, err
}

func (store *Store) MarkOutboxPublished(ctx context.Context, lease moduleops.OutboxLease, publishedAt time.Time) error {
	if publishedAt.IsZero() {
		return fmt.Errorf("outbox publish time is required")
	}
	return store.finishOutbox(ctx, lease, "published", publishedAt.UTC(), time.Time{}, "")
}

func (store *Store) MarkOutboxFailed(ctx context.Context, lease moduleops.OutboxLease, failedAt, retryAt time.Time, reason string) error {
	if failedAt.IsZero() {
		return fmt.Errorf("outbox failure time is required")
	}
	if retryAt.IsZero() {
		return fmt.Errorf("outbox retry time is required")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return fmt.Errorf("outbox failure reason is required")
	}
	if retryAt.Before(failedAt) {
		return fmt.Errorf("outbox retry time cannot precede failure time")
	}
	return store.finishOutbox(ctx, lease, "failed", failedAt.UTC(), retryAt.UTC(), reason)
}

func (store *Store) MarkOutboxDeadLettered(ctx context.Context, lease moduleops.OutboxLease, failedAt time.Time, reason string) error {
	if failedAt.IsZero() {
		return fmt.Errorf("outbox terminal failure time is required")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return fmt.Errorf("outbox terminal failure reason is required")
	}
	return store.finishOutbox(ctx, lease, "dead_lettered", failedAt.UTC(), time.Time{}, reason)
}

type terminalFailureRow struct {
	ID                    string    `gorm:"column:id"`
	ModuleName            string    `gorm:"column:module_name"`
	TenantID              string    `gorm:"column:tenant_id"`
	OutboxID              string    `gorm:"column:outbox_id"`
	EventID               string    `gorm:"column:event_id"`
	EventType             string    `gorm:"column:event_type"`
	EventVersion          int       `gorm:"column:event_version"`
	AggregateID           string    `gorm:"column:aggregate_id"`
	Attempt               int       `gorm:"column:attempt"`
	ErrorDigest           string    `gorm:"column:error_digest"`
	FailedAt              time.Time `gorm:"column:failed_at"`
	ReconciliationEventID string    `gorm:"column:reconciliation_event_id"`
	CreatedAt             time.Time `gorm:"column:created_at"`
}

func (terminalFailureRow) TableName() string { return "outbox_terminal_failures" }

func (store *Store) MarkOutboxTerminalFailure(ctx context.Context, lease moduleops.OutboxLease, failedAt time.Time, reason string, handler moduleops.OutboxTerminalFailureHandler) error {
	if handler == nil {
		return fmt.Errorf("outbox terminal failure handler is required")
	}
	reason = strings.TrimSpace(reason)
	if failedAt.IsZero() || reason == "" {
		return fmt.Errorf("outbox terminal failure time and reason are required")
	}
	if err := lease.Envelope.Validate(); err != nil {
		return fmt.Errorf("validate terminal outbox envelope: %w", err)
	}
	tenantID, err := scope.Parse(lease.Envelope.TenantID)
	if err != nil {
		return fmt.Errorf("parse terminal outbox tenant: %w", err)
	}
	errorDigest := moduleops.DigestTerminalError(reason)
	return store.withTx(ctx, func(txCtx context.Context, tx *gorm.DB) error {
		var existing terminalFailureRow
		err := tx.Where("module_name = ? AND outbox_id = ?", store.module, lease.ID).Take(&existing).Error
		if err == nil {
			if existing.TenantID != tenantID.String() || existing.EventID != lease.Envelope.EventID ||
				existing.EventType != lease.Envelope.EventType || existing.EventVersion != lease.Envelope.Version ||
				existing.Attempt != lease.Attempt || existing.ErrorDigest != errorDigest {
				return fmt.Errorf("terminal evidence conflict for outbox event %s: reconciliation required", lease.ID)
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("read terminal evidence: %w", err)
		}
		aggregateID, err := aggregateForLease(tx, store.module, lease.ID)
		if err != nil {
			return err
		}
		if err := store.finishOutbox(txCtx, lease, "dead_lettered", failedAt.UTC(), time.Time{}, reason); err != nil {
			return err
		}
		evidenceUUID, err := deterministicUUIDv7(failedAt.UTC(), store.module+"/"+lease.ID+"/terminal-delivery")
		if err != nil {
			return fmt.Errorf("derive terminal evidence ID: %w", err)
		}
		failure := moduleops.OutboxTerminalFailure{
			EvidenceID: evidenceUUID.String(), OutboxID: lease.ID, EventID: lease.Envelope.EventID,
			EventType: lease.Envelope.EventType, EventVersion: lease.Envelope.Version, AggregateID: aggregateID,
			TenantID: tenantID, Attempt: lease.Attempt, FailedAt: failedAt.UTC(), ErrorDigest: errorDigest,
		}
		record, err := handler.ReconciliationEvent(txCtx, failure)
		if err != nil {
			return fmt.Errorf("build terminal reconciliation event: %w", err)
		}
		if record.Envelope.EventID == lease.Envelope.EventID || record.Envelope.TenantID != tenantID.String() || record.Envelope.SourceModule != store.module {
			return fmt.Errorf("terminal reconciliation event must use trusted tenant/module and a new event ID")
		}
		if strings.TrimSpace(record.ID) != record.Envelope.EventID {
			return fmt.Errorf("terminal reconciliation outbox ID must equal its event ID")
		}
		if err := record.Envelope.Validate(); err != nil {
			return fmt.Errorf("validate terminal reconciliation event: %w", err)
		}
		var reconciliationCollision int64
		if err := tx.Table("event_outbox").Where("id = ?", record.Envelope.EventID).Count(&reconciliationCollision).Error; err != nil {
			return fmt.Errorf("check terminal reconciliation event collision: %w", err)
		}
		if reconciliationCollision != 0 {
			return fmt.Errorf("terminal reconciliation event %s already exists without terminal evidence: reconciliation required", record.Envelope.EventID)
		}
		row := terminalFailureRow{
			ID: failure.EvidenceID, ModuleName: store.module, TenantID: tenantID.String(), OutboxID: lease.ID,
			EventID: failure.EventID, EventType: failure.EventType, EventVersion: failure.EventVersion,
			AggregateID: failure.AggregateID, Attempt: failure.Attempt, ErrorDigest: failure.ErrorDigest,
			FailedAt: failure.FailedAt, ReconciliationEventID: record.Envelope.EventID, CreatedAt: failedAt.UTC(),
		}
		if err := tx.Create(&row).Error; err != nil {
			return fmt.Errorf("persist terminal evidence: %w", err)
		}
		if err := store.AddOutbox(txCtx, record); err != nil {
			return fmt.Errorf("enqueue terminal reconciliation event: %w", err)
		}
		expectedPayload, err := json.Marshal(record.Envelope.Normalize(store.now))
		if err != nil {
			return fmt.Errorf("marshal terminal reconciliation verification payload: %w", err)
		}
		var persisted int64
		if err := tx.Table("event_outbox").Where(
			"id = ? AND module_name = ? AND tenant_id = ? AND event_type = ? AND event_version = ? AND aggregate_id = ? AND payload_json = CAST(? AS jsonb)",
			record.ID, store.module, tenantID.String(), record.Envelope.EventType, record.Envelope.Version, record.AggregateID, string(expectedPayload),
		).Count(&persisted).Error; err != nil {
			return fmt.Errorf("verify terminal reconciliation event: %w", err)
		}
		if persisted != 1 {
			return fmt.Errorf("terminal reconciliation event %s conflicted with another outbox record: reconciliation required", record.ID)
		}
		return nil
	})
}

func aggregateForLease(tx *gorm.DB, module, id string) (string, error) {
	var aggregate string
	result := tx.Table("event_outbox").Select("aggregate_id").Where("id = ? AND module_name = ?", id, module).Take(&aggregate)
	if result.Error != nil {
		return "", fmt.Errorf("read aggregate for terminal outbox event %s: %w", id, result.Error)
	}
	return aggregate, nil
}

func (store *Store) finishOutbox(ctx context.Context, lease moduleops.OutboxLease, status string, occurredAt, retryAt time.Time, reason string) error {
	if strings.TrimSpace(lease.ID) == "" || strings.TrimSpace(lease.WorkerID) == "" || lease.Attempt < 1 {
		return fmt.Errorf("valid outbox lease is required")
	}
	updates := map[string]any{"status": status, "locked_by": "", "locked_at": nil, "lease_until": nil, "updated_at": occurredAt}
	if status == "published" {
		updates["published_at"] = occurredAt
		updates["last_error"] = ""
	} else if status == "failed" {
		updates["available_at"] = retryAt
		updates["last_error"] = truncate(reason, 2048)
	} else {
		updates["last_error"] = truncate(reason, 2048)
	}
	result := store.dbFor(ctx).Table("event_outbox").Where(
		"id = ? AND module_name = ? AND status = 'publishing' AND locked_by = ? AND attempts = ?",
		lease.ID, store.module, lease.WorkerID, lease.Attempt,
	).Updates(updates)
	if result.Error != nil {
		return fmt.Errorf("mark outbox event %s %s: %w", lease.ID, status, result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("mark outbox event %s %s: lease is no longer owned", lease.ID, status)
	}
	return nil
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}
