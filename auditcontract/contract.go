package auditcontract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/irovee/starter-base/events"
)

const (
	EventType = "audit.event.recorded"
	Version   = 1
)

type Category string

const (
	CategoryData        Category = "data"
	CategorySecurity    Category = "security"
	CategoryAccess      Category = "access"
	CategoryWorkflow    Category = "workflow"
	CategorySystem      Category = "system"
	CategoryIntegration Category = "integration"
)

type ActorType string

const (
	ActorUser      ActorType = "user"
	ActorService   ActorType = "service"
	ActorSystem    ActorType = "system"
	ActorAnonymous ActorType = "anonymous"
)

type Outcome string

const (
	OutcomeSuccess Outcome = "success"
	OutcomeDenied  Outcome = "denied"
	OutcomeFailure Outcome = "failure"
)

// Definition declares which successful operations emit audit events.
// Changed fields contain field names only; values never enter the audit contract.
type Definition struct {
	Enabled              bool
	Category             Category
	Resource             string
	Actions              []string
	IncludeChangedFields bool
}

type Actor struct {
	Type  ActorType `json:"type"`
	ID    string    `json:"id,omitempty"`
	Label string    `json:"label,omitempty"`
}

type Record struct {
	EventID       string            `json:"event_id"`
	OccurredAt    time.Time         `json:"occurred_at"`
	TenantID      string            `json:"tenant_id,omitempty"`
	SourceModule  string            `json:"source_module"`
	Actor         Actor             `json:"actor"`
	Category      Category          `json:"category"`
	Action        string            `json:"action"`
	Resource      string            `json:"resource"`
	ResourceID    string            `json:"resource_id,omitempty"`
	RequestID     string            `json:"request_id,omitempty"`
	CorrelationID string            `json:"correlation_id,omitempty"`
	Outcome       Outcome           `json:"outcome"`
	ChangedFields []string          `json:"changed_fields,omitempty"`
	Attributes    map[string]string `json:"attributes,omitempty"`
}

func ValidateDefinition(def Definition) error {
	if !def.Enabled {
		return nil
	}
	if !validCategory(def.Category) {
		return fmt.Errorf("audit category is invalid: %q", def.Category)
	}
	if strings.TrimSpace(def.Resource) == "" {
		return fmt.Errorf("audit resource is required")
	}
	if len(def.Actions) == 0 {
		return fmt.Errorf("audit actions are required")
	}
	seen := make(map[string]struct{}, len(def.Actions))
	for _, action := range def.Actions {
		action = strings.TrimSpace(action)
		if action == "" {
			return fmt.Errorf("audit action is required")
		}
		if _, ok := seen[action]; ok {
			return fmt.Errorf("duplicate audit action: %s", action)
		}
		seen[action] = struct{}{}
	}
	return nil
}

func Validate(record Record) error {
	if strings.TrimSpace(record.EventID) == "" {
		return fmt.Errorf("audit event_id is required")
	}
	if record.OccurredAt.IsZero() {
		return fmt.Errorf("audit occurred_at is required")
	}
	if strings.TrimSpace(record.SourceModule) == "" {
		return fmt.Errorf("audit source_module is required")
	}
	if !validActorType(record.Actor.Type) {
		return fmt.Errorf("audit actor type is invalid: %q", record.Actor.Type)
	}
	if !validCategory(record.Category) {
		return fmt.Errorf("audit category is invalid: %q", record.Category)
	}
	if strings.TrimSpace(record.Action) == "" {
		return fmt.Errorf("audit action is required")
	}
	if strings.TrimSpace(record.Resource) == "" {
		return fmt.Errorf("audit resource is required")
	}
	if !validOutcome(record.Outcome) {
		return fmt.Errorf("audit outcome is invalid: %q", record.Outcome)
	}
	for _, field := range record.ChangedFields {
		if strings.TrimSpace(field) == "" {
			return fmt.Errorf("audit changed field is empty")
		}
	}
	for key := range record.Attributes {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("audit attribute key is empty")
		}
	}
	return nil
}

func Normalize(record Record) Record {
	record.ChangedFields = normalizedStrings(record.ChangedFields)
	return record
}

func Envelope(record Record) (events.Envelope, error) {
	record = Normalize(record)
	if err := Validate(record); err != nil {
		return events.Envelope{}, err
	}
	data, err := recordData(record)
	if err != nil {
		return events.Envelope{}, fmt.Errorf("encode audit event: %w", err)
	}
	return events.Envelope{
		EventID:      record.EventID,
		EventType:    EventType,
		Version:      Version,
		OccurredAt:   record.OccurredAt,
		TenantID:     record.TenantID,
		ActorUserID:  actorUserID(record.Actor),
		RequestID:    record.RequestID,
		SourceModule: record.SourceModule,
		Data:         data,
		Metadata: map[string]any{
			"correlation_id": record.CorrelationID,
		},
	}, nil
}

// RecordFromEnvelope decodes the one supported audit event payload shape.
// Unknown fields and envelope/payload identity mismatches fail closed.
func RecordFromEnvelope(event events.Envelope) (Record, error) {
	if event.EventType != EventType {
		return Record{}, fmt.Errorf("unexpected audit event type %q", event.EventType)
	}
	if event.Version != Version {
		return Record{}, fmt.Errorf("unsupported audit event version %d", event.Version)
	}
	payload, err := json.Marshal(event.Data)
	if err != nil {
		return Record{}, fmt.Errorf("encode audit payload: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var record Record
	if err := decoder.Decode(&record); err != nil {
		return Record{}, fmt.Errorf("decode audit payload: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return Record{}, errors.New("decode audit payload: trailing JSON value")
	}
	record = Normalize(record)
	if err := Validate(record); err != nil {
		return Record{}, err
	}
	if event.EventID != record.EventID || event.TenantID != record.TenantID || event.SourceModule != record.SourceModule {
		return Record{}, errors.New("audit envelope identity does not match payload")
	}
	return record, nil
}

func recordData(record Record) (map[string]any, error) {
	payload, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	var data map[string]any
	if err := json.Unmarshal(payload, &data); err != nil {
		return nil, err
	}
	return data, nil
}

func actorUserID(actor Actor) string {
	if actor.Type == ActorUser {
		return actor.ID
	}
	return ""
}

func normalizedStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func validCategory(value Category) bool {
	switch value {
	case CategoryData, CategorySecurity, CategoryAccess, CategoryWorkflow, CategorySystem, CategoryIntegration:
		return true
	default:
		return false
	}
}

func validActorType(value ActorType) bool {
	switch value {
	case ActorUser, ActorService, ActorSystem, ActorAnonymous:
		return true
	default:
		return false
	}
}

func validOutcome(value Outcome) bool {
	switch value {
	case OutcomeSuccess, OutcomeDenied, OutcomeFailure:
		return true
	default:
		return false
	}
}
