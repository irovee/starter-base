package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) SchedulePendingOutbox(ctx context.Context, command moduleops.PublishedOutboxReplay) (receipt moduleops.PublishedOutboxReplayReceipt, resultErr error) {
	if err := command.Validate(); err != nil {
		return receipt, err
	}
	if command.ModuleName != store.module {
		return receipt, fmt.Errorf("module ownership mismatch")
	}
	resultErr = store.withTx(ctx, func(txctx context.Context, tx *gorm.DB) error {
		if err := store.lockJobCatalog(txctx); err != nil {
			return err
		}
		if err := store.requireRunnableJob(txctx, moduleops.OutboxPublishJobKey); err != nil {
			return err
		}

		var row struct {
			ID, Status  string
			PayloadJSON []byte
		}
		if err := tx.Table("event_outbox").Select("id, status, payload_json").Where("id=? AND module_name=? AND tenant_id=?", command.OutboxID, store.module, command.TenantID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error; err != nil {
			return err
		}
		if row.Status != "pending" && row.Status != "failed" {
			return fmt.Errorf("pending outbox recovery requires pending or failed state")
		}
		var envelope events.Envelope
		if err := json.Unmarshal(row.PayloadJSON, &envelope); err != nil {
			return err
		}
		digest, err := events.Digest(envelope)
		if err != nil {
			return err
		}
		if digest != strings.ToLower(strings.TrimSpace(command.ExpectedEnvelopeDigest)) {
			return fmt.Errorf("pending outbox recovery envelope digest changed")
		}
		payload, _ := json.Marshal(map[string]string{"outbox_id": command.OutboxID})
		jobID := uuid.Must(uuid.NewV7()).String()
		idempotency := "recovery:" + command.CommandID
		result := tx.Exec(`INSERT INTO scheduled_jobs (id,module_name,job_key,tenant_id,job_kind,idempotency_key,payload_digest,scope_type,scope_key,schedule,timezone,misfire_policy,concurrency_policy,payload_json,status,next_run_at,max_attempts,timeout_seconds,retry_backoff_seconds,max_backoff_seconds,created_at,updated_at) VALUES (?, ?, ?, ?::uuid, 'one_off', ?, ?, 'tenant', ?, '', 'UTC', 'run_once', 'allow', ?::jsonb, 'pending', ?, 8, 60, 1, 60, ?, ?) ON CONFLICT (module_name,tenant_id,job_key,idempotency_key) WHERE job_kind='one_off' DO NOTHING`, jobID, store.module, moduleops.OutboxPublishJobKey, command.TenantID, idempotency, digest, command.TenantID, string(payload), command.OccurredAt.UTC(), command.OccurredAt.UTC(), command.OccurredAt.UTC())
		if result.Error != nil {
			return result.Error
		}
		receipt = moduleops.PublishedOutboxReplayReceipt{CommandID: command.CommandID, OriginalOutboxID: command.OutboxID, ReplayOutboxID: command.OutboxID, CorrelationID: command.CorrelationID, AcceptedAt: command.OccurredAt.UTC()}
		return nil
	})
	return receipt, resultErr
}

func (store *Store) InspectPublishedOutbox(ctx context.Context, tenantID, eventType, correlationID string) ([]moduleops.PublishedOutboxCandidate, error) {
	if strings.TrimSpace(tenantID) == "" || strings.TrimSpace(eventType) == "" {
		return nil, fmt.Errorf("tenant and event type are required")
	}
	var rows []struct {
		ID, Status  string
		PayloadJSON []byte
	}
	query := store.dbFor(ctx).Table("event_outbox").Select("id, status, payload_json").Where("module_name = ? AND tenant_id = ? AND event_type = ?", store.module, tenantID, eventType)
	if strings.TrimSpace(correlationID) != "" {
		query = query.Where("payload_json ->> 'correlation_id' = ?", correlationID)
	}
	if err := query.Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]moduleops.PublishedOutboxCandidate, 0, len(rows))
	for _, row := range rows {
		var envelope events.Envelope
		if err := json.Unmarshal(row.PayloadJSON, &envelope); err != nil {
			return nil, err
		}
		digest, err := events.Digest(envelope)
		if err != nil {
			return nil, err
		}
		resultDigest, _ := envelope.Data["result_digest"].(string)
		result = append(result, moduleops.PublishedOutboxCandidate{OutboxID: row.ID, EventID: envelope.EventID, EventType: envelope.EventType, CorrelationID: envelope.CorrelationID, EnvelopeDigest: digest, ResultDigest: resultDigest, Status: row.Status})
	}
	return result, nil
}

