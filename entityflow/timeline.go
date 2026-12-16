package entityflow

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	baseerrors "github.com/irovee/starter-base/errors"
)

// scopeTenantContextKey carries the OSS-unscoped scope value. EE installs a
// tenant-bound resolver over TenantIDFromContext; OSS defaults to this key
// plus any explicit TimelineQuery.TenantID supplied by the caller.
type scopeTenantContextKey struct{}

// WithScopeTenantID binds an explicit scope value for Timeline resolution
// without importing the tenant package.
func WithScopeTenantID(ctx context.Context, tenantID string) context.Context {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return ctx
	}
	return context.WithValue(ctx, scopeTenantContextKey{}, tenantID)
}

func scopeTenantIDFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	if id, ok := ctx.Value(scopeTenantContextKey{}).(string); ok && strings.TrimSpace(id) != "" {
		return strings.TrimSpace(id), true
	}
	return "", false
}

// TenantIDFromContext resolves the calling scope for Timeline. It defaults
// to the OSS scope key and falls back to an explicit query value. EE
// overrides it via SetTenantResolver to bind canonical tenant authority.
var TenantIDFromContext = scopeTenantIDFromContext

// SetTenantResolver overrides scope resolution (used by the EE wrapper to
// bind canonical tenant.FromContext authority). A nil resolver restores the
// OSS default.
func SetTenantResolver(resolve func(context.Context) (string, bool)) {
	if resolve == nil {
		TenantIDFromContext = scopeTenantIDFromContext
		return
	}
	TenantIDFromContext = resolve
}

// EvidenceKind identifies one timeline row source. Payloads are never
// returned; rows carry identifiers, states, attempts, and digests only.
type EvidenceKind string

const (
	EvidenceOutbox     EvidenceKind = "outbox"
	EvidenceInbox      EvidenceKind = "inbox"
	EvidenceDeadLetter EvidenceKind = "dead_letter"
	EvidenceSagaRun    EvidenceKind = "saga_run"
)

// TimelineEvent is one redacted, append-only observability record answering
// "where is this entity's communication stuck". It is not business state.
type TimelineEvent struct {
	OccurredAt       time.Time    `json:"occurred_at"`
	Kind             EvidenceKind `json:"kind"`
	Status           string       `json:"status"`
	Step             string       `json:"step,omitempty"`
	EntityLinks      []EntityLink `json:"entity_links,omitempty"`
	MessageID        string       `json:"message_id,omitempty"`
	MessageType      string       `json:"message_type,omitempty"`
	ExecutionKind    string       `json:"execution_kind,omitempty"`
	JobID            string       `json:"job_id,omitempty"`
	WorkflowID       string       `json:"workflow_id,omitempty"`
	ExecutionID      string       `json:"execution_id,omitempty"`
	ExecutionAttempt int          `json:"execution_attempt,omitempty"`
	Attempt          int          `json:"attempt,omitempty"`
	ErrorCode        string       `json:"error_code,omitempty"`
	Detail           string       `json:"detail,omitempty"`
	CorrelationID    string       `json:"correlation_id,omitempty"`
}

// OutboxEvidence is one redacted event_outbox row relevant to an entity.
type OutboxEvidence struct {
	OutboxID         string
	EventID          string
	EventType        string
	ExecutionKind    string
	JobID            string
	WorkflowID       string
	ExecutionID      string
	ExecutionAttempt int
	EntityLinks      []EntityLink
	Status           string
	Attempts         int
	CorrelationID    string
	AvailableAt      time.Time
	PublishedAt      *time.Time
	CreatedAt        time.Time
}

// InboxEvidence is one redacted event_inbox receipt joined by event id.
type InboxEvidence struct {
	EventID     string
	EventType   string
	Status      string
	ReceivedAt  time.Time
	ProcessedAt *time.Time
}

// DeadLetterEvidence is one redacted terminal-delivery record.
type DeadLetterEvidence struct {
	ID               string
	EventID          string
	EventType        string
	Group            string
	ExecutionKind    string
	JobID            string
	WorkflowID       string
	ExecutionID      string
	ExecutionAttempt int
	EntityLinks      []EntityLink
	CreatedAt        time.Time
}

// SagaRunEvidence is one redacted saga run explicitly linked to the queried
// entity in its start or step history.
type SagaRunEvidence struct {
	RunID       string
	Definition  string
	Version     int
	EntityLinks []EntityLink
	Status      string
	ErrorCode   string
	UpdatedAt   time.Time
}

