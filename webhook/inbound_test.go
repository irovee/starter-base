package webhook

import (
	"context"
	"errors"
	"testing"
	"time"
)

type inboundFixture struct {
	duplicate, handled, completed, failed, reconciled, verified bool
	verifiedCallback                                            VerifiedCallback
}

func (f *inboundFixture) VerifyAndDecodeCallback(context.Context, VerificationInput) (VerifiedCallback, error) {
	f.verified = true
	return f.verifiedCallback, nil
}
func (f *inboundFixture) ResolveCallbackTenant(context.Context, string, string) (TenantResolution, error) {
	return TenantResolution{TenantID: "tenant", ProviderAccountID: "account"}, nil
}
func (f *inboundFixture) ReserveCallbackReceipt(context.Context, Receipt) (ReceiptReservation, error) {
	return ReceiptReservation{Duplicate: f.duplicate}, nil
}
func (f *inboundFixture) CompleteCallbackReceipt(context.Context, Receipt) error {
	f.completed = true
	return nil
}
func (f *inboundFixture) FailCallbackReceipt(context.Context, Receipt, string) error {
	f.failed = true
	return nil
}
func (f *inboundFixture) HandleCallback(context.Context, InboundEvent) error {
	f.handled = true
	return nil
}
func (f *inboundFixture) ReconcileDuplicateCallback(context.Context, Receipt) error {
	f.reconciled = true
	return nil
}

func TestInboundCallbackIngestion(t *testing.T) {
	now := time.Date(2026, 8, 7, 10, 0, 0, 0, time.UTC)
	request := InboundRequest{Provider: "provider", ProviderAccount: "merchant", ReceivedAt: now, Signature: "signature", Payload: []byte(`{"id":"evt-1"}`)}
	verified := VerifiedCallback{EventID: "evt-1", EventType: "payment.captured", EventVersion: 1, OccurredAt: now}
	t.Run("dispatches one verified reserved callback", func(t *testing.T) {
		fixture := &inboundFixture{verifiedCallback: verified}
		ingestor, err := NewIngestor(InboundConfig{MaxPayloadBytes: 1024, ReplayWindow: time.Minute, Now: func() time.Time { return now }}, fixture, fixture, fixture, fixture, fixture)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ingestor.Ingest(context.Background(), request); err != nil {
			t.Fatal(err)
		}
		if !fixture.verified || !fixture.handled || !fixture.completed || fixture.failed {
			t.Fatalf("fixture=%+v", fixture)
		}
	})
	t.Run("reconciles but does not dispatch a duplicate", func(t *testing.T) {
		fixture := &inboundFixture{duplicate: true, verifiedCallback: verified}
		ingestor, _ := NewIngestor(InboundConfig{MaxPayloadBytes: 1024, ReplayWindow: time.Minute, Now: func() time.Time { return now }}, fixture, fixture, fixture, fixture, fixture)
		if _, err := ingestor.Ingest(context.Background(), request); !errors.Is(err, ErrDuplicateReceipt) {
			t.Fatalf("error=%v", err)
		}
		if fixture.handled || !fixture.reconciled {
			t.Fatalf("fixture=%+v", fixture)
		}
	})
	t.Run("rejects replay and oversized payload before verification", func(t *testing.T) {
		fixture := &inboundFixture{verifiedCallback: verified}
		ingestor, _ := NewIngestor(InboundConfig{MaxPayloadBytes: 4, ReplayWindow: time.Minute, Now: func() time.Time { return now }}, fixture, fixture, fixture, fixture, fixture)
		if _, err := ingestor.Ingest(context.Background(), request); err == nil {
			t.Fatal("expected payload rejection")
		}
		request.Payload = []byte(`{}`)
		fixture.verifiedCallback.OccurredAt = now.Add(-2 * time.Minute)
		if _, err := ingestor.Ingest(context.Background(), request); err == nil {
			t.Fatal("expected replay rejection")
		}
	})
}
