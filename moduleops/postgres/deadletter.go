package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/scope"
	"gorm.io/gorm"
)

func (s *Store) RecordDeadLetter(ctx context.Context, r moduleops.DeadLetterRecord) error {
	if r.ID == "" || r.ModuleName != s.module || r.ConsumerGroup == "" || r.QueueFamily == "" || r.Attempts < 1 || r.EnvelopeDigest == "" || r.PayloadDigest == "" || r.ErrorDigest == "" || r.ReconciliationEventID == "" || r.FailedAt.IsZero() {
		return fmt.Errorf("invalid dead-letter record")
	}
	raw, err := json.Marshal(r.Envelope)
	if err != nil {
		return err
	}
	return s.dbFor(ctx).Exec(`INSERT INTO event_dead_letters (id,module_name,consumer_group,queue_family,tenant_id,envelope_json,envelope_digest,payload_digest,attempts,error_digest,failed_at,reconciliation_event_id) VALUES (?,?,?,?,?,?::jsonb,?,?,?,?,?,?) ON CONFLICT (id) DO NOTHING`, r.ID, r.ModuleName, r.ConsumerGroup, r.QueueFamily, r.TenantID, string(raw), r.EnvelopeDigest, r.PayloadDigest, r.Attempts, r.ErrorDigest, r.FailedAt.UTC(), r.ReconciliationEventID).Error
}

func (s *Store) RecordDeadLetterTransition(ctx context.Context, r moduleops.DeadLetterRecord, audit moduleops.DeadLetterRedriveAuditWriter) error {
	if r.ID == "" || r.ModuleName != s.module || r.ConsumerGroup == "" || r.QueueFamily == "" || r.TenantID == "" || r.Attempts < 1 || !moduleops.ValidSHA256Digest(r.EnvelopeDigest) || !moduleops.ValidSHA256Digest(r.PayloadDigest) || !moduleops.ValidSHA256Digest(r.ErrorDigest) || r.FailedAt.IsZero() || audit == nil {
		return fmt.Errorf("invalid atomic dead-letter transition")
	}
	if err := r.Envelope.Validate(); err != nil || r.Envelope.TenantID != r.TenantID {
		return fmt.Errorf("invalid atomic dead-letter envelope")
	}
	raw, err := json.Marshal(r.Envelope)
	if err != nil {
		return err
	}
	trustedTenant, err := scope.Parse(r.TenantID)
	if err != nil {
		return err
	}
	return s.withTx(ctx, func(txctx context.Context, tx *gorm.DB) error {
		var existing struct {
			ID, ModuleName, ConsumerGroup, QueueFamily, TenantID              string
			EnvelopeDigest, PayloadDigest, ErrorDigest, ReconciliationEventID string
			Attempts                                                          int
			FailedAt                                                          time.Time
		}
		read := tx.Table("event_dead_letters").Where("id = ?", r.ID).Take(&existing)
		if read.Error == nil {
			if existing.ModuleName != r.ModuleName || existing.ConsumerGroup != r.ConsumerGroup || existing.QueueFamily != r.QueueFamily || existing.TenantID != r.TenantID || existing.EnvelopeDigest != r.EnvelopeDigest || existing.PayloadDigest != r.PayloadDigest || existing.Attempts != r.Attempts || existing.ErrorDigest != r.ErrorDigest || !existing.FailedAt.Equal(r.FailedAt) || existing.ReconciliationEventID == "" {
				return fmt.Errorf("%w: deterministic dead-letter transition changed", moduleops.ErrRecoveryConflict)
			}
			return nil
		}
		if !errors.Is(read.Error, gorm.ErrRecordNotFound) {
			return read.Error
		}
		reconciliationID, err := audit.RecordDeadLetterRedriveAudit(txctx, moduleops.DeadLetterRedriveAuditEvidence{
			DeadLetterID: r.ID, ModuleName: r.ModuleName, ConsumerGroup: r.ConsumerGroup, QueueFamily: r.QueueFamily,
			EnvelopeDigest: r.EnvelopeDigest, PayloadDigest: r.PayloadDigest, ErrorDigest: r.ErrorDigest,
			Attempts: r.Attempts, TenantID: trustedTenant, EventID: r.Envelope.EventID,
			CorrelationID: r.Envelope.CorrelationID, FailedAt: r.FailedAt,
		})
		if err != nil {
			return fmt.Errorf("record dead-letter reconciliation Audit evidence: %w", err)
		}
		if strings.TrimSpace(reconciliationID) == "" || reconciliationID == r.Envelope.EventID {
			return fmt.Errorf("dead-letter reconciliation Audit writer returned an invalid event ID")
		}
		result := tx.Exec(`INSERT INTO event_dead_letters (id,module_name,consumer_group,queue_family,tenant_id,envelope_json,envelope_digest,payload_digest,attempts,error_digest,failed_at,reconciliation_event_id) VALUES (?,?,?,?,?,?::jsonb,?,?,?,?,?,?)`, r.ID, r.ModuleName, r.ConsumerGroup, r.QueueFamily, r.TenantID, string(raw), r.EnvelopeDigest, r.PayloadDigest, r.Attempts, r.ErrorDigest, r.FailedAt.UTC(), reconciliationID)
		if result.Error != nil {
			return fmt.Errorf("persist atomic dead-letter transition: %w", result.Error)
		}
		return nil
	})
}

