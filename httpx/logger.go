package httpx

import "github.com/irovee/starter-base/observability"

// Logger receives HTTP diagnostics with structured fields.
type Logger = observability.Logger

// LoggerFunc adapts functions into a Logger.
type LoggerFunc = observability.LoggerFunc

func normalizeLogger(logger Logger) Logger {
	return observability.NormalizeLogger(logger)
}
