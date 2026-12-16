// Package coord is the framework transaction coordinator.
//
// All cross-module state changes go through Begin → Emit → Commit.
// Modules declare intent (event type, payload, idempotency key, saga
// steps); the coordinator decides transport via the configured relay
// mode. Switching modes is configuration only — no module code changes.
//
// Relay modes: inline-joint (OSS default), inline-immediate,
// inline-deferred, inline-cron, queue+saga (closed). See the relay
// package and irovee/DESIGN-PATTERNS.md P3.
package coord
