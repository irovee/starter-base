package entityflow

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
)

// newUUIDv7 generates one RFC 9562 UUIDv7 locally so the OSS contract does
// not import the identity package. The algorithm mirrors identity.NewUUIDv7At:
// 48-bit Unix millisecond timestamp plus cryptographically secure entropy.
func newUUIDv7(now time.Time, entropy io.Reader) (uuid.UUID, error) {
	if entropy == nil {
		return uuid.Nil, baseerrors.New(baseerrors.KindValidation, "entropy reader is required", nil)
	}
	millis := now.UTC().UnixMilli()
	if millis < 0 || uint64(millis) > 0x0000ffffffffffff {
		return uuid.Nil, baseerrors.New(baseerrors.KindValidation, "timestamp is outside UUIDv7 range", nil)
	}
	var id uuid.UUID
	if _, err := io.ReadFull(entropy, id[:]); err != nil {
		return uuid.Nil, baseerrors.New(baseerrors.KindValidation, "read UUIDv7 entropy", err)
	}
	var timestamp [8]byte
	binary.BigEndian.PutUint64(timestamp[:], uint64(millis))
	copy(id[0:6], timestamp[2:8])
	id[6] = (id[6] & 0x0f) | 0x70
	id[8] = (id[8] & 0x3f) | 0x80
	return id, nil
}

// parseScopeID accepts only canonical lowercase RFC 9562 UUIDv7 scope values.
// It mirrors the tenant.Parse contract without importing the tenant package;
// tenant-bound callers should use the EE wrapper for canonical tenant parsing.
func parseScopeID(value string) error {
	id, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		return err
	}
	if id.Version() != 7 {
		return baseerrors.New(baseerrors.KindValidation, "scope UUID version is not 7", nil)
	}
	if id.Variant() != uuid.RFC4122 {
		return baseerrors.New(baseerrors.KindValidation, "scope UUID variant is not RFC 4122", nil)
	}
	if id.String() != strings.TrimSpace(value) {
		return baseerrors.New(baseerrors.KindValidation, "scope UUID must use canonical lowercase representation", nil)
	}
	return nil
}

// Metadata keys carrying entityflow routing identity inside
// events.Envelope.Metadata. Exactly one documented shape is accepted;
// key guessing or alternate shapes are rejected.
const (
	MetadataEntityType       = "entityflow.entity_type"
	MetadataEntityID         = "entityflow.entity_id"
	MetadataExecutionKind    = "entityflow.execution_kind"
	MetadataJobID            = "entityflow.job_id"
	MetadataExecutionAttempt = "entityflow.execution_attempt"
	MetadataWorkflowID       = "entityflow.workflow_id"
	MetadataExecutionID      = "entityflow.execution_id"
	MetadataRelated          = "entityflow.related_entities"
	MetadataHeaders          = "entityflow.headers"

	ExecutionKindWorkflow     = "workflow"
	ExecutionKindSagaStep     = "saga_step"
	ExecutionKindSagaRun      = "saga_run"
	ExecutionKindScheduledJob = "scheduled_job"
)

// Ref identifies one business entity independently of its storage schema.
type Ref struct {
	EntityType string `json:"entity_type"`
	EntityID   string `json:"entity_id"`
}

// EntityLink is an explicit relation from the message's primary entity to
// another tenant-owned entity. It is routing evidence only; it never grants
// access to the related record.
type EntityLink struct {
	EntityType string `json:"entity_type"`
	EntityID   string `json:"entity_id"`
	Relation   string `json:"relation,omitempty"`
}

// Execution identifies a saga, workflow or scheduled job execution which
// emitted a message. Values are opaque references and are not authority.
type Execution struct {
	Kind        string
	JobID       string
	WorkflowID  string
	ExecutionID string
	Attempt     int
}

type executionContextKey struct{}
type entityLinksContextKey struct{}

// WithExecution binds explicit workflow/execution references to outbound
// messages in one handler context. Tenant authority remains in auth context.
func WithExecution(ctx context.Context, execution Execution) context.Context {
	return context.WithValue(ctx, executionContextKey{}, execution)
}

