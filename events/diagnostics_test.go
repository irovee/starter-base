package events

import (
	"context"
	"errors"
	"testing"

	"github.com/irovee/starter-base/observability"
)

func TestInstrumentHandlerUsesOnlyBoundedDimensions(t *testing.T) {
	var fields observability.Fields
	h := InstrumentHandler(Diagnostics{Module: "billing", ConsumerGroup: "billing-orders", QueueFamily: "billing-orders-v1", Metrics: observability.MetricsFunc{CountFunc: func(_ context.Context, _ string, _ int64, f observability.Fields) { fields = f }}}, HandlerFunc(func(context.Context, Envelope) error { return errors.New("reject") }))
	_ = h.Handle(context.Background(), Envelope{EventType: "sales.order.accepted", Version: 1, TenantID: "tenant-secret", CorrelationID: "correlation-secret"})
	if fields[observability.FieldOutcome] != "rejected" {
		t.Fatalf("fields=%#v", fields)
	}
	for _, forbidden := range []string{"tenant_id", "actor_id", "correlation_id", "event_id", "request_id"} {
		if _, ok := fields[forbidden]; ok {
			t.Fatalf("high-cardinality field %q was recorded", forbidden)
		}
	}
}
