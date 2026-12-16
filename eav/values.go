package eav

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	KindText            = "text"
	KindLongText        = "long_text"
	KindEmail           = "email"
	KindPhone           = "phone"
	KindURL             = "url"
	KindInteger         = "integer"
	KindDecimal         = "decimal"
	KindMoney           = "money"
	KindPercentage      = "percentage"
	KindNumber          = "number" // compatibility alias for DECIMAL
	KindBoolean         = "boolean"
	KindDate            = "date"
	KindTime            = "time"
	KindDatetime        = "datetime"
	KindLookup          = "lookup"
	KindFile            = "file"
	KindEntityReference = "entity_reference"
	KindString          = "string" // compatibility alias for TEXT
)

type InputValue struct {
	Kind                     string          `json:"type" binding:"required"`
	FieldDefinitionVersionID string          `json:"fieldDefinitionVersionId" binding:"required,uuid"`
	Value                    json.RawMessage `json:"value" binding:"required" swaggertype:"object"`
}

type Payload struct {
	SchemaVersion int                   `json:"schema_version" binding:"required,min=1"`
	Values        map[string]InputValue `json:"values" binding:"required"`
}

type Entity interface {
	EAVIdentity() (id, tenantID string)
	EAVActor() string
	EAVPayload() *Payload
	SetEAVPayload(*Payload)
}

type Store struct{ tables ValueTables }

func NewStore(entityName string) Store { return Store{tables: TypedValueTableNames(entityName)} }

func NewConfiguredStore(entityName, identityColumn string, includeEntityType bool) Store {
	return Store{tables: ConfiguredValueTableNames(entityName, identityColumn, includeEntityType)}
}