func (s *Store) InspectDeadLetters(ctx context.Context, q moduleops.DeadLetterQuery) ([]moduleops.DeadLetterRecord, error) {
	if q.ModuleName != s.module || q.TenantID == "" {
		return nil, fmt.Errorf("trusted module and tenant are required")
	}
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 100
	}
	type row struct {
		ID, ModuleName, ConsumerGroup, QueueFamily, TenantID string
		EnvelopeJSON                                         []byte
		EnvelopeDigest, PayloadDigest                        string
		Attempts                                             int
		ErrorDigest, ReconciliationEventID                   string
		FailedAt, CreatedAt                                  time.Time
	}
	db := s.dbFor(ctx).Table("event_dead_letters").Where("module_name = ? AND tenant_id = ?", q.ModuleName, q.TenantID)
	if q.ID != "" {
		db = db.Where("id = ?", q.ID)
	}
	if q.ConsumerGroup != "" {
		db = db.Where("consumer_group = ?", q.ConsumerGroup)
	}
	if q.QueueFamily != "" {
		db = db.Where("queue_family = ?", q.QueueFamily)
	}
	var rows []row
	if err := db.Order("failed_at ASC, id ASC").Limit(q.Limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]moduleops.DeadLetterRecord, 0, len(rows))
	for _, x := range rows {
		var e events.Envelope
		if err := json.Unmarshal(x.EnvelopeJSON, &e); err != nil {
			return nil, err
		}
		out = append(out, moduleops.DeadLetterRecord{ID: x.ID, ModuleName: x.ModuleName, ConsumerGroup: x.ConsumerGroup, QueueFamily: x.QueueFamily, TenantID: x.TenantID, Envelope: e, EnvelopeDigest: x.EnvelopeDigest, PayloadDigest: x.PayloadDigest, Attempts: x.Attempts, ErrorDigest: x.ErrorDigest, ReconciliationEventID: x.ReconciliationEventID, FailedAt: x.FailedAt, CreatedAt: x.CreatedAt})
	}
	return out, nil
}

func (s *Store) ReplayDeadLetter(ctx context.Context, cmd moduleops.DeadLetterReplay, enqueue events.Handler) error {
	if err := moduleops.ValidateDeadLetterReplay(cmd); err != nil {
		return err
	}
	if cmd.ModuleName != s.module {
		return fmt.Errorf("module ownership mismatch")
	}
	if enqueue == nil {
		return fmt.Errorf("transactional replay handler is required")
	}
	commandDigest, err := cmd.CommandDigest()
	if err != nil {
		return err
	}
	_, err = s.replayDeadLetter(ctx, cmd, "", "", "", commandDigest, enqueue, nil, time.Now().UTC())
	return err
}

