// Package entityflow defines the Base-owned transport-neutral microservice
// communication contract.
//
// Business code sends a canonical Message through a Gateway. The gateway
// adapts to the configured transport (module-local outbox or SNS/SQS) without
// business-code change: switching transports is configuration, never code.
// Messages map 1:1 onto events.Envelope; this package never defines a rival
// envelope, a workflow-state table, or a poll loop. Durable execution stays
// saga-backed and entity observability is a read-only projection over
// existing evidence (scheduled_jobs, job_runs, event_outbox, event_inbox,
// event_dead_letters, saga runs).
package entityflow