func (s Store) Replace(ctx context.Context, tx *gorm.DB, entity Entity) error {
	if tx == nil || entity == nil {
		return fmt.Errorf("custom fields: database and entity are required")
	}
	id, tenant := entity.EAVIdentity()
	actor := strings.TrimSpace(entity.EAVActor())
	payload := entity.EAVPayload()
	if payload == nil {
		return nil
	}
	if _, err := uuid.Parse(id); err != nil {
		return fmt.Errorf("custom fields: entity id must be a UUID: %w", err)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return fmt.Errorf("custom fields: tenant id must be a UUID: %w", err)
	}
	if _, err := uuid.Parse(actor); err != nil {
		return fmt.Errorf("custom fields: actor id must be a UUID: %w", err)
	}
	if payload.SchemaVersion < 1 {
		return fmt.Errorf("custom fields: schema version must be positive")
	}

	now := time.Now().UTC()
	today := now.Format(time.DateOnly)
	for _, table := range []string{s.tables.Text, s.tables.Number, s.tables.Temporal, s.tables.Reference} {
		query := tx.WithContext(ctx).Table(table).Where("tenant_id = ? AND "+s.tables.IdentityColumn+" = ? AND deleted_at IS NULL AND effective_to IS NULL", tenant, id)
		if s.tables.IncludeEntityType {
			query = query.Where("entity_type = ?", s.tables.EntityType)
		}
		if err := query.Updates(map[string]any{"effective_to": today, "deleted_at": now, "updated_at": now, "updated_by": actor, "version": gorm.Expr("version + 1")}).Error; err != nil {
			return err
		}
	}

	for fieldDefinitionID, input := range payload.Values {
		fieldDefinitionID = strings.TrimSpace(fieldDefinitionID)
		if _, err := uuid.Parse(fieldDefinitionID); err != nil {
			return fmt.Errorf("custom fields: field definition id must be a UUID: %w", err)
		}
		if _, err := uuid.Parse(strings.TrimSpace(input.FieldDefinitionVersionID)); err != nil {
			return fmt.Errorf("custom fields: field definition version id must be a UUID: %w", err)
		}
		group, rows, err := decodeInput(input)
		if err != nil {
			return fmt.Errorf("custom fields: %s: %w", fieldDefinitionID, err)
		}
		var registry struct {
			DataType      string
			EntityType    string
			IsMultivalued bool
			Status        string
		}
		if err := tx.WithContext(ctx).Table("custom_field_registry_versions v").Select("v.data_type, d.entity_type, v.is_multivalued, v.status").Joins("JOIN custom_field_registry_definitions d ON d.field_definition_id = v.field_definition_id AND d.tenant_id = v.tenant_id").Where("v.field_definition_version_id = ? AND v.field_definition_id = ? AND v.tenant_id = ?", input.FieldDefinitionVersionID, fieldDefinitionID, tenant).Take(&registry).Error; err != nil {
			return fmt.Errorf("custom fields: field registry version is unavailable: %w", err)
		}
		if !isWritableRegistryStatus(registry.Status) {
			return fmt.Errorf("custom fields: field registry version is not publishable")
		}
		if !strings.EqualFold(registry.EntityType, s.tables.EntityType) {
			return fmt.Errorf("custom fields: field registry entity type mismatch")
		}
		if expectedGroup(registry.DataType) != group {
			return fmt.Errorf("custom fields: input type does not match registered data type")
		}
		if !registry.IsMultivalued && len(rows) > 1 {
			return fmt.Errorf("custom fields: single-value field cannot contain multiple values")
		}
		table := s.table(group)
		for index, values := range rows {
			row := map[string]any{
				"id": uuid.Must(uuid.NewV7()).String(), "tenant_id": tenant,
				s.tables.IdentityColumn: id, "field_definition_id": fieldDefinitionID, "field_definition_version_id": input.FieldDefinitionVersionID,
				"value_index": index, "schema_version": payload.SchemaVersion,
				"effective_from": today, "created_at": now, "created_by": actor,
				"updated_at": now, "updated_by": actor,
			}
			if s.tables.IncludeEntityType {
				row["entity_type"] = s.tables.EntityType
			}
			for key, value := range values {
				row[key] = value
			}
			if err := tx.WithContext(ctx).Table(table).Create(row).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func isWritableRegistryStatus(status string) bool {
	return strings.EqualFold(strings.TrimSpace(status), "PUBLISHED")
}

func expectedGroup(dataType string) string {
	switch strings.ToUpper(strings.TrimSpace(dataType)) {
	case "TEXT", "LONG_TEXT", "EMAIL", "PHONE", "URL":
		return "text"
	case "INTEGER", "DECIMAL", "MONEY", "PERCENTAGE", "BOOLEAN":
		return "number"
	case "DATE", "TIME", "DATETIME":
		return "temporal"
	case "LOOKUP", "FILE", "ENTITY_REFERENCE":
		return "reference"
	default:
		return ""
	}
}

func (s Store) Load(ctx context.Context, db *gorm.DB, entity Entity) error {
	return s.LoadMany(ctx, db, []Entity{entity})
}

type storedValue struct {
	EntityID                 string
	FieldDefinitionID        string
	FieldDefinitionVersionID string
	SchemaVersion            int
	ValueIndex               int
	Kind                     string
	RawValue                 []byte
}

func (s Store) LoadMany(ctx context.Context, db *gorm.DB, entities []Entity) error {
	if db == nil {
		return fmt.Errorf("custom fields: database is required")
	}
	if len(entities) == 0 {
		return nil
	}
	ids := make([]string, 0, len(entities))
	byID := make(map[string]Entity, len(entities))
	payloads := make(map[string]*Payload, len(entities))
	var tenant string
	for _, entity := range entities {
		if entity == nil {
			return fmt.Errorf("custom fields: entity is required")
		}
		id, entityTenant := entity.EAVIdentity()
		if tenant != "" && tenant != entityTenant {
			return fmt.Errorf("custom fields: mixed tenant batch is not allowed")
		}
		tenant = entityTenant
		ids = append(ids, id)
		byID[id] = entity
		payloads[id] = &Payload{Values: map[string]InputValue{}}
	}

	rows, err := s.loadRows(ctx, db, tenant, ids)
	if err != nil {
		return err
	}
	type collected struct {
		kind                     string
		fieldDefinitionVersionID string
		values                   []json.RawMessage
	}
	all := map[string]map[string]*collected{}
	for _, row := range rows {
		payload := payloads[row.EntityID]
		if payload == nil {
			continue
		}
		if all[row.EntityID] == nil {
			all[row.EntityID] = map[string]*collected{}
		}
		item := all[row.EntityID][row.FieldDefinitionID]
		if item == nil {
			item = &collected{kind: row.Kind, fieldDefinitionVersionID: row.FieldDefinitionVersionID}
			all[row.EntityID][row.FieldDefinitionID] = item
		}
		item.values = append(item.values, append(json.RawMessage(nil), row.RawValue...))
		if row.SchemaVersion > payload.SchemaVersion {
			payload.SchemaVersion = row.SchemaVersion
		}
	}
	for entityID, fields := range all {
		for fieldID, item := range fields {
			value := item.values[0]
			if len(item.values) > 1 {
				encoded, marshalErr := json.Marshal(item.values)
				if marshalErr != nil {
					return marshalErr
				}
				value = encoded
			}
			payloads[entityID].Values[fieldID] = InputValue{Kind: item.kind, FieldDefinitionVersionID: item.fieldDefinitionVersionID, Value: value}
		}
	}
	for id, entity := range byID {
		if len(payloads[id].Values) == 0 {
			entity.SetEAVPayload(nil)
		} else {
			entity.SetEAVPayload(payloads[id])
		}
	}
	return nil
}

func (s Store) loadRows(ctx context.Context, db *gorm.DB, tenant string, ids []string) ([]storedValue, error) {
	owner := s.tables.IdentityColumn
	entityPredicate := ""
	args := []any{tenant, ids, tenant, ids, tenant, ids, tenant, ids}
	if s.tables.IncludeEntityType {
		entityPredicate = " AND entity_type = ?"
		args = []any{tenant, ids, s.tables.EntityType, tenant, ids, s.tables.EntityType, tenant, ids, s.tables.EntityType, tenant, ids, s.tables.EntityType}
	}
	query := fmt.Sprintf(`
SELECT %s AS entity_id, field_definition_id, field_definition_version_id, schema_version, value_index, 'text' AS kind, to_jsonb(value) AS raw_value FROM %s WHERE tenant_id = ? AND %s IN ? AND deleted_at IS NULL AND effective_to IS NULL%s
UNION ALL
SELECT %s, field_definition_id, field_definition_version_id, schema_version, value_index, lower(value_type), CASE WHEN value_type = 'BOOLEAN' THEN to_jsonb(value = 1) ELSE to_jsonb(value) END FROM %s WHERE tenant_id = ? AND %s IN ? AND deleted_at IS NULL AND effective_to IS NULL%s
UNION ALL
SELECT %s, field_definition_id, field_definition_version_id, schema_version, value_index, lower(temporal_type), CASE temporal_type WHEN 'DATE' THEN to_jsonb(date_value) WHEN 'TIME' THEN to_jsonb(time_value) ELSE to_jsonb(datetime_value) END FROM %s WHERE tenant_id = ? AND %s IN ? AND deleted_at IS NULL AND effective_to IS NULL%s
UNION ALL
SELECT %s, field_definition_id, field_definition_version_id, schema_version, value_index, lower(reference_type), CASE reference_type WHEN 'LOOKUP_OPTION' THEN jsonb_build_object('optionId', option_id, 'displayValue', display_value_snapshot) WHEN 'FILE' THEN jsonb_build_object('fileId', file_id, 'displayValue', display_value_snapshot) ELSE jsonb_build_object('entityType', referenced_entity_type, 'entityId', referenced_entity_id, 'displayValue', display_value_snapshot) END FROM %s WHERE tenant_id = ? AND %s IN ? AND deleted_at IS NULL AND effective_to IS NULL%s
ORDER BY entity_id, field_definition_id, value_index`,
		owner, s.tables.Text, owner, entityPredicate,
		owner, s.tables.Number, owner, entityPredicate,
		owner, s.tables.Temporal, owner, entityPredicate,
		owner, s.tables.Reference, owner, entityPredicate)
	var rows []storedValue
	if err := db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	return rows, nil
}

func (s Store) table(group string) string {
	switch group {
	case "text":
		return s.tables.Text
	case "number":
		return s.tables.Number
	case "temporal":
		return s.tables.Temporal
	case "reference":
		return s.tables.Reference
	default:
		panic("unsupported custom value group: " + group)
	}
}

func decodeInput(input InputValue) (string, []map[string]any, error) {
	kind := strings.ToLower(strings.TrimSpace(input.Kind))
	switch kind {
	case KindText, KindLongText, KindEmail, KindPhone, KindURL, KindString:
		values, err := decodeStrings(input.Value)
		if err != nil {
			return "", nil, err
		}
		return "text", mapRows("value", values), nil
	case KindInteger, KindDecimal, KindMoney, KindPercentage, KindNumber:
		values, err := decodeNumbers(input.Value)
		if err != nil {
			return "", nil, err
		}
		valueType := strings.ToUpper(kind)
		if kind == KindNumber {
			valueType = "DECIMAL"
		}
		rows := make([]map[string]any, 0, len(values))
		for _, value := range values {
			if valueType == "INTEGER" && strings.ContainsAny(value, ".eE") {
				return "", nil, fmt.Errorf("integer value must not contain a fractional component")
			}
			rows = append(rows, map[string]any{"value_type": valueType, "value": value})
		}
		return "number", rows, nil
	case KindBoolean:
		values, err := decodeBooleans(input.Value)
		if err != nil {
			return "", nil, err
		}
		rows := make([]map[string]any, 0, len(values))
		for _, value := range values {
			number := 0
			if value {
				number = 1
			}
			rows = append(rows, map[string]any{"value_type": "BOOLEAN", "value": number})
		}
		return "number", rows, nil
	case KindDate, KindTime, KindDatetime:
		values, err := decodeStrings(input.Value)
		if err != nil {
			return "", nil, err
		}
		rows := make([]map[string]any, 0, len(values))
		for _, value := range values {
			row := map[string]any{"temporal_type": strings.ToUpper(kind)}
			switch kind {
			case KindDate:
				parsed, parseErr := time.Parse(time.DateOnly, value)
				if parseErr != nil {
					return "", nil, fmt.Errorf("date must be YYYY-MM-DD: %w", parseErr)
				}
				row["date_value"] = parsed
			case KindTime:
				if _, parseErr := time.Parse("15:04:05", value); parseErr != nil {
					if _, shortErr := time.Parse("15:04", value); shortErr != nil {
						return "", nil, fmt.Errorf("time must be HH:MM[:SS]")
					}
				}
				row["time_value"] = value
			case KindDatetime:
				parsed, parseErr := time.Parse(time.RFC3339, value)
				if parseErr != nil {
					return "", nil, fmt.Errorf("datetime must be RFC3339: %w", parseErr)
				}
				row["datetime_value"] = parsed.UTC()
			}
			rows = append(rows, row)
		}
		return "temporal", rows, nil
	case KindLookup, KindFile:
		values, err := decodeStrings(input.Value)
		if err != nil {
			return "", nil, err
		}
		rows := make([]map[string]any, 0, len(values))
		seen := map[string]struct{}{}
		for _, value := range values {
			if _, parseErr := uuid.Parse(value); parseErr != nil {
				return "", nil, fmt.Errorf("reference id must be a UUID: %w", parseErr)
			}
			if _, exists := seen[value]; exists {
				return "", nil, fmt.Errorf("duplicate reference selection")
			}
			seen[value] = struct{}{}
			if kind == KindLookup {
				rows = append(rows, map[string]any{"reference_type": "LOOKUP_OPTION", "option_id": value})
			} else {
				rows = append(rows, map[string]any{"reference_type": "FILE", "file_id": value})
			}
		}
		return "reference", rows, nil
	case KindEntityReference:
		var values []struct {
			EntityType   string `json:"entityType"`
			EntityID     string `json:"entityId"`
			DisplayValue string `json:"displayValue"`
		}
		if err := json.Unmarshal(input.Value, &values); err != nil {
			var one struct {
				EntityType   string `json:"entityType"`
				EntityID     string `json:"entityId"`
				DisplayValue string `json:"displayValue"`
			}
			if oneErr := json.Unmarshal(input.Value, &one); oneErr != nil {
				return "", nil, err
			}
			values = append(values, one)
		}
		rows := make([]map[string]any, 0, len(values))
		for _, value := range values {
			if strings.TrimSpace(value.EntityType) == "" {
				return "", nil, fmt.Errorf("referenced entity type is required")
			}
			if _, err := uuid.Parse(value.EntityID); err != nil {
				return "", nil, fmt.Errorf("referenced entity id must be a UUID: %w", err)
			}
			rows = append(rows, map[string]any{"reference_type": "ENTITY", "referenced_entity_type": value.EntityType, "referenced_entity_id": value.EntityID, "display_value_snapshot": value.DisplayValue})
		}
		return "reference", rows, nil
	default:
		return "", nil, fmt.Errorf("unsupported type %q", input.Kind)
	}
}

func decodeStrings(raw json.RawMessage) ([]string, error) {
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		var value string
		if scalarErr := json.Unmarshal(raw, &value); scalarErr != nil {
			return nil, err
		}
		values = []string{value}
	}
	for i := range values {
		if strings.TrimSpace(values[i]) == "" {
			return nil, fmt.Errorf("value must not be empty")
		}
	}
	return values, nil
}

func decodeNumbers(raw json.RawMessage) ([]string, error) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	toNumber := func(item any) (string, error) {
		number, ok := item.(json.Number)
		if !ok {
			return "", fmt.Errorf("numeric value is required")
		}
		if _, err := number.Float64(); err != nil {
			return "", err
		}
		return number.String(), nil
	}
	if items, ok := value.([]any); ok {
		values := make([]string, 0, len(items))
		for _, item := range items {
			number, err := toNumber(item)
			if err != nil {
				return nil, err
			}
			values = append(values, number)
		}
		return values, nil
	}
	number, err := toNumber(value)
	if err != nil {
		return nil, err
	}
	return []string{number}, nil
}

func decodeBooleans(raw json.RawMessage) ([]bool, error) {
	var values []bool
	if err := json.Unmarshal(raw, &values); err != nil {
		var value bool
		if scalarErr := json.Unmarshal(raw, &value); scalarErr != nil {
			return nil, err
		}
		values = []bool{value}
	}
	return values, nil
}

func mapRows(key string, values []string) []map[string]any {
	rows := make([]map[string]any, 0, len(values))
	for _, value := range values {
		rows = append(rows, map[string]any{key: value})
	}
	return rows
}
