package repository

import "github.com/irovee/starter-base/observability"

// Logger receives repository diagnostics with structured fields.
type Logger = observability.Logger

// LoggerFunc adapts functions into a Logger.
type LoggerFunc = observability.LoggerFunc

func normalizeLogger(logger Logger) Logger {
	return observability.NormalizeLogger(logger)
}
