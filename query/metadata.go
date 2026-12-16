package query

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/irovee/starter-base/basemetadata"
)

// ProviderFromDefinition returns the default filter provider for a resource
// definition.
//
// Architecture role:
//   - Bridges basemetadata.ResourceDefinition into query field allowlists.
//   - Keeps public query fields separate from raw database identifiers.
func ProviderFromDefinition(def basemetadata.ResourceDefinition) FieldProvider {
	return FilterProviderFromDefinition(def)
}

// FilterProviderFromDefinition exposes only non-sensitive, filterable fields.
//
// SECURITY-CONTRACT:
// Sensitive or non-filterable metadata fields must resolve as unavailable, even
// if a matching database column exists.
func FilterProviderFromDefinition(def basemetadata.ResourceDefinition) FieldProvider {
	return FieldProviderFunc(func(field string) (string, bool) {
		fd, ok := def.Fields[field]
		if !ok {
			return "", false
		}
		if fd.Sensitive || !fd.Filterable || fd.DBColumn == "" {
			return "", false
		}
		return fd.DBColumn, true
	})
}

// SelectProviderFromDefinition exposes only non-sensitive fields that are both
// selectable and responseable.
//
// SECURITY-CONTRACT:
// Response projection must not expose sensitive fields or fields that are not
// part of the public response contract.
func SelectProviderFromDefinition(def basemetadata.ResourceDefinition) FieldProvider {
	return FieldProviderFunc(func(field string) (string, bool) {
		fd, ok := def.Fields[field]
		if !ok {
			return "", false
		}
		if fd.Sensitive || !fd.Selectable || !fd.Responseable || fd.DBColumn == "" {
			return "", false
		}
		return fd.DBColumn, true
	})
}

// ValueResolverFromDefinition coerces filter values using resource basemetadata.
//
// Failure scenarios:
//   - Unknown field.
//   - Sensitive or non-filterable field.
//   - Type conversion failure.
func ValueResolverFromDefinition(def basemetadata.ResourceDefinition) FilterValueResolver {
	return func(field string, op Op, value any) (any, error) {
		fd, ok := fieldDefinition(def, field)
		if !ok {
			return value, fmt.Errorf("filter field not allowed: %s", field)
		}
		if fd.Sensitive || !fd.Filterable {
			return value, fmt.Errorf("filter field not allowed: %s", field)
		}
		return CoerceFilterValue(field, fd, op, value)
	}
}

// CoerceFilterValue converts public query strings into the metadata field type.
//
// AI-MAINTENANCE-NOTE:
// Keep coercion deterministic and metadata-driven. Do not guess alternate field
// types from runtime values.
func CoerceFilterValue(field string, fd basemetadata.FieldDefinition, op Op, value any) (any, error) {
	if op == IsNull || op == NotNull {
		return nil, nil
	}
	if op == In {
		items, ok := filterList(value)
		if !ok {
			return nil, fmt.Errorf("filter field %s expects a list", field)
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			coerced, err := CoerceFilterValue(field, fd, Eq, item)
			if err != nil {
				return nil, err
			}
			out = append(out, coerced)
		}
		return out, nil
	}

	raw, ok := value.(string)
	if !ok {
		return value, nil
	}
	raw = strings.TrimSpace(raw)

	switch fd.DataType {
	case basemetadata.INTEGER:
		if raw == "" {
			return nil, fmt.Errorf("filter field %s must be an integer", field)
		}
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("filter field %s must be an integer", field)
		}
		return parsed, nil
	case basemetadata.LONG:
		if raw == "" {
			return nil, fmt.Errorf("filter field %s must be a long", field)
		}
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("filter field %s must be a long", field)
		}
		return parsed, nil
	case basemetadata.DECIMAL:
		if raw == "" {
			return nil, fmt.Errorf("filter field %s must be a decimal", field)
		}
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("filter field %s must be a decimal", field)
		}
		return parsed, nil
	case basemetadata.BOOLEAN:
		parsed, ok := parseBoolParam(raw)
		if !ok {
			return nil, fmt.Errorf("filter field %s must be a boolean", field)
		}
		return parsed, nil
	case basemetadata.DATE:
		if raw == "" {
			return nil, fmt.Errorf("filter field %s must be a date", field)
		}
		parsed, err := time.Parse("2006-01-02", raw)
		if err != nil {
			return nil, fmt.Errorf("filter field %s must be a date", field)
		}
		return parsed, nil
	case basemetadata.DATETIME:
		if raw == "" {
			return nil, fmt.Errorf("filter field %s must be a datetime", field)
		}
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return nil, fmt.Errorf("filter field %s must be a datetime", field)
		}
		return parsed, nil
	case basemetadata.ENUM:
		if err := validateEnumValue(field, fd, raw); err != nil {
			return nil, err
		}
		return raw, nil
	case basemetadata.STRING, basemetadata.REFERENCE, basemetadata.JSON, "":
		return raw, nil
	default:
		return raw, nil
	}
}

func fieldDefinition(def basemetadata.ResourceDefinition, field string) (basemetadata.FieldDefinition, bool) {
	if fd, ok := def.Fields[field]; ok {
		return fd, true
	}
	for _, fd := range def.Fields {
		if fd.JSONName == field || fd.Name == field {
			return fd, true
		}
	}
	return basemetadata.FieldDefinition{}, false
}

func filterList(value any) ([]any, bool) {
	switch v := value.(type) {
	case []any:
		return v, true
	case []string:
		out := make([]any, 0, len(v))
		for _, item := range v {
			out = append(out, item)
		}
		return out, true
	default:
		return nil, false
	}
}

func validateEnumValue(field string, fd basemetadata.FieldDefinition, raw string) error {
	if fd.Enum == nil || len(fd.Enum.Values) == 0 {
		return nil
	}
	for _, item := range fd.Enum.Values {
		if item.Value == raw {
			return nil
		}
	}
	return fmt.Errorf("filter field %s has invalid enum value", field)
}

// RelationRegistryFromDefinitions builds a query relation registry from root
// metadata plus nested resource definitions.
//
// FRAMEWORK-EXTENSION-POINT:
// Generated HTTP resources should use this registry to keep relation filters,
// nested selects, and value coercion aligned with basemetadata.
func RelationRegistryFromDefinitions(
	def basemetadata.ResourceDefinition,
	nested map[string]basemetadata.ResourceDefinition,
) RelationRegistry {
	reg := RelationRegistry{
		Relationships:   make([]Relationship, 0, len(def.Relationships)),
		Providers:       make(map[string]FieldProvider),
		SelectProviders: make(map[string]FieldProvider),
		ValueResolvers:  make(map[string]FilterValueResolver),
	}
	for path, allowed := range def.AllowedPaths {
		if path == "" || (!allowed.Filterable && !allowed.Selectable && !allowed.Sortable) {
			continue
		}
		relDef, ok := nested[path]
		if !ok {
			continue
		}
		relName := path
		if relMeta, ok := def.Relationships[path]; ok && relMeta.FieldName != "" {
			relName = relMeta.FieldName
		}
		reg.Relationships = append(reg.Relationships, Relationship{
			Alias:        path,
			RelationName: relName,
		})
		reg.Providers[path] = FilterProviderFromDefinition(relDef)
		reg.SelectProviders[path] = SelectProviderFromDefinition(relDef)
		reg.ValueResolvers[path] = ValueResolverFromDefinition(relDef)
	}
	return reg
}