// WithEntityLinks binds exact entity references owned by the current saga or
// workflow step. Gateways copy these references into emitted events; they do
// not grant access to the linked records.
func WithEntityLinks(ctx context.Context, links []EntityLink) context.Context {
	return context.WithValue(ctx, entityLinksContextKey{}, append([]EntityLink(nil), links...))
}

// EntityLinksFromContext returns a copy of explicitly bound lineage links.
func EntityLinksFromContext(ctx context.Context) []EntityLink {
	links, _ := ctx.Value(entityLinksContextKey{}).([]EntityLink)
	return append([]EntityLink(nil), links...)
}

// WithJobExecution binds one canonical Base scheduler job/run identity.
func WithJobExecution(ctx context.Context, lease moduleops.JobLease) context.Context {
	return WithExecution(ctx, Execution{Kind: ExecutionKindScheduledJob, JobID: lease.JobID, WorkflowID: lease.JobKey, ExecutionID: lease.RunID, Attempt: lease.Attempt})
}

// ExecutionFromContext returns the explicit execution references bound by a
// saga or scheduled handler.
func ExecutionFromContext(ctx context.Context) (Execution, bool) {
	execution, ok := ctx.Value(executionContextKey{}).(Execution)
	if ok && (strings.TrimSpace(execution.WorkflowID) != "" || strings.TrimSpace(execution.ExecutionID) != "") {
		return execution, true
	}
	job, ok := moduleops.JobExecutionFromContext(ctx)
	if !ok {
		return Execution{}, false
	}
	return Execution{Kind: ExecutionKindScheduledJob, JobID: job.JobID, WorkflowID: job.JobKey, ExecutionID: job.RunID, Attempt: job.Attempt}, true
}

// ValidateEntityLinks validates a bounded, duplicate-free set of explicit
// related entities. It deliberately does not resolve ownership by reading a
// payload or another module's database.
func ValidateEntityLinks(links []EntityLink) error {
	if len(links) > 64 {
		return baseerrors.New(baseerrors.KindValidation, "at most 64 related entity links are allowed", nil)
	}
	seen := make(map[string]struct{}, len(links))
	for _, link := range links {
		entityType := strings.TrimSpace(link.EntityType)
		entityID := strings.TrimSpace(link.EntityID)
		relation := strings.TrimSpace(link.Relation)
		if entityType == "" || len(entityType) > 160 || entityID == "" || len(entityID) > 200 || len(relation) > 80 {
			return baseerrors.New(baseerrors.KindValidation, "related entity link requires bounded entity_type and entity_id", nil)
		}
		key := entityType + "\x00" + entityID + "\x00" + relation
		if _, ok := seen[key]; ok {
			return baseerrors.New(baseerrors.KindValidation, "duplicate related entity link", nil)
		}
		seen[key] = struct{}{}
	}
	return nil
}

// DecodeEntityLinks strictly decodes one documented JSON array shape.
func DecodeEntityLinks(raw []byte) ([]EntityLink, error) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var links []EntityLink
	if err := decoder.Decode(&links); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, baseerrors.New(baseerrors.KindValidation, "related entity links must contain one JSON value", nil)
		}
		return nil, err
	}
	if err := ValidateEntityLinks(links); err != nil {
		return nil, err
	}
	return links, nil
}