func (store *Store) ReplayPublishedOutbox(ctx context.Context, command moduleops.PublishedOutboxReplay) (receipt moduleops.PublishedOutboxReplayReceipt, resultErr error) {
	if err := command.Validate(); err != nil {
		return receipt, err
	}
	if command.ModuleName != store.module {
		return receipt, fmt.Errorf("module ownership mismatch")
	}
	commandUUID, err := uuid.Parse(command.CommandID)
	if err != nil {
		return receipt, fmt.Errorf("published outbox replay command_id is invalid: %w", err)
	}
	if commandUUID.Version() != 7 {
		return receipt, fmt.Errorf("published outbox replay command_id must be UUIDv7")
	}
	resultErr = store.withTx(ctx, func(txctx context.Context, tx *gorm.DB) error {
		if err := store.lockJobCatalog(txctx); err != nil {
			return err
		}
		if err := store.requireRunnableJob(txctx, moduleops.OutboxPublishJobKey); err != nil {
			return err
		}

		var original struct {
			ID, TenantID, Status string
			PayloadJSON          []byte
		}
		if err := tx.Table("event_outbox").Select("id, tenant_id, status, payload_json").Where("id = ? AND module_name = ? AND tenant_id = ?", command.OutboxID, store.module, command.TenantID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&original).Error; err != nil {
			return err
		}
		if original.Status != "published" {
			return fmt.Errorf("published outbox replay requires a published original")
		}
		var envelope events.Envelope
		if err := json.Unmarshal(original.PayloadJSON, &envelope); err != nil {
			return fmt.Errorf("decode original outbox envelope: %w", err)
		}
		digest, err := events.Digest(envelope)
		if err != nil {
			return err
		}
		if digest != strings.ToLower(strings.TrimSpace(command.ExpectedEnvelopeDigest)) {
			return fmt.Errorf("published outbox replay envelope digest changed")
		}
		replayID := "replay:" + command.CommandID
		var existing int64
		if err := tx.Table("event_outbox").Where("id = ? AND module_name = ? AND tenant_id = ?", replayID, store.module, command.TenantID).Count(&existing).Error; err != nil {
			return err
		}
		if existing == 1 {
			receipt = moduleops.PublishedOutboxReplayReceipt{CommandID: command.CommandID, OriginalOutboxID: command.OutboxID, ReplayOutboxID: replayID, CorrelationID: command.CorrelationID, AcceptedAt: command.OccurredAt.UTC()}
			return nil
		}
		metadata := map[string]any{}
		for key, value := range envelope.Metadata {
			metadata[key] = value
		}
		metadata["replay_of_event_id"], metadata["replay_of_outbox_id"], metadata["original_envelope_digest"] = envelope.EventID, command.OutboxID, digest
		metadata["recovery_actor_id"], metadata["recovery_reason"], metadata["source_evidence_id"] = command.ActorID, command.Reason, command.SourceEvidenceID
		// Redelivery must preserve the producer event identity and occurrence time.
		// Canonical consumers verify those envelope fields against the immutable
		// payload and use them for inbox idempotency. The recovery command has its
		// own identity in the outbox row and replay metadata.
		envelope.Metadata = metadata
		if err := store.AddOutbox(txctx, moduleops.OutboxRecord{ID: replayID, AggregateID: command.OutboxID, Envelope: envelope, AvailableAt: command.OccurredAt.UTC()}); err != nil {
			return err
		}
		auditID := uuid.Must(uuid.NewV7()).String()
		audit := events.Envelope{EventID: auditID, EventType: "base.outbox.published_replay.authorized", Version: 1, OccurredAt: command.OccurredAt.UTC(), TenantID: command.TenantID, ActorUserID: command.ActorID, CorrelationID: command.CorrelationID, CausationID: command.CommandID, Purpose: "operator_recovery", SourceModule: store.module, Data: map[string]any{"original_outbox_id": command.OutboxID, "replay_outbox_id": replayID, "original_envelope_digest": digest, "source_evidence_id": command.SourceEvidenceID}}
		if err := store.AddOutbox(txctx, moduleops.OutboxRecord{ID: "replay-audit:" + auditID, AggregateID: command.OutboxID, Envelope: audit, AvailableAt: command.OccurredAt.UTC()}); err != nil {
			return err
		}
		receipt = moduleops.PublishedOutboxReplayReceipt{CommandID: command.CommandID, OriginalOutboxID: command.OutboxID, ReplayOutboxID: replayID, CorrelationID: command.CorrelationID, AcceptedAt: command.OccurredAt.UTC()}
		return nil
	})
	return receipt, resultErr
}