// OutboxEvidenceReader lists redacted outbox rows for one entity.
type OutboxEvidenceReader interface {
	ListOutboxByEntity(ctx context.Context, tenantID string, ref Ref, limit int) ([]OutboxEvidence, error)
}

// InboxEvidenceReader lists redacted inbox receipts for event ids.
type InboxEvidenceReader interface {
	ListInboxByEventIDs(ctx context.Context, tenantID string, eventIDs []string) ([]InboxEvidence, error)
}

// DeadLetterEvidenceReader lists redacted dead letters for one entity.
type DeadLetterEvidenceReader interface {
	ListDeadLettersByEntity(ctx context.Context, tenantID string, ref Ref, limit int) ([]DeadLetterEvidence, error)
}

// SagaEvidenceReader lists redacted saga runs started for an entity business key.
type SagaEvidenceReader interface {
	ListSagaRunsByEntity(ctx context.Context, tenantID string, ref Ref, limit int) ([]SagaRunEvidence, error)
}

// EvidenceStore is implemented by the canonical module operations store so
// the timeline mounts wherever scheduled jobs already run. Modules never
// implement this contract themselves.
type EvidenceStore interface {
	OutboxEvidenceReader
	InboxEvidenceReader
	DeadLetterEvidenceReader
}

// TimelineQuery carries server-derived tenant authority plus the entity under
// inspection. Tenant identifiers are never accepted from request payloads.
type TimelineQuery struct {
	TenantID   string
	EntityType string
	EntityID   string
	Limit      int
}

// Service is the read-only timeline use-case boundary. It performs no writes
// and owns no tables; HTTP handlers call this service only.
type Service struct {
	outbox      OutboxEvidenceReader
	inbox       InboxEvidenceReader
	deadLetters DeadLetterEvidenceReader
	sagas       SagaEvidenceReader
}

// NewService builds the timeline service. Readers are optional except the
// outbox reader: outbox evidence is the minimum "stuck" signal.
func NewService(outbox OutboxEvidenceReader, inbox InboxEvidenceReader, deadLetters DeadLetterEvidenceReader, sagas SagaEvidenceReader) (*Service, error) {
	if outbox == nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "outbox evidence reader is required", nil)
	}
	return &Service{outbox: outbox, inbox: inbox, deadLetters: deadLetters, sagas: sagas}, nil
}