func (s *Store) ReplayDeadLetterGoverned(ctx context.Context, cmd moduleops.GovernedDeadLetterReplay, enqueue events.Handler, audit moduleops.RecoveryAuditWriter) (moduleops.DeadLetterReplayReceipt, error) {
	if err := moduleops.ValidateGovernedDeadLetterReplay(cmd); err != nil {
		return moduleops.DeadLetterReplayReceipt{}, err
	}
	if audit == nil {
		return moduleops.DeadLetterReplayReceipt{}, fmt.Errorf("transactional recovery Audit writer is required")
	}
	commandDigest, err := cmd.CommandDigest()
	if err != nil {
		return moduleops.DeadLetterReplayReceipt{}, err
	}
	return s.replayDeadLetter(ctx, cmd.DeadLetterReplay, cmd.ExpectedPayloadDigest, cmd.ExpectedConsumerGroup, cmd.ExpectedQueueFamily, commandDigest, enqueue, func(txctx context.Context, tenantID scope.ID) error {
		return audit.RecordRecoveryAudit(txctx, moduleops.RecoveryAuditEvidence{
			ActionID: cmd.CommandID, Action: "dead_letter.replay", ModuleName: cmd.ModuleName,
			DeadLetterID: cmd.ID, ConsumerGroup: cmd.ExpectedConsumerGroup, QueueFamily: cmd.ExpectedQueueFamily,
			ActorID: cmd.ActorID, ActorType: cmd.ActorType, Reason: cmd.Reason, SourceEvidenceID: cmd.SourceEvidenceID,
			CorrelationID: cmd.CorrelationID, EnvelopeDigest: cmd.ExpectedEnvelopeDigest,
			PayloadDigest: cmd.ExpectedPayloadDigest, TenantID: tenantID, OccurredAt: cmd.OccurredAt.UTC(),
		})
	}, cmd.OccurredAt.UTC())
}

func (s *Store) replayDeadLetter(ctx context.Context, cmd moduleops.DeadLetterReplay, expectedPayload, expectedGroup, expectedFamily, commandDigest string, enqueue events.Handler, audit func(context.Context, scope.ID) error, occurredAt time.Time) (receipt moduleops.DeadLetterReplayReceipt, resultErr error) {
	if cmd.ModuleName != s.module {
		return receipt, fmt.Errorf("module ownership mismatch")
	}
	if enqueue == nil {
		return receipt, fmt.Errorf("transactional replay handler is required")
	}
	trustedTenant, err := scope.Parse(cmd.TenantID)
	if err != nil {
		return receipt, fmt.Errorf("trusted tenant is invalid: %w", err)
	}
	resultErr = s.withTx(ctx, func(txctx context.Context, tx *gorm.DB) error {
		var row struct {
			EnvelopeJSON                                                                                    []byte
			EnvelopeDigest, PayloadDigest, ConsumerGroup, QueueFamily, ReplayCommandID, ReplayCommandDigest string
			ReplayActorID, ReplayReason, ReplayCorrelationID                                                string
			ReplayedAt                                                                                      *time.Time
		}
		err := tx.Raw(`SELECT envelope_json,envelope_digest,payload_digest,consumer_group,queue_family,replay_command_id,replay_command_digest,replay_actor_id,replay_reason,replay_correlation_id,replayed_at FROM event_dead_letters WHERE id=? AND module_name=? AND tenant_id=? FOR UPDATE`, cmd.ID, cmd.ModuleName, cmd.TenantID).Scan(&row).Error
		if err != nil {
			return err
		}
		if row.EnvelopeDigest == "" {
			return moduleops.ErrRecoveryNotFound
		}
		if row.EnvelopeDigest != cmd.ExpectedEnvelopeDigest {
			return fmt.Errorf("%w: dead-letter envelope digest changed", moduleops.ErrRecoveryConflict)
		}
		if expectedPayload != "" && row.PayloadDigest != expectedPayload {
			return fmt.Errorf("%w: dead-letter payload digest changed", moduleops.ErrRecoveryConflict)
		}
		if expectedGroup != "" && row.ConsumerGroup != expectedGroup {
			return fmt.Errorf("%w: dead-letter consumer group changed", moduleops.ErrRecoveryConflict)
		}
		if expectedFamily != "" && row.QueueFamily != expectedFamily {
			return fmt.Errorf("%w: dead-letter queue family changed", moduleops.ErrRecoveryConflict)
		}
		if row.ReplayCommandID != "" {
			if row.ReplayCommandID == cmd.CommandID && row.ReplayCommandDigest == commandDigest && row.ReplayedAt != nil {
				receipt = moduleops.DeadLetterReplayReceipt{CommandID: row.ReplayCommandID, DeadLetterID: cmd.ID, CorrelationID: row.ReplayCorrelationID, AcceptedAt: row.ReplayedAt.UTC()}
				return nil
			}
			return fmt.Errorf("%w: dead-letter replay command digest changed", moduleops.ErrRecoveryConflict)
		}
		var e events.Envelope
		if err := json.Unmarshal(row.EnvelopeJSON, &e); err != nil {
			return err
		}
		if err := e.Validate(); err != nil {
			return fmt.Errorf("%w: stored envelope is invalid", moduleops.ErrRecoveryConflict)
		}
		actualEnvelope, err := events.Digest(e)
		if err != nil || actualEnvelope != row.EnvelopeDigest {
			return fmt.Errorf("%w: stored envelope digest mismatch", moduleops.ErrRecoveryConflict)
		}
		actualPayload, err := events.PayloadDigest(e)
		if err != nil || actualPayload != row.PayloadDigest {
			return fmt.Errorf("%w: stored payload digest mismatch", moduleops.ErrRecoveryConflict)
		}
		if e.TenantID != trustedTenant.String() {
			return fmt.Errorf("%w: stored envelope tenant mismatch", moduleops.ErrRecoveryConflict)
		}
		if err := enqueue.Handle(txctx, e); err != nil {
			return err
		}
		if audit != nil {
			if err := audit(txctx, trustedTenant); err != nil {
				return fmt.Errorf("record immutable recovery Audit evidence: %w", err)
			}
		}
		result := tx.Exec(`UPDATE event_dead_letters SET replay_command_id=?,replay_command_digest=?,replay_actor_id=?,replay_reason=?,replay_correlation_id=?,replayed_at=? WHERE id=? AND replay_command_id=''`, cmd.CommandID, commandDigest, cmd.ActorID, cmd.Reason, cmd.CorrelationID, occurredAt, cmd.ID)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("%w: dead-letter replay changed concurrently", moduleops.ErrRecoveryConflict)
		}
		receipt = moduleops.DeadLetterReplayReceipt{CommandID: cmd.CommandID, DeadLetterID: cmd.ID, CorrelationID: cmd.CorrelationID, AcceptedAt: occurredAt.UTC()}
		return nil
	})
	return receipt, resultErr
}

