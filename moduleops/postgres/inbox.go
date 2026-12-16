package postgres

import (
	"context"
	"fmt"

	"github.com/irovee/starter-base/events"
	"gorm.io/gorm"
)

func (store *Store) ProcessInbox(ctx context.Context, envelope events.Envelope, handler events.Handler) (bool, error) {
	if handler == nil {
		return false, fmt.Errorf("inbox handler is required")
	}
	envelope = envelope.Normalize(store.now)
	if err := envelope.Validate(); err != nil {
		return false, err
	}
	envelopeDigest, err := events.Digest(envelope)
	if err != nil {
		return false, fmt.Errorf("digest inbox envelope: %w", err)
	}
	payloadDigest, err := events.PayloadDigest(envelope)
	if err != nil {
		return false, fmt.Errorf("digest inbox payload: %w", err)
	}
	processed := false
	err = store.withTx(ctx, func(txContext context.Context, tx *gorm.DB) error {
		now := store.now().UTC()
		result := tx.Exec(`
			INSERT INTO event_inbox (event_id, source_module, event_type, event_version, tenant_id, envelope_digest, payload_digest, status, received_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'processing', ?)
			ON CONFLICT DO NOTHING`,
			envelope.EventID, envelope.SourceModule, envelope.EventType, envelope.Version, envelope.TenantID, envelopeDigest, payloadDigest, now,
		)
		if result.Error != nil {
			return fmt.Errorf("reserve inbox event: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			var existing struct {
				SourceModule, EventType, TenantID, EnvelopeDigest, PayloadDigest string
				EventVersion                                                     int
			}
			if err := tx.Raw(`SELECT source_module,event_type,event_version,tenant_id::text,envelope_digest,payload_digest FROM event_inbox WHERE event_id=?`, envelope.EventID).Scan(&existing).Error; err != nil {
				return err
			}
			if existing.SourceModule != envelope.SourceModule || existing.EventType != envelope.EventType || existing.EventVersion != envelope.Version || existing.TenantID != envelope.TenantID || existing.EnvelopeDigest != envelopeDigest || existing.PayloadDigest != payloadDigest {
				return fmt.Errorf("inbox event id %q conflicts with stored envelope", envelope.EventID)
			}
			return nil
		}
		if err := handler.Handle(txContext, envelope); err != nil {
			return err
		}
		result = tx.Table("event_inbox").Where("event_id = ? AND status = 'processing'", envelope.EventID).Updates(map[string]any{
			"status": "processed", "processed_at": store.now().UTC(), "error_message": "",
		})
		if result.Error != nil {
			return fmt.Errorf("complete inbox event: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("complete inbox event: reservation is no longer owned")
		}
		processed = true
		return nil
	})
	return processed, err
}