// Timeline returns the redacted entity timeline newest last. Scope comes
// from context via TenantIDFromContext, falling back to an explicit
// TimelineQuery.TenantID supplied by the caller (unscoped OSS default).
func (s *Service) Timeline(ctx context.Context, query TimelineQuery) ([]TimelineEvent, error) {
	id, ok := TenantIDFromContext(ctx)
	if !ok || strings.TrimSpace(id) == "" {
		id = strings.TrimSpace(query.TenantID)
		ok = id != ""
	}
	if !ok || strings.TrimSpace(id) == "" {
		return nil, baseerrors.New(baseerrors.KindValidation, "authenticated tenant is required", nil)
	}
	query.TenantID = strings.TrimSpace(id)
	ref := Ref{EntityType: strings.TrimSpace(query.EntityType), EntityID: strings.TrimSpace(query.EntityID)}
	if ref.EntityType == "" || ref.EntityID == "" {
		return nil, baseerrors.New(baseerrors.KindValidation, "entity_type and entity_id are required", nil)
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit < 1 || limit > 200 {
		return nil, baseerrors.New(baseerrors.KindValidation, "limit must be between 1 and 200", nil)
	}
	outboxRows, err := s.outbox.ListOutboxByEntity(ctx, query.TenantID, ref, limit)
	if err != nil {
		return nil, err
	}
	eventIDs := make([]string, 0, len(outboxRows))
	for _, row := range outboxRows {
		if row.EventID != "" {
			eventIDs = append(eventIDs, row.EventID)
		}
	}
	var inboxRows []InboxEvidence
	if s.inbox != nil && len(eventIDs) > 0 {
		inboxRows, err = s.inbox.ListInboxByEventIDs(ctx, query.TenantID, eventIDs)
		if err != nil {
			return nil, err
		}
	}
	var deadRows []DeadLetterEvidence
	if s.deadLetters != nil {
		deadRows, err = s.deadLetters.ListDeadLettersByEntity(ctx, query.TenantID, ref, limit)
		if err != nil {
			return nil, err
		}
	}
	var sagaRows []SagaRunEvidence
	if s.sagas != nil {
		sagaRows, err = s.sagas.ListSagaRunsByEntity(ctx, query.TenantID, ref, limit)
		if err != nil {
			return nil, err
		}
	}
	return BuildTimeline(outboxRows, inboxRows, deadRows, sagaRows), nil
}

// BuildTimeline merges redacted evidence into one time-ordered view. It is
// pure and side-effect free so conformance tests run without a database.
func BuildTimeline(outbox []OutboxEvidence, inbox []InboxEvidence, dead []DeadLetterEvidence, sagas []SagaRunEvidence) []TimelineEvent {
	events := make([]TimelineEvent, 0, len(outbox)+len(inbox)+len(dead)+len(sagas))
	for _, row := range outbox {
		events = append(events, TimelineEvent{
			OccurredAt:       coalesceTime(row.PublishedAt, row.CreatedAt),
			Kind:             EvidenceOutbox,
			Status:           row.Status,
			MessageID:        row.EventID,
			MessageType:      row.EventType,
			ExecutionKind:    row.ExecutionKind,
			JobID:            row.JobID,
			WorkflowID:       row.WorkflowID,
			ExecutionID:      row.ExecutionID,
			ExecutionAttempt: row.ExecutionAttempt,
			EntityLinks:      row.EntityLinks,
			Attempt:          row.Attempts,
			CorrelationID:    row.CorrelationID,
			Detail:           outboxDetail(row),
		})
	}
	for _, row := range inbox {
		events = append(events, TimelineEvent{
			OccurredAt:  coalesceTime(row.ProcessedAt, row.ReceivedAt),
			Kind:        EvidenceInbox,
			Status:      row.Status,
			MessageID:   row.EventID,
			MessageType: row.EventType,
		})
	}
	for _, row := range dead {
		events = append(events, TimelineEvent{
			OccurredAt:       row.CreatedAt,
			Kind:             EvidenceDeadLetter,
			Status:           "dead_lettered",
			MessageID:        row.EventID,
			MessageType:      row.EventType,
			ExecutionKind:    row.ExecutionKind,
			JobID:            row.JobID,
			WorkflowID:       row.WorkflowID,
			ExecutionID:      row.ExecutionID,
			ExecutionAttempt: row.ExecutionAttempt,
			EntityLinks:      row.EntityLinks,
			Detail:           fmt.Sprintf("queue family %s holds terminal evidence; replay is an explicit authorized operation", row.Group),
		})
	}
	for _, row := range sagas {
		events = append(events, TimelineEvent{
			OccurredAt:    row.UpdatedAt,
			Kind:          EvidenceSagaRun,
			Status:        row.Status,
			Step:          fmt.Sprintf("%s v%d", row.Definition, row.Version),
			MessageID:     row.RunID,
			ExecutionKind: ExecutionKindSagaRun,
			WorkflowID:    fmt.Sprintf("%s@%d", row.Definition, row.Version),
			ExecutionID:   row.RunID,
			EntityLinks:   row.EntityLinks,
			ErrorCode:     row.ErrorCode,
			Detail:        fmt.Sprintf("saga run %s", row.RunID),
		})
	}
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].OccurredAt.Equal(events[j].OccurredAt) {
			return string(events[i].Kind) < string(events[j].Kind)
		}
		return events[i].OccurredAt.Before(events[j].OccurredAt)
	})
	return events
}

func outboxDetail(row OutboxEvidence) string {
	switch row.Status {
	case "pending", "publishing":
		return fmt.Sprintf("outbox %s awaits the unified worker; available at %s", row.OutboxID, row.AvailableAt.UTC().Format(time.RFC3339))
	case "failed":
		return fmt.Sprintf("outbox %s delivery failed after %d attempts; provider retry or dead-letter handling applies", row.OutboxID, row.Attempts)
	case "dead_lettered":
		return fmt.Sprintf("outbox %s is terminal; replay is an explicit authorized operation", row.OutboxID)
	default:
		return fmt.Sprintf("outbox %s", row.OutboxID)
	}
}

func coalesceTime(preferred *time.Time, fallback time.Time) time.Time {
	if preferred != nil && !preferred.IsZero() {
		return *preferred
	}
	return fallback
}