// MetadataForEntityLinks maps an explicit primary reference and related links
// to the only supported EntityFlow envelope metadata shape.
func MetadataForEntityLinks(links []EntityLink, execution Execution) (map[string]any, error) {
	if err := ValidateEntityLinks(links); err != nil {
		return nil, err
	}
	if len(links) == 0 {
		return nil, nil
	}
	for _, related := range links[1:] {
		if strings.TrimSpace(related.EntityType) == strings.TrimSpace(links[0].EntityType) && strings.TrimSpace(related.EntityID) == strings.TrimSpace(links[0].EntityID) {
			return nil, baseerrors.New(baseerrors.KindValidation, "primary entity must not be repeated as a related entity", nil)
		}
	}
	metadata := map[string]any{
		MetadataEntityType:       strings.TrimSpace(links[0].EntityType),
		MetadataEntityID:         strings.TrimSpace(links[0].EntityID),
		MetadataExecutionKind:    strings.TrimSpace(execution.Kind),
		MetadataJobID:            strings.TrimSpace(execution.JobID),
		MetadataExecutionAttempt: execution.Attempt,
		MetadataWorkflowID:       strings.TrimSpace(execution.WorkflowID),
		MetadataExecutionID:      strings.TrimSpace(execution.ExecutionID),
	}
	if len(links) > 1 {
		related := append([]EntityLink(nil), links[1:]...)
		if err := ValidateEntityLinks(related); err != nil {
			return nil, err
		}
		metadata[MetadataRelated] = related
	}
	return metadata, nil
}

// SagaBusinessKey returns a stable aggregate identifier when an outbox
// transport requires one. Entity timeline joins use persisted EntityLinks and
// never parse or infer from this string.
func SagaBusinessKey(ref Ref) string {
	return ref.EntityType + "/" + ref.EntityID
}

