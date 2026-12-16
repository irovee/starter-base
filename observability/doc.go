// Package observability defines base logging, metrics, and tracing contracts.
//
// The interfaces are intentionally small and dependency-free. Applications can
// adapt them to OpenTelemetry, Prometheus, Zap, slog, or another production
// stack without making base depend on a concrete observability provider.
//
// Contract:
//   - Base packages emit stable operation names and field keys.
//   - Concrete applications decide sampling, exporting, aggregation, and log
//     formatting.
//
// AI-MAINTENANCE-NOTE:
// Do not import product observability stacks here. Adapters belong at the
// application boundary so base remains reusable across modules.
package observability
