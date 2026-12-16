package entityflow

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	baseerrors "github.com/irovee/starter-base/errors"
)

// OutboxMapping describes how an existing customer outbox table projects onto
// the canonical Message. Tables are never rewritten to adopt EntityFlow; the
// adapter reads the existing schema into the canonical contract.
type OutboxMapping struct {
	// IDColumn is the existing primary-key column carrying the message id.
	IDColumn string
	// TenantIDColumn carries the tenant identity (canonical UUIDv7 string).
	TenantIDColumn string
	// EntityTypeColumn and EntityIDColumn carry entity identity. When the
	// existing table has no entity columns, EntityTypeFallback supplies a
	// fixed entity type and EntityIDColumn still selects the row identity.
	EntityTypeColumn   string
	EntityTypeFallback string
	EntityIDColumn     string
	// TypeColumn and VersionColumn carry the message type and version.
	TypeColumn    string
	VersionColumn string
	// PayloadColumn carries a JSON-object payload. JSON text is accepted;
	// non-object payloads fail closed.
	PayloadColumn string
	// CreatedAtColumn carries the creation timestamp.
	CreatedAtColumn string
	// CorrelationColumn and CausationColumn optionally carry correlation.
	CorrelationColumn     string
	CausationColumn       string
	RelatedEntitiesColumn string
	// ExecutionKind, WorkflowID and ExecutionID optionally stamp lineage when
	// the existing table has no such columns.
	ExecutionKind string
	WorkflowID    string
	ExecutionID   string
}

// ExistingRow is one row read from an existing outbox table, keyed by the
// table's own column names.
type ExistingRow map[string]any

// ProjectRow maps one existing outbox row onto the canonical Message using
// exactly the declared mapping. Missing required columns and type mismatches
// fail closed; no key guessing or envelope-shape fallback is performed.
func (m OutboxMapping) ProjectRow(row ExistingRow) (Message, error) {
	if err := m.validate(); err != nil {
		return Message{}, err
	}
	message := Message{
		ID:            strings.TrimSpace(stringValue(row[m.IDColumn])),
		TenantID:      strings.TrimSpace(stringValue(row[m.TenantIDColumn])),
		EntityType:    strings.TrimSpace(m.EntityTypeFallback),
		ExecutionKind: m.ExecutionKind,
		WorkflowID:    m.WorkflowID,
		ExecutionID:   m.ExecutionID,
	}
	if m.EntityTypeColumn != "" {
		message.EntityType = strings.TrimSpace(stringValue(row[m.EntityTypeColumn]))
	}
	message.EntityID = strings.TrimSpace(stringValue(row[m.EntityIDColumn]))
	message.Type = strings.TrimSpace(stringValue(row[m.TypeColumn]))
	message.Version = intValue(row[m.VersionColumn], 1)
	if m.CorrelationColumn != "" {
		message.CorrelationID = strings.TrimSpace(stringValue(row[m.CorrelationColumn]))
	}
	if m.CausationColumn != "" {
		message.CausationID = strings.TrimSpace(stringValue(row[m.CausationColumn]))
	}
	if m.RelatedEntitiesColumn != "" {
		raw, err := jsonValueBytes(row[m.RelatedEntitiesColumn])
		if err != nil {
			return Message{}, baseerrors.New(baseerrors.KindValidation, "existing outbox related entities must be a JSON array", err)
		}
		if len(raw) > 0 {
			message.Related, err = DecodeEntityLinks(raw)
			if err != nil {
				return Message{}, baseerrors.New(baseerrors.KindValidation, "existing outbox related entities must be a JSON array", err)
			}
		}
	}
	if m.PayloadColumn != "" {
		payload, err := payloadBytes(row[m.PayloadColumn])
		if err != nil {
			return Message{}, baseerrors.New(baseerrors.KindValidation, "existing outbox payload must be a JSON object", err)
		}
		message.Payload = payload
	}
	if m.CreatedAtColumn != "" {
		if createdAt, ok := timeValue(row[m.CreatedAtColumn]); ok {
			message.CreatedAt = createdAt.UTC()
		}
	}
	if err := message.Validate(); err != nil {
		return Message{}, err
	}
	return message, nil
}

func (m OutboxMapping) validate() error {
	for name, value := range map[string]string{
		"id column": m.IDColumn, "tenant column": m.TenantIDColumn,
		"entity id column": m.EntityIDColumn, "type column": m.TypeColumn,
	} {
		if strings.TrimSpace(value) == "" {
			return baseerrors.New(baseerrors.KindValidation, fmt.Sprintf("outbox mapping %s is required", name), nil)
		}
	}
	if strings.TrimSpace(m.EntityTypeColumn) == "" && strings.TrimSpace(m.EntityTypeFallback) == "" {
		return baseerrors.New(baseerrors.KindValidation, "outbox mapping requires an entity type column or fallback", nil)
	}
	return nil
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case []byte:
		return string(typed)
	case fmt.Stringer:
		return typed.String()
	default:
		return fmt.Sprintf("%v", typed)
	}
}

func intValue(value any, fallback int) int {
	switch typed := value.(type) {
	case nil:
		return fallback
	case int:
		return typed
	case int32:
		return int(typed)
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return int(parsed)
		}
		return fallback
	default:
		return fallback
	}
}

func payloadBytes(value any) ([]byte, error) {
	if value == nil {
		return nil, nil
	}
	var raw []byte
	switch typed := value.(type) {
	case []byte:
		raw = typed
	case string:
		raw = []byte(typed)
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return nil, err
		}
		raw = encoded
	}
	if len(bytesTrimSpace(raw)) == 0 {
		return nil, nil
	}
	var probe map[string]any
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, err
	}
	return raw, nil
}

func jsonValueBytes(value any) ([]byte, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case []byte:
		return typed, nil
	case string:
		return []byte(typed), nil
	default:
		return json.Marshal(typed)
	}
}

func bytesTrimSpace(raw []byte) []byte {
	return []byte(strings.TrimSpace(string(raw)))
}

func timeValue(value any) (time.Time, bool) {
	switch typed := value.(type) {
	case time.Time:
		return typed, true
	case string:
		if parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(typed)); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}
