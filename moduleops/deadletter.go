package moduleops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/scope"
)

var (
	ErrRecoveryNotFound = errors.New("recovery evidence not found")
	ErrRecoveryConflict = errors.New("recovery evidence conflict")
)

var sha256DigestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func ValidSHA256Digest(value string) bool { return sha256DigestPattern.MatchString(value) }

type DeadLetterRecord struct {
	ID, ModuleName, ConsumerGroup, QueueFamily, TenantID string
	Envelope                                             events.Envelope
	EnvelopeDigest, PayloadDigest                        string
	Attempts                                             int
	ErrorDigest, ReconciliationEventID                   string
	FailedAt, CreatedAt                                  time.Time
}

type DeadLetterQuery struct {
	ID, ModuleName, ConsumerGroup, QueueFamily, TenantID string
	Limit                                                int
}
type DeadLetterReplay struct{ ID, ModuleName, TenantID, ActorID, Reason, CorrelationID, ExpectedEnvelopeDigest, CommandID string }

// CommandDigest returns the canonical identity of the durable replay mutation.
// Occurrence time is deliberately excluded: an identical command may arrive
// under a different trusted request ID and at a later time. Every value stored
// on event_dead_letters for replay identity is included, so a reused command ID
// with changed actor, reason, correlation, target, tenant, or envelope conflicts.
func (r DeadLetterReplay) CommandDigest() (string, error) {
	raw, err := json.Marshal(struct {
		Version                int    `json:"version"`
		ID                     string `json:"dead_letter_id"`
		ModuleName             string `json:"module_name"`
		TenantID               string `json:"tenant_id"`
		ActorID                string `json:"actor_id"`
		Reason                 string `json:"reason"`
		CorrelationID          string `json:"correlation_id"`
		ExpectedEnvelopeDigest string `json:"expected_envelope_digest"`
		CommandID              string `json:"command_id"`
	}{1, r.ID, r.ModuleName, r.TenantID, r.ActorID, r.Reason, r.CorrelationID, r.ExpectedEnvelopeDigest, r.CommandID})
	if err != nil {
		return "", fmt.Errorf("encode dead-letter replay command: %w", err)
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:]), nil
}

// GovernedDeadLetterReplay binds a replay to the exact persisted evidence and
// immutable operator source. It deliberately contains no envelope or payload:
// replay always uses the stored envelope.
type GovernedDeadLetterReplay struct {
	DeadLetterReplay
	ActorType             string
	SourceEvidenceID      string
	ExpectedPayloadDigest string
	ExpectedConsumerGroup string
	ExpectedQueueFamily   string
	OccurredAt            time.Time
}

// CommandDigest returns the canonical governed replay identity. OccurredAt is
// server-owned receipt metadata and is deliberately excluded so a later exact
// replay returns the first persisted acceptance. All caller-controlled and
// trusted-claim command coordinates are bound.
func (r GovernedDeadLetterReplay) CommandDigest() (string, error) {
	raw, err := json.Marshal(struct {
		Version                int    `json:"version"`
		ID                     string `json:"dead_letter_id"`
		ModuleName             string `json:"module_name"`
		TenantID               string `json:"tenant_id"`
		ActorID                string `json:"actor_id"`
		ActorType              string `json:"actor_type"`
		Reason                 string `json:"reason"`
		SourceEvidenceID       string `json:"source_evidence_id"`
		CorrelationID          string `json:"correlation_id"`
		CommandID              string `json:"command_id"`
		ExpectedEnvelopeDigest string `json:"expected_envelope_digest"`
		ExpectedPayloadDigest  string `json:"expected_payload_digest"`
		ExpectedConsumerGroup  string `json:"expected_consumer_group"`
		ExpectedQueueFamily    string `json:"expected_queue_family"`
	}{
		1, r.ID, r.ModuleName, r.TenantID, r.ActorID, r.ActorType, r.Reason,
		r.SourceEvidenceID, r.CorrelationID, r.CommandID, r.ExpectedEnvelopeDigest,
		r.ExpectedPayloadDigest, r.ExpectedConsumerGroup, r.ExpectedQueueFamily,
	})
	if err != nil {
		return "", fmt.Errorf("encode governed dead-letter replay command: %w", err)
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:]), nil
}

type DeadLetterReplayReceipt struct {
	CommandID, DeadLetterID, CorrelationID string
	AcceptedAt                             time.Time
}

