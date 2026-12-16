package observability

// Provider groups the base observability contracts passed through HTTP,
// repository, and use-case layers.
//
// Extension:
//   - Applications can provide concrete adapters for any subset of logger,
//     metrics, or tracing. NormalizeProvider fills missing contracts with safe
//     defaults.
type Provider struct {
	Logger  Logger
	Metrics Metrics
	Tracer  Tracer
}

// NopProvider returns a provider that drops all logs, metrics, and spans.
func NopProvider() Provider {
	return Provider{
		Logger:  NopLogger(),
		Metrics: NopMetrics(),
		Tracer:  NopTracer(),
	}
}

// StdProvider returns a provider with stdlib logging and no-op metrics/tracing.
func StdProvider() Provider {
	return Provider{
		Logger:  StdLogger(),
		Metrics: NopMetrics(),
		Tracer:  NopTracer(),
	}
}

// NormalizeProvider fills missing contracts with production-safe defaults.
//
// Side effects:
//   - None. It returns a completed provider value and does not mutate external
//     observability systems.
func NormalizeProvider(provider Provider) Provider {
	provider.Logger = NormalizeLogger(provider.Logger)
	provider.Metrics = NormalizeMetrics(provider.Metrics)
	provider.Tracer = NormalizeTracer(provider.Tracer)
	return provider
}