func (s *Store) InspectTerminalOutboxFailures(ctx context.Context, q moduleops.TerminalOutboxFailureQuery) ([]moduleops.TerminalOutboxFailureRecord, error) {
	if q.ModuleName != s.module || q.TenantID == "" {
		return nil, fmt.Errorf("trusted module and tenant are required")
	}
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 100
	}
	type row struct {
		ID, ModuleName, TenantID, OutboxID, EventID, EventType, AggregateID string
		EventVersion, Attempt                                               int
		ErrorDigest, ReconciliationEventID                                  string
		PayloadJSON                                                         []byte
		FailedAt, CreatedAt                                                 time.Time
	}
	db := s.dbFor(ctx).Table("outbox_terminal_failures AS f").
		Select("f.*, o.payload_json").
		Joins("JOIN event_outbox AS o ON o.id = f.outbox_id AND o.module_name = f.module_name AND o.tenant_id = f.tenant_id").
		Where("f.module_name = ? AND f.tenant_id = ?", q.ModuleName, q.TenantID)
	if q.ID != "" {
		db = db.Where("f.id = ?", q.ID)
	}
	var rows []row
	if err := db.Order("f.failed_at ASC, f.id ASC").Limit(q.Limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]moduleops.TerminalOutboxFailureRecord, 0, len(rows))
	for _, x := range rows {
		var envelope events.Envelope
		if err := json.Unmarshal(x.PayloadJSON, &envelope); err != nil {
			return nil, fmt.Errorf("decode terminal outbox envelope: %w", err)
		}
		if err := envelope.Validate(); err != nil || envelope.EventID != x.EventID || envelope.EventType != x.EventType || envelope.Version != x.EventVersion || envelope.TenantID != x.TenantID {
			return nil, fmt.Errorf("%w: terminal outbox envelope identity mismatch", moduleops.ErrRecoveryConflict)
		}
		out = append(out, moduleops.TerminalOutboxFailureRecord{
			ID: x.ID, ModuleName: x.ModuleName, TenantID: x.TenantID, OutboxID: x.OutboxID,
			EventID: x.EventID, EventType: x.EventType, EventVersion: x.EventVersion, AggregateID: x.AggregateID,
			Attempt: x.Attempt, ErrorDigest: x.ErrorDigest, ReconciliationEventID: x.ReconciliationEventID,
			Envelope: envelope, FailedAt: x.FailedAt, CreatedAt: x.CreatedAt,
		})
	}
	return out, nil
}
