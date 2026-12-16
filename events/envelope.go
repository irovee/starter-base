package events

import (
	"strings"
	"time"

	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/scope"
)

// Envelope is the standard event message exchanged between backend modules.
//
// EventType must use <module>.<resource>.<action>, for example:
// auth.tenant.created or society.gate_entry.approved.
type Envelope struct {
	EventID       string         `json:"event_id"`
	EventType     string         `json:"event_type"`
	Version       int            `json:"version"`
	OccurredAt    time.Time      `json:"occurred_at"`
	TenantID      string         `json:"tenant_id,omitempty"`
	ActorUserID   string         `json:"actor_user_id,omitempty"`
	RequestID     string         `json:"request_id,omitempty"`
	CorrelationID string         `json:"correlation_id,omitempty"`
	CausationID   string         `json:"causation_id,omitempty"`
	Purpose       string         `json:"purpose,omitempty"`
	SourceModule  string         `json:"source_module"`
	Data          map[string]any `json:"data,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
}

// Normalize returns a copy with safe defaults for Version and OccurredAt.
func (e Envelope) Normalize(now func() time.Time) Envelope {
	if now == nil {
		now = time.Now
	}
	if e.Version <= 0 {
		e.Version = 1
	}
	if e.OccurredAt.IsZero() {
		e.OccurredAt = now().UTC()
	}
	return e
}

// Validate checks the envelope fields required for routing and diagnostics.
func (e Envelope) Validate() error {
	if strings.TrimSpace(e.EventID) == "" {
		return baseerrors.New(baseerrors.KindValidation, "event_id is required", nil)
	}
	if strings.TrimSpace(e.EventType) == "" {
		return baseerrors.New(baseerrors.KindValidation, "event_type is required", nil)
	}
	if strings.Count(e.EventType, ".") < 2 {
		return baseerrors.New(baseerrors.KindValidation, "event_type must use <module>.<resource>.<action>", nil)
	}
	if e.Version <= 0 {
		return baseerrors.New(baseerrors.KindValidation, "version must be positive", nil)
	}
	if e.OccurredAt.IsZero() {
		return baseerrors.New(baseerrors.KindValidation, "occurred_at is required", nil)
	}
	if strings.TrimSpace(e.SourceModule) == "" {
		return baseerrors.New(baseerrors.KindValidation, "source_module is required", nil)
	}
	if e.TenantID != "" {
		if _, err := scope.Parse(e.TenantID); err != nil {
			return baseerrors.New(baseerrors.KindValidation, "tenant_id must be a canonical UUIDv7", err)
		}
	}
	return nil
}