// Message is the canonical transport-neutral envelope. Outbox rows, SQS/SNS
// messages, and future transports map to and from this contract. Payload
// must be a JSON object; transport adapters never accept opaque blobs.
type Message struct {
	ID               string            `json:"id"`
	TenantID         string            `json:"tenant_id"`
	EntityType       string            `json:"entity_type"`
	EntityID         string            `json:"entity_id"`
	ExecutionKind    string            `json:"execution_kind,omitempty"`
	JobID            string            `json:"job_id,omitempty"`
	WorkflowID       string            `json:"workflow_id"`
	ExecutionID      string            `json:"execution_id"`
	ExecutionAttempt int               `json:"execution_attempt,omitempty"`
	Type             string            `json:"type"`
	Version          int               `json:"version"`
	CorrelationID    string            `json:"correlation_id,omitempty"`
	CausationID      string            `json:"causation_id,omitempty"`
	Related          []EntityLink      `json:"related_entities,omitempty"`
	Payload          []byte            `json:"payload,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
	Headers          map[string]string `json:"headers,omitempty"`
}

// NewMessageID returns a new RFC 9562 UUIDv7 message identifier.
func NewMessageID() string {
	id, err := newUUIDv7(time.Now().UTC(), rand.Reader)
	if err != nil {
		panic(err)
	}
	return id.String()
}

// Validate checks the message fields required for routing and timeline
// correlation. TenantID must be a canonical UUIDv7; entity-owned messages
// are always tenant-scoped.
func (m Message) Validate() error {
	if strings.TrimSpace(m.ID) == "" {
		return baseerrors.New(baseerrors.KindValidation, "message id is required", nil)
	}
	if err := parseScopeID(m.TenantID); err != nil {
		return baseerrors.New(baseerrors.KindValidation, "tenant_id must be a canonical UUIDv7", err)
	}
	if strings.TrimSpace(m.EntityType) == "" {
		return baseerrors.New(baseerrors.KindValidation, "entity_type is required", nil)
	}
	if strings.TrimSpace(m.EntityID) == "" {
		return baseerrors.New(baseerrors.KindValidation, "entity_id is required", nil)
	}
	if strings.TrimSpace(m.Type) == "" {
		return baseerrors.New(baseerrors.KindValidation, "message type is required", nil)
	}
	if strings.Count(m.Type, ".") < 2 {
		return baseerrors.New(baseerrors.KindValidation, "message type must use <module>.<resource>.<action>", nil)
	}
	if m.ExecutionKind != "" && m.ExecutionKind != ExecutionKindScheduledJob && m.ExecutionKind != ExecutionKindSagaStep && m.ExecutionKind != ExecutionKindSagaRun && m.ExecutionKind != ExecutionKindWorkflow {
		return baseerrors.New(baseerrors.KindValidation, "unsupported entityflow execution kind", nil)
	}
	if m.ExecutionAttempt < 0 {
		return baseerrors.New(baseerrors.KindValidation, "entityflow execution attempt must not be negative", nil)
	}
	if err := ValidateEntityLinks(m.Related); err != nil {
		return err
	}
	for _, link := range m.Related {
		if strings.TrimSpace(link.EntityType) == strings.TrimSpace(m.EntityType) && strings.TrimSpace(link.EntityID) == strings.TrimSpace(m.EntityID) {
			return baseerrors.New(baseerrors.KindValidation, "primary entity must not be repeated as a related entity", nil)
		}
	}
	if m.Version <= 0 {
		return baseerrors.New(baseerrors.KindValidation, "version must be positive", nil)
	}
	if len(m.Payload) > 0 && !isJSONObject(m.Payload) {
		return baseerrors.New(baseerrors.KindValidation, "payload must be a JSON object", nil)
	}
	return nil
}

func isJSONObject(raw []byte) bool {
	var probe map[string]any
	if err := json.Unmarshal(raw, &probe); err != nil {
		return false
	}
	return true
}

// ToEnvelope maps the canonical message onto the single Base event envelope.
// Entity routing identity travels in envelope metadata under the documented
// entityflow keys; business payload travels in envelope data.
func (m Message) ToEnvelope(sourceModule, actorUserID string) (events.Envelope, error) {
	if err := m.Validate(); err != nil {
		return events.Envelope{}, err
	}
	if strings.TrimSpace(sourceModule) == "" {
		return events.Envelope{}, baseerrors.New(baseerrors.KindValidation, "source module is required", nil)
	}
	var data map[string]any
	if len(m.Payload) > 0 {
		if err := json.Unmarshal(m.Payload, &data); err != nil {
			return events.Envelope{}, baseerrors.New(baseerrors.KindValidation, "payload must be a JSON object", err)
		}
	}
	links := make([]EntityLink, 0, len(m.Related)+1)
	links = append(links, EntityLink{EntityType: m.EntityType, EntityID: m.EntityID})
	links = append(links, m.Related...)
	metadata, err := MetadataForEntityLinks(links, Execution{Kind: m.ExecutionKind, JobID: m.JobID, WorkflowID: m.WorkflowID, ExecutionID: m.ExecutionID, Attempt: m.ExecutionAttempt})
	if err != nil {
		return events.Envelope{}, err
	}
	if len(m.Headers) > 0 {
		headers := make(map[string]string, len(m.Headers))
		for key, value := range m.Headers {
			headers[key] = value
		}
		metadata[MetadataHeaders] = headers
	}
	createdAt := m.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	return events.Envelope{
		EventID:       strings.TrimSpace(m.ID),
		EventType:     strings.TrimSpace(m.Type),
		Version:       m.Version,
		OccurredAt:    createdAt.UTC(),
		TenantID:      strings.TrimSpace(m.TenantID),
		ActorUserID:   strings.TrimSpace(actorUserID),
		CorrelationID: strings.TrimSpace(m.CorrelationID),
		CausationID:   strings.TrimSpace(m.CausationID),
		SourceModule:  strings.TrimSpace(sourceModule),
		Data:          data,
		Metadata:      metadata,
	}, nil
}

// FromEnvelope projects an envelope produced through a Gateway back onto the
// canonical message. Envelopes missing the documented entityflow metadata are
// rejected: the timeline never infers entity identity from payloads.
func FromEnvelope(envelope events.Envelope) (Message, error) {
	if err := envelope.Validate(); err != nil {
		return Message{}, err
	}
	metadata := envelope.Metadata
	if metadata == nil {
		return Message{}, baseerrors.New(baseerrors.KindValidation, "envelope is missing entityflow metadata", nil)
	}
	entityType, _ := metadata[MetadataEntityType].(string)
	entityID, _ := metadata[MetadataEntityID].(string)
	if strings.TrimSpace(entityType) == "" || strings.TrimSpace(entityID) == "" {
		return Message{}, baseerrors.New(baseerrors.KindValidation, "envelope is missing entityflow entity identity", nil)
	}
	workflowID, _ := metadata[MetadataWorkflowID].(string)
	executionID, _ := metadata[MetadataExecutionID].(string)
	executionKind := ""
	if rawExecutionKind, ok := metadata[MetadataExecutionKind]; ok {
		var valid bool
		executionKind, valid = rawExecutionKind.(string)
		if !valid {
			return Message{}, baseerrors.New(baseerrors.KindValidation, "envelope entityflow execution kind is invalid", nil)
		}
	}
	jobID := ""
	if rawJobID, ok := metadata[MetadataJobID]; ok {
		var valid bool
		jobID, valid = rawJobID.(string)
		if !valid {
			return Message{}, baseerrors.New(baseerrors.KindValidation, "envelope entityflow job ID is invalid", nil)
		}
	}
	executionAttempt := 0
	if rawAttempt, ok := metadata[MetadataExecutionAttempt]; ok {
		switch attempt := rawAttempt.(type) {
		case int:
			executionAttempt = attempt
		case int32:
			executionAttempt = int(attempt)
		case int64:
			executionAttempt = int(attempt)
		case float64:
			if attempt < 0 || attempt != float64(int(attempt)) {
				return Message{}, baseerrors.New(baseerrors.KindValidation, "envelope entityflow execution attempt is invalid", nil)
			}
			executionAttempt = int(attempt)
		default:
			return Message{}, baseerrors.New(baseerrors.KindValidation, "envelope entityflow execution attempt is invalid", nil)
		}
	}
	if executionAttempt < 0 {
		return Message{}, baseerrors.New(baseerrors.KindValidation, "envelope entityflow execution attempt is invalid", nil)
	}
	var related []EntityLink
	if rawRelated, ok := metadata[MetadataRelated]; ok && rawRelated != nil {
		encoded, err := json.Marshal(rawRelated)
		if err != nil {
			return Message{}, baseerrors.New(baseerrors.KindValidation, "envelope entityflow related entities are invalid", err)
		}
		related, err = DecodeEntityLinks(encoded)
		if err != nil {
			return Message{}, baseerrors.New(baseerrors.KindValidation, "envelope entityflow related entities are invalid", err)
		}
	}
	var payload []byte
	if envelope.Data != nil {
		raw, err := json.Marshal(envelope.Data)
		if err != nil {
			return Message{}, baseerrors.New(baseerrors.KindValidation, "envelope data must be a JSON object", err)
		}
		payload = raw
	}
	var headers map[string]string
	if rawHeaders, ok := metadata[MetadataHeaders]; ok && rawHeaders != nil {
		encoded, err := json.Marshal(rawHeaders)
		if err != nil {
			return Message{}, baseerrors.New(baseerrors.KindValidation, "envelope entityflow headers are invalid", err)
		}
		if err := json.Unmarshal(encoded, &headers); err != nil {
			return Message{}, baseerrors.New(baseerrors.KindValidation, "envelope entityflow headers are invalid", err)
		}
	}
	message := Message{
		ID:               envelope.EventID,
		TenantID:         envelope.TenantID,
		EntityType:       entityType,
		EntityID:         entityID,
		WorkflowID:       workflowID,
		ExecutionID:      executionID,
		ExecutionKind:    executionKind,
		JobID:            jobID,
		ExecutionAttempt: executionAttempt,
		Related:          related,
		Type:             envelope.EventType,
		Version:          envelope.Version,
		CorrelationID:    envelope.CorrelationID,
		CausationID:      envelope.CausationID,
		Payload:          payload,
		CreatedAt:        envelope.OccurredAt,
		Headers:          headers,
	}
	if err := message.Validate(); err != nil {
		return Message{}, err
	}
	return message, nil
}

// Ref returns the entity reference carried by the message.
func (m Message) Ref() Ref {
	return Ref{EntityType: m.EntityType, EntityID: m.EntityID}
}
