package httpx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/irovee/starter-base/basemetadata"
	baseerrors "github.com/irovee/starter-base/errors"
)

// RequestOperation identifies the resource write operation being validated.
type RequestOperation string

const (
	// OperationCreate validates a create request body.
	OperationCreate RequestOperation = "create"
	// OperationUpdate validates a full update request body.
	OperationUpdate RequestOperation = "update"
	// OperationPatch validates a partial update request body.
	OperationPatch RequestOperation = "patch"
)

func validateMetadataRequest(raw []byte, opts BindOptions) error {
	if len(opts.ResourceDefinition.Fields) == 0 {
		return nil
	}
	payload, err := decodeJSONObject(raw)
	if err != nil {
		return baseerrors.New(baseerrors.KindValidation, "invalid json body", err)
	}
	if payload == nil {
		return baseerrors.New(baseerrors.KindValidation, "request body must be a json object", nil)
	}

	fieldsByJSON := requestFieldsByJSONName(opts.ResourceDefinition, opts.Operation)
	var fieldErrors []baseerrors.FieldError
	for jsonName, rawValue := range payload {
		field, ok := fieldsByJSON[jsonName]
		if !ok {
			fieldErrors = append(fieldErrors, baseerrors.FieldError{
				Field:   jsonName,
				Tag:     "allowed",
				Message: jsonName + " is not allowed",
			})
			continue
		}
		fieldErrors = append(fieldErrors, validateMetadataFieldValue(jsonName, field, rawValue)...)
	}

	for jsonName, field := range fieldsByJSON {
		if !field.Required || opts.Operation == OperationPatch {
			continue
		}
		if _, ok := payload[jsonName]; !ok {
			fieldErrors = append(fieldErrors, baseerrors.FieldError{
				Field:   jsonName,
				Tag:     "required",
				Message: jsonName + " is required",
			})
		}
	}

	if len(fieldErrors) > 0 {
		return baseerrors.NewValidationErrors("validation failed", fieldErrors)
	}
	return nil
}

func decodeJSONObject(raw []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var payload map[string]json.RawMessage
	if err := decoder.Decode(&payload); err != nil {
		return nil, err
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return nil, fmt.Errorf("invalid json body")
	}
	return payload, nil
}

func requestFieldsByJSONName(def basemetadata.ResourceDefinition, op RequestOperation) map[string]basemetadata.FieldDefinition {
	out := make(map[string]basemetadata.FieldDefinition, len(def.Fields))
	for key, field := range def.Fields {
		jsonName := strings.TrimSpace(field.JSONName)
		if jsonName == "" {
			jsonName = strings.TrimSpace(field.Name)
		}
		if jsonName == "" {
			jsonName = key
		}
		if !requestFieldAllowed(field, op) {
			continue
		}
		out[jsonName] = field
	}
	return out
}

func requestFieldAllowed(field basemetadata.FieldDefinition, op RequestOperation) bool {
	if !field.Requestable {
		return false
	}
	switch op {
	case OperationCreate:
		return field.Creatable
	case OperationUpdate:
		return field.Updatable
	case OperationPatch:
		return field.Patchable
	default:
		return field.Creatable || field.Updatable || field.Patchable
	}
}

func validateMetadataFieldValue(jsonName string, field basemetadata.FieldDefinition, raw json.RawMessage) []baseerrors.FieldError {
	if isJSONNull(raw) {
		if field.Nullable {
			return nil
		}
		return []baseerrors.FieldError{{
			Field:   jsonName,
			Tag:     "nonnull",
			Message: jsonName + " cannot be null",
		}}
	}
	var fieldErrors []baseerrors.FieldError
	value, err := decodeJSONValue(raw)
	if err != nil {
		return []baseerrors.FieldError{{
			Field:   jsonName,
			Tag:     "type",
			Message: jsonName + " has invalid json value",
		}}
	}
	if err := validateMetadataType(jsonName, field, value); err != nil {
		fieldErrors = append(fieldErrors, baseerrors.FieldError{
			Field:   jsonName,
			Tag:     "type",
			Message: err.Error(),
		})
	}
	fieldErrors = append(fieldErrors, validateMetadataRules(jsonName, field, value)...)
	return fieldErrors
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func decodeJSONValue(raw json.RawMessage) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return value, nil
}

