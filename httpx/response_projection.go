package httpx

import (
	"reflect"
	"strings"

	"github.com/irovee/starter-base/basemetadata"
	baseerrors "github.com/irovee/starter-base/errors"
)

func firstResourceDefinition(primary basemetadata.ResourceDefinition, fallback basemetadata.ResourceDefinition) basemetadata.ResourceDefinition {
	if len(primary.Fields) > 0 || len(primary.Relationships) > 0 {
		return primary
	}
	return fallback
}

func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) validateResponse(value any) error {
	if len(r.responseDefinition.Fields) == 0 && len(r.responseDefinition.Relationships) == 0 {
		return nil
	}
	fields := responseFieldNames(value)
	if len(fields) == 0 {
		return nil
	}
	allowed := responseAllowedFields(r.responseDefinition)
	var fieldErrors []baseerrors.FieldError
	for _, field := range fields {
		if _, ok := allowed[field]; ok {
			continue
		}
		fieldErrors = append(fieldErrors, baseerrors.FieldError{
			Field:   field,
			Tag:     "responseable",
			Message: field + " is not responseable",
		})
	}
	if len(fieldErrors) > 0 {
		return baseerrors.NewValidationErrors("response projection failed", fieldErrors)
	}
	return nil
}

func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) validateResponses(items []Response) error {
	for i := range items {
		if err := r.validateResponse(items[i]); err != nil {
			return err
		}
	}
	return nil
}

func responseAllowedFields(def basemetadata.ResourceDefinition) map[string]struct{} {
	allowed := map[string]struct{}{}
	for _, name := range basemetadata.SelectableFieldNames(def) {
		allowed[name] = struct{}{}
	}
	// Relationship aliases are allowed as top-level JSON fields only when the
	// relationship itself is selectable. Nested relation fields are validated by
	// that relation's own response DTO and metadata contract.
	for name, rel := range def.Relationships {
		alias := strings.TrimSpace(rel.Name)
		if alias == "" {
			alias = strings.TrimSpace(name)
		}
		if alias != "" && rel.Selectable {
			allowed[alias] = struct{}{}
		}
	}
	return allowed
}

func responseFieldNames(value any) []string {
	if value == nil {
		return nil
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Map:
		// Map responses are supported for custom response shapers, but only
		// string-keyed maps can be checked against JSON metadata safely.
		if rv.Type().Key().Kind() != reflect.String {
			return nil
		}
		out := make([]string, 0, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			out = append(out, strings.TrimSpace(iter.Key().String()))
		}
		return out
	case reflect.Struct:
		rt := rv.Type()
		out := make([]string, 0, rt.NumField())
		for i := 0; i < rt.NumField(); i++ {
			field := rt.Field(i)
			if field.PkgPath != "" && !field.Anonymous {
				continue
			}
			name := jsonTagName(field)
			if name == "" || name == "-" {
				continue
			}
			out = append(out, name)
		}
		return out
	default:
		return nil
	}
}
