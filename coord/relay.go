package coord

import "fmt"

// RelayMode selects how committed outbox rows reach their handlers.
// It is framework configuration, never a module concern.
type RelayMode string

const (
	// RelayInlineJoint is the OSS default: one RDBMS transaction across
	// N declared schemas plus base.outbox; handlers run synchronously
	// post-commit. Valid only when all schemas share one database.
	RelayInlineJoint RelayMode = "inline-joint"
	// RelayInlineImmediate: single-schema origin + outbox in one tx;
	// handlers run synchronously post-commit.
	RelayInlineImmediate RelayMode = "inline-immediate"
	// RelayInlineDeferred: single-schema origin + outbox in one tx;
	// handlers run via an in-process pool post-commit.
	RelayInlineDeferred RelayMode = "inline-deferred"
	// RelayInlineCron: single-schema origin + outbox in one tx;
	// handlers run scheduler-driven with boot replay.
	RelayInlineCron RelayMode = "inline-cron"
	// RelayQueueSaga: single-schema origin + outbox in one tx;
	// handlers run via broker + saga orchestrator (closed binding).
	RelayQueueSaga RelayMode = "queue+saga"
)

// Valid reports whether m is a known relay mode.
func (m RelayMode) Valid() bool {
	switch m {
	case RelayInlineJoint, RelayInlineImmediate, RelayInlineDeferred, RelayInlineCron, RelayQueueSaga:
		return true
	}
	return false
}

// ParseRelayMode parses and validates a configured relay mode value.
func ParseRelayMode(raw string) (RelayMode, error) {
	m := RelayMode(raw)
	if !m.Valid() {
		return "", fmt.Errorf("coord: unknown relay mode %q", raw)
	}
	return m, nil
}
