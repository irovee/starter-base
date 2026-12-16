package repository

import "github.com/irovee/starter-base/observability"

// Metrics records repository counters and duration observations.
type Metrics = observability.Metrics

// Observability groups logger, metrics, and tracing contracts.
type Observability = observability.Provider

// MetricsFunc adapts functions into Metrics.
type MetricsFunc = observability.MetricsFunc

// Tracer starts repository trace spans.
type Tracer = observability.Tracer

// Span records the end of one traced repository operation.
type Span = observability.Span

// TracerFunc adapts a function into a Tracer.
type TracerFunc = observability.TracerFunc

func normalizeMetrics(metrics Metrics) Metrics {
	return observability.NormalizeMetrics(metrics)
}

func normalizeTracer(tracer Tracer) Tracer {
	return observability.NormalizeTracer(tracer)
}

func normalizeObservability(provider Observability) Observability {
	return observability.NormalizeProvider(provider)
}
