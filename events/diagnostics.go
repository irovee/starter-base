package events

import (
	"context"
	"strconv"

	"github.com/irovee/starter-base/observability"
)

// Diagnostics identifies bounded event dimensions. IDs are intentionally not
// accepted here so tenant, actor, request and correlation values cannot become
// metric labels.
type Diagnostics struct {
	Module, ConsumerGroup, QueueFamily string
	Metrics                            observability.Metrics
}

// InstrumentHandler records delivery outcomes around an exact-route handler.
func InstrumentHandler(d Diagnostics, next Handler) Handler {
	metrics := observability.NormalizeMetrics(d.Metrics)
	return HandlerFunc(func(ctx context.Context, e Envelope) error {
		fields := observability.Fields{observability.FieldModule: d.Module, observability.FieldConsumerGroup: d.ConsumerGroup, observability.FieldQueueFamily: d.QueueFamily, observability.FieldEventType: e.EventType, observability.FieldVersion: strconv.Itoa(e.Version)}
		err := next.Handle(ctx, e)
		if err != nil {
			fields[observability.FieldOutcome] = "rejected"
			metrics.Count(ctx, observability.MetricEventInboxRejections, 1, fields)
			return err
		}
		fields[observability.FieldOutcome] = "processed"
		metrics.Count(ctx, observability.MetricEventDeliveries, 1, fields)
		return nil
	})
}