// RecoveryAuditEvidence is the data-minimized immutable action receipt passed
// to the owner-provided Audit writer inside the replay transaction.
type RecoveryAuditEvidence struct {
	ActionID, Action, ModuleName, DeadLetterID, ConsumerGroup, QueueFamily string
	ActorID, ActorType, Reason, SourceEvidenceID, CorrelationID            string
	EnvelopeDigest, PayloadDigest                                          string
	TenantID                                                               scope.ID
	OccurredAt                                                             time.Time
}

// RecoveryAuditWriter persists immutable operator evidence using the
// transaction carried by ctx. Implementations normally enqueue an Audit
// envelope in the owning module outbox; direct remote delivery is forbidden.
type RecoveryAuditWriter interface {
	RecordRecoveryAudit(context.Context, RecoveryAuditEvidence) error
}

type RecoveryAuditWriterFunc func(context.Context, RecoveryAuditEvidence) error

func (f RecoveryAuditWriterFunc) RecordRecoveryAudit(ctx context.Context, evidence RecoveryAuditEvidence) error {
	return f(ctx, evidence)
}

type TerminalOutboxFailureRecord struct {
	ID, ModuleName, TenantID, OutboxID, EventID, EventType, AggregateID string
	EventVersion, Attempt                                               int
	ErrorDigest, ReconciliationEventID                                  string
	Envelope                                                            events.Envelope
	FailedAt, CreatedAt                                                 time.Time
}

type TerminalOutboxFailureQuery struct {
	ID, ModuleName, TenantID string
	Limit                    int
}

// DeadLetterStore is capability-scoped durable inspection and governed replay.
type DeadLetterStore interface {
	RecordDeadLetter(context.Context, DeadLetterRecord) error
	InspectDeadLetters(context.Context, DeadLetterQuery) ([]DeadLetterRecord, error)
	ReplayDeadLetter(context.Context, DeadLetterReplay, events.Handler) error
}

// GovernedRecoveryStore is the operator-facing extension. It remains separate
// from DeadLetterStore so existing consumers of the low-level durable inbox
// contract are not forced to expose operator recovery routes.
type GovernedRecoveryStore interface {
	InspectDeadLetters(context.Context, DeadLetterQuery) ([]DeadLetterRecord, error)
	InspectTerminalOutboxFailures(context.Context, TerminalOutboxFailureQuery) ([]TerminalOutboxFailureRecord, error)
	ReplayDeadLetterGoverned(context.Context, GovernedDeadLetterReplay, events.Handler, RecoveryAuditWriter) (DeadLetterReplayReceipt, error)
}

func ValidateDeadLetterReplay(r DeadLetterReplay) error {
	for name, value := range map[string]string{"id": r.ID, "module": r.ModuleName, "tenant": r.TenantID, "actor": r.ActorID, "reason": r.Reason, "correlation": r.CorrelationID, "digest": r.ExpectedEnvelopeDigest, "command": r.CommandID} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("dead-letter replay %s is required", name)
		}
	}
	return nil
}

func ValidateGovernedDeadLetterReplay(r GovernedDeadLetterReplay) error {
	if err := ValidateDeadLetterReplay(r.DeadLetterReplay); err != nil {
		return err
	}
	for _, field := range []struct{ name, value string }{
		{"actor_type", r.ActorType}, {"source_evidence", r.SourceEvidenceID},
		{"payload_digest", r.ExpectedPayloadDigest}, {"consumer_group", r.ExpectedConsumerGroup},
		{"queue_family", r.ExpectedQueueFamily},
	} {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("dead-letter replay %s is required", field.name)
		}
	}
	if r.ActorType != "service" {
		return fmt.Errorf("dead-letter replay requires a service actor")
	}
	if !sha256DigestPattern.MatchString(r.ExpectedEnvelopeDigest) || !sha256DigestPattern.MatchString(r.ExpectedPayloadDigest) {
		return fmt.Errorf("dead-letter replay digests must be lowercase SHA-256")
	}
	if r.OccurredAt.IsZero() {
		return fmt.Errorf("dead-letter replay occurred_at is required")
	}
	if len(r.Reason) > 1024 || len(r.SourceEvidenceID) > 512 || len(r.CorrelationID) > 256 || len(r.CommandID) > 256 {
		return fmt.Errorf("dead-letter replay evidence exceeds field limits")
	}
	return nil
}