func validateMetadataType(jsonName string, field basemetadata.FieldDefinition, value any) error {
	switch field.DataType {
	case basemetadata.STRING:
		if _, ok := value.(string); !ok {
			return fmt.Errorf("%s must be a string", jsonName)
		}
	case basemetadata.UUID, basemetadata.REFERENCE:
		str, ok := value.(string)
		if !ok {
			return fmt.Errorf("%s must be a canonical UUIDv7", jsonName)
		}
		if _, err := parseUUIDv7(str); err != nil {
			return fmt.Errorf("%s must be a canonical UUIDv7", jsonName)
		}
	case basemetadata.ENUM:
		str, ok := value.(string)
		if !ok {
			return fmt.Errorf("%s must be a string", jsonName)
		}
		if !metadataEnumContains(field, str) {
			return fmt.Errorf("%s has invalid enum value", jsonName)
		}
	case basemetadata.INTEGER, basemetadata.LONG:
		if !isJSONInteger(value) {
			return fmt.Errorf("%s must be an integer", jsonName)
		}
	case basemetadata.DECIMAL:
		if !isJSONDecimal(value) {
			return fmt.Errorf("%s must be a decimal", jsonName)
		}
	case basemetadata.BOOLEAN:
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s must be a boolean", jsonName)
		}
	case basemetadata.DATE:
		str, ok := value.(string)
		if !ok {
			return fmt.Errorf("%s must be a date", jsonName)
		}
		if _, err := time.Parse("2006-01-02", str); err != nil {
			return fmt.Errorf("%s must be a date", jsonName)
		}
	case basemetadata.DATETIME:
		str, ok := value.(string)
		if !ok {
			return fmt.Errorf("%s must be a datetime", jsonName)
		}
		if _, err := time.Parse(time.RFC3339, str); err != nil {
			return fmt.Errorf("%s must be a datetime", jsonName)
		}
	case basemetadata.JSON, "":
		return nil
	default:
		return nil
	}
	return nil
}

func metadataEnumContains(field basemetadata.FieldDefinition, value string) bool {
	if field.Enum == nil || len(field.Enum.Values) == 0 {
		return true
	}
	for _, item := range field.Enum.Values {
		if item.Value == value {
			return true
		}
	}
	return false
}

func isJSONInteger(value any) bool {
	number, ok := value.(json.Number)
	if !ok {
		return false
	}
	if strings.ContainsAny(number.String(), ".eE") {
		return false
	}
	_, err := strconv.ParseInt(number.String(), 10, 64)
	return err == nil
}

func isJSONDecimal(value any) bool {
	switch v := value.(type) {
	case json.Number:
		_, err := strconv.ParseFloat(v.String(), 64)
		return err == nil
	case string:
		if strings.TrimSpace(v) == "" {
			return false
		}
		_, err := strconv.ParseFloat(v, 64)
		return err == nil
	default:
		return false
	}
}

func validateMetadataRules(jsonName string, field basemetadata.FieldDefinition, value any) []baseerrors.FieldError {
	var fieldErrors []baseerrors.FieldError
	for _, rule := range field.Validation {
		switch strings.ToLower(rule.Type) {
		case "required":
			if isEmptyMetadataValue(value) {
				fieldErrors = append(fieldErrors, fieldRuleError(jsonName, "required", jsonName+" is required"))
			}
		case "email":
			str, ok := value.(string)
			if !ok {
				continue
			}
			if _, err := mail.ParseAddress(str); err != nil {
				fieldErrors = append(fieldErrors, fieldRuleError(jsonName, "email", jsonName+" must be an email"))
			}
		case "minlength":
			min, ok := ruleIntValue(rule.Value)
			if !ok {
				continue
			}
			if str, ok := value.(string); ok && len(str) < min {
				fieldErrors = append(fieldErrors, fieldRuleError(jsonName, "minLength", jsonName+" is too short"))
			}
		case "maxlength":
			max, ok := ruleIntValue(rule.Value)
			if !ok {
				continue
			}
			if str, ok := value.(string); ok && len(str) > max {
				fieldErrors = append(fieldErrors, fieldRuleError(jsonName, "maxLength", jsonName+" is too long"))
			}
		case "oneof":
			if str, ok := value.(string); ok && !oneOfContains(rule.Value, str) {
				fieldErrors = append(fieldErrors, fieldRuleError(jsonName, "oneOf", jsonName+" is not allowed"))
			}
		}
	}
	return fieldErrors
}

func fieldRuleError(field string, tag string, message string) baseerrors.FieldError {
	return baseerrors.FieldError{Field: field, Tag: tag, Message: message}
}

func isEmptyMetadataValue(value any) bool {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	default:
		return value == nil
	}
}

func ruleIntValue(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case string:
		parsed, err := strconv.Atoi(v)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func oneOfContains(value any, raw string) bool {
	switch v := value.(type) {
	case []string:
		for _, item := range v {
			if item == raw {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if str, ok := item.(string); ok && str == raw {
				return true
			}
		}
	case string:
		for _, item := range strings.Fields(v) {
			if item == raw {
				return true
			}
		}
	}
	return false
}
