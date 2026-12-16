package observability

import (
	"context"
	"time"
)

// Metrics records counters and duration observations.
//
// Contract:
//   - Implementations should tolerate repeated calls from request and repository
//     paths.
//   - Base owns metric names and common field keys; applications own exporting
//     and aggregation.
type Metrics interface {
	Count(ctx context.Context, name string, value int64, fields Fields)
	ObserveDuration(ctx context.Context, name string, duration time.Duration, fields Fields)
}

// MetricsFunc adapts functions into Metrics.
type MetricsFunc struct {
	CountFunc           func(context.Context, string, int64, Fields)
	ObserveDurationFunc func(context.Context, string, time.Duration, Fields)
}

// Count records a counter increment.
func (f MetricsFunc) Count(ctx context.Context, name string, value int64, fields Fields) {
	if f.CountFunc != nil {
		f.CountFunc(ctx, name, value, fields)
	}
}

// ObserveDuration records a duration observation.
func (f MetricsFunc) ObserveDuration(ctx context.Context, name string, duration time.Duration, fields Fields) {
	if f.ObserveDurationFunc != nil {
		f.ObserveDurationFunc(ctx, name, duration, fields)
	}
}

// NopMetrics returns a metrics recorder that drops all observations.
func NopMetrics() Metrics {
	return MetricsFunc{}
}

// NormalizeMetrics returns metrics or a no-op implementation.
//
// Extension:
//   - Use this at package boundaries so nil metrics never disable the code path
//     that records operation outcomes.
func NormalizeMetrics(metrics Metrics) Metrics {
	if metrics != nil {
		return metrics
	}
	return NopMetrics()
}
