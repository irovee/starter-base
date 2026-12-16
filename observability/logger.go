package observability

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
)

// Fields carries structured observability attributes.
type Fields = map[string]any

// Logger records structured diagnostic events.
//
// Contract:
//   - Implementations should be safe for request hot paths.
//   - Field names emitted by base packages should remain stable for dashboards
//     and log queries.
type Logger interface {
	Info(ctx context.Context, message string, fields Fields)
	Error(ctx context.Context, message string, fields Fields)
}

// LoggerFunc adapts functions into a Logger.
type LoggerFunc struct {
	InfoFunc  func(context.Context, string, Fields)
	ErrorFunc func(context.Context, string, Fields)
}

// Info records an informational event.
func (f LoggerFunc) Info(ctx context.Context, message string, fields Fields) {
	if f.InfoFunc != nil {
		f.InfoFunc(ctx, message, fields)
	}
}

// Error records an error event.
func (f LoggerFunc) Error(ctx context.Context, message string, fields Fields) {
	if f.ErrorFunc != nil {
		f.ErrorFunc(ctx, message, fields)
	}
}

// NopLogger returns a logger that drops all events.
func NopLogger() Logger {
	return LoggerFunc{}
}

// StdLogger returns a dependency-free logger backed by the standard library.
func StdLogger() Logger {
	return LoggerFunc{
		InfoFunc: func(_ context.Context, message string, fields Fields) {
			log.Printf("%s%s", message, FormatFields(fields))
		},
		ErrorFunc: func(_ context.Context, message string, fields Fields) {
			log.Printf("%s%s", message, FormatFields(fields))
		},
	}
}

// NormalizeLogger returns logger or the default standard-library logger.
//
// AI-MAINTENANCE-NOTE:
// Keep the fallback dependency-free. Product loggers belong in adapters outside
// base.
func NormalizeLogger(logger Logger) Logger {
	if logger != nil {
		return logger
	}
	return StdLogger()
}

// FormatFields formats structured fields in deterministic key order.
func FormatFields(fields Fields) string {
	if len(fields) == 0 {
		return ""
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		if key == "" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, key := range keys {
		b.WriteString(" ")
		b.WriteString(key)
		b.WriteString("=")
		b.WriteString(LogValue(fields[key]))
	}
	return b.String()
}

// LogValue formats one field value for compact single-line logs.
func LogValue(value any) string {
	if value == nil {
		return "<nil>"
	}
	v := strings.TrimSpace(fmt.Sprint(value))
	v = strings.ReplaceAll(v, "\n", " ")
	v = strings.ReplaceAll(v, "\t", " ")
	return strings.TrimSpace(v)
}
