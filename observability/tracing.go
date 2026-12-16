package observability

import "context"

// Span records the end of one traced operation.
//
// Contract:
//   - End must be safe to call exactly once at operation completion.
//   - Implementations decide how errors are recorded in their concrete tracing
//     backend.
type Span interface {
	End(err error)
}

// Tracer starts dependency-free trace spans.
//
// Architecture role:
//   - Base packages can create operation spans without importing OpenTelemetry
//     or a product tracing stack.
type Tracer interface {
	Start(ctx context.Context, name string, fields Fields) (context.Context, Span)
}

// TracerFunc adapts a function into a Tracer.
type TracerFunc func(context.Context, string, Fields) (context.Context, Span)

// Start begins a span.
func (f TracerFunc) Start(ctx context.Context, name string, fields Fields) (context.Context, Span) {
	if f == nil {
		return ctx, nopSpan{}
	}
	return f(ctx, name, fields)
}

type nopSpan struct{}

func (nopSpan) End(error) {}

// NopTracer returns a tracer that records nothing.
func NopTracer() Tracer {
	return TracerFunc(func(ctx context.Context, _ string, _ Fields) (context.Context, Span) {
		return ctx, nopSpan{}
	})
}

// NormalizeTracer returns tracer or a no-op implementation.
//
// AI-MAINTENANCE-NOTE:
// Keep the default no-op. Product tracing adapters belong outside base.
func NormalizeTracer(tracer Tracer) Tracer {
	if tracer != nil {
		return tracer
	}
	return NopTracer()
}
