package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/events/deterministic"
	"github.com/irovee/starter-base/moduleops"
	"gorm.io/gorm"
)

func (store *Store) RecordDeliveryAttempt(ctx context.Context, evidence deterministic.AttemptEvidence) error {
	if strings.TrimSpace(evidence.ConsumerGroup) == "" || strings.TrimSpace(evidence.QueueFamily) == "" || evidence.Attempt < 1 || evidence.Attempt > 5 || evidence.RecordedAt.IsZero() {
		return fmt.Errorf("delivery attempt identity is required")
	}
	if evidence.Status != deterministic.AttemptFailed && evidence.Status != deterministic.AttemptDelivered && evidence.Status != deterministic.AttemptDeadLettered && evidence.Status != deterministic.AttemptSuperseded {
		return fmt.Errorf("delivery attempt status is invalid")
	}
	if evidence.Status == deterministic.AttemptFailed && strings.TrimSpace(evidence.LastError) == "" {
		return fmt.Errorf("failed delivery attempt requires an error")
	}
	if err := evidence.Envelope.Validate(); err != nil {
		return fmt.Errorf("validate delivery attempt envelope: %w", err)
	}
	envelopeDigest, err := events.Digest(evidence.Envelope)
	if err != nil {
		return err
	}
	payloadDigest, err := events.PayloadDigest(evidence.Envelope)
	if err != nil {
		return err
	}
	errorDigest := strings.Repeat("0", 64)
	if evidence.LastError != "" {
		errorDigest = moduleops.DigestTerminalError(evidence.LastError)
	}
	return store.withTx(ctx, func(_ context.Context, tx *gorm.DB) error {
		result := tx.Exec(`INSERT INTO transport_delivery_attempts (module_name,tenant_id,consumer_group,queue_family,event_id,envelope_digest,payload_digest,attempt,status,error_digest,recorded_at,next_attempt_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, store.module, evidence.Envelope.TenantID, evidence.ConsumerGroup, evidence.QueueFamily, evidence.Envelope.EventID, envelopeDigest, payloadDigest, evidence.Attempt, string(evidence.Status), errorDigest, evidence.RecordedAt.UTC(), evidence.NextAttemptAt)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			var existingAttempt struct {
				EnvelopeDigest, PayloadDigest, ErrorDigest string
				RecordedAt                                 time.Time
				NextAttemptAt                              *time.Time
			}
			if err := tx.Raw(`SELECT envelope_digest,payload_digest,error_digest,recorded_at,next_attempt_at FROM transport_delivery_attempts WHERE module_name=? AND tenant_id=? AND consumer_group=? AND queue_family=? AND event_id=? AND attempt=? AND status=?`, store.module, evidence.Envelope.TenantID, evidence.ConsumerGroup, evidence.QueueFamily, evidence.Envelope.EventID, evidence.Attempt, string(evidence.Status)).Take(&existingAttempt).Error; err != nil || existingAttempt.EnvelopeDigest != envelopeDigest || existingAttempt.PayloadDigest != payloadDigest || existingAttempt.ErrorDigest != errorDigest || !existingAttempt.RecordedAt.Equal(evidence.RecordedAt.UTC()) || !sameOptionalTime(existingAttempt.NextAttemptAt, evidence.NextAttemptAt) {
				return fmt.Errorf("%w: delivery attempt changed", moduleops.ErrRecoveryConflict)
			}
		}
		var existing struct {
			EnvelopeDigest string
			PayloadDigest  string
			Status         string
			Attempt        int
		}
		if err := tx.Raw(`SELECT envelope_digest,payload_digest,attempt,status FROM transport_delivery_checkpoints WHERE module_name=? AND tenant_id=? AND consumer_group=? AND queue_family=? AND event_id=? FOR UPDATE`, store.module, evidence.Envelope.TenantID, evidence.ConsumerGroup, evidence.QueueFamily, evidence.Envelope.EventID).Scan(&existing).Error; err != nil {
			return err
		}
		if existing.EnvelopeDigest != "" && (existing.EnvelopeDigest != envelopeDigest || existing.PayloadDigest != payloadDigest) {
			return fmt.Errorf("%w: delivery checkpoint envelope changed", moduleops.ErrRecoveryConflict)
		}
		if existing.EnvelopeDigest != "" && existing.Attempt > evidence.Attempt {
			return fmt.Errorf("%w: stale delivery checkpoint", moduleops.ErrRecoveryConflict)
		}
		if existing.EnvelopeDigest != "" && existing.Attempt == evidence.Attempt && existing.Status != string(evidence.Status) && existing.Status != string(deterministic.AttemptFailed) {
			return fmt.Errorf("%w: terminal delivery checkpoint cannot regress", moduleops.ErrRecoveryConflict)
		}
		return tx.Exec(`INSERT INTO transport_delivery_checkpoints (module_name,tenant_id,consumer_group,queue_family,event_id,envelope_digest,payload_digest,attempt,status,error_digest,next_attempt_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT (module_name,tenant_id,consumer_group,queue_family,event_id) DO UPDATE SET attempt=EXCLUDED.attempt,status=EXCLUDED.status,error_digest=EXCLUDED.error_digest,next_attempt_at=EXCLUDED.next_attempt_at,updated_at=EXCLUDED.updated_at`, store.module, evidence.Envelope.TenantID, evidence.ConsumerGroup, evidence.QueueFamily, evidence.Envelope.EventID, envelopeDigest, payloadDigest, evidence.Attempt, string(evidence.Status), errorDigest, evidence.NextAttemptAt, evidence.RecordedAt.UTC()).Error
	})
}

func sameOptionalTime(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.UTC().Equal(right.UTC())
}
