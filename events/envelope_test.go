package events

import (
	"context"
	"testing"
	"time"
)

func TestEnvelopeNormalizeAndValidate(t *testing.T) {
	now := time.Date(2026, 7, 21, 12, 0, 0, 0, time.UTC)
	event := Envelope{
		EventID:      "evt-1",
		EventType:    "auth.tenant.created",
		SourceModule: "auth",
	}.Normalize(func() time.Time { return now })

	if event.Version != 1 {
		t.Fatalf("version = %d, want 1", event.Version)
	}
	if !event.OccurredAt.Equal(now) {
		t.Fatalf("occurred_at = %s, want %s", event.OccurredAt, now)
	}
	if err := event.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestEnvelopeValidateRequiresStableEventTypeShape(t *testing.T) {
	event := Envelope{
		EventID:      "evt-1",
		EventType:    "tenant.created",
		Version:      1,
		OccurredAt:   time.Now().UTC(),
		SourceModule: "auth",
	}
	if err := event.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestNormalizeProviderFillsNoopContracts(t *testing.T) {
	provider := NormalizeProvider(Provider{})
	if provider.Publisher == nil || provider.Consumer == nil {
		t.Fatal("expected publisher and consumer")
	}
	if err := provider.Publisher.Publish(context.Background(), Envelope{}); err != nil {
		t.Fatalf("noop publish: %v", err)
	}
}
