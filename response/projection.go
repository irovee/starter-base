package response

import (
	"reflect"

	"github.com/irovee/starter-base/query"
)

// BuildProjection creates lookup sets for selected fields and included relation
// fields.
//
// Architecture role:
//   - Converts normalized query selection state into response projection inputs.
//   - Keeps DTO projection separate from repository SQL projection.
func BuildProjection[K ~string](selectFields []K, includes []query.Include) (map[string]struct{}, map[string]map[string]struct{}) {
	fieldSet := make(map[string]struct{}, len(selectFields))
	for _, f := range selectFields {
		fieldSet[string(f)] = struct{}{}
	}

	includeFields := make(map[string]map[string]struct{})
	for _, inc := range includes {
		if inc.Name == "" {
			continue
		}
		if includeFields[inc.Name] == nil {
			includeFields[inc.Name] = make(map[string]struct{})
		}
		for _, f := range inc.Fields {
			if f == "" {
				continue
			}
			includeFields[inc.Name][f] = struct{}{}
		}
	}
	return fieldSet, includeFields
}

// ApplyProjection applies field selection to a struct pointer or slice.
//
// AI-MAINTENANCE-NOTE:
// Projection uses explicit `proj` tags. Do not infer response fields from
// struct field names because public API names are metadata-controlled.
func ApplyProjection(value any, fieldSet map[string]struct{}, includeFields map[string]map[string]struct{}) {
	rv := reflect.ValueOf(value)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		return
	}
	applyProjectionValue(rv.Elem(), fieldSet, includeFields)
}

// ApplyProjectionSlice applies projections to a slice of items.
func ApplyProjectionSlice[T any](items []T, fieldSet map[string]struct{}, includeFields map[string]map[string]struct{}) []T {
	for i := range items {
		ApplyProjection(&items[i], fieldSet, includeFields)
	}
	return items
}

func applyProjectionValue(value reflect.Value, fieldSet map[string]struct{}, includeFields map[string]map[string]struct{}) {
	switch value.Kind() {
	case reflect.Struct:
		applyProjectionStruct(value, fieldSet, includeFields)
	case reflect.Slice:
		for i := 0; i < value.Len(); i++ {
			item := value.Index(i)
			if item.Kind() == reflect.Ptr {
				if item.IsNil() {
					continue
				}
				applyProjectionValue(item.Elem(), fieldSet, includeFields)
				continue
			}
			applyProjectionValue(item, fieldSet, includeFields)
		}
	}
}

func applyProjectionStruct(value reflect.Value, fieldSet map[string]struct{}, includeFields map[string]map[string]struct{}) {
	typ := value.Type()
	for i := 0; i < value.NumField(); i++ {
		field := value.Field(i)
		if !field.CanSet() {
			continue
		}
		tag := typ.Field(i).Tag.Get("proj")
		if tag == "" {
			continue
		}
		if field.Kind() == reflect.Ptr || field.Kind() == reflect.Slice {
			applyRelationProjection(field, tag, includeFields)
			continue
		}
		if _, ok := fieldSet[tag]; !ok {
			field.SetZero()
		}
	}
}

func applyRelationProjection(field reflect.Value, tag string, includeFields map[string]map[string]struct{}) {
	fields, ok := includeFields[tag]
	if !ok {
		field.SetZero()
		return
	}
	if len(fields) == 0 {
		return
	}
	if field.Kind() == reflect.Ptr {
		if field.IsNil() {
			return
		}
		applyProjectionValue(field.Elem(), fields, nil)
		return
	}
	if field.Kind() == reflect.Slice {
		for i := 0; i < field.Len(); i++ {
			item := field.Index(i)
			if item.Kind() == reflect.Ptr {
				if item.IsNil() {
					continue
				}
				applyProjectionValue(item.Elem(), fields, nil)
				continue
			}
			applyProjectionValue(item, fields, nil)
		}
	}
}
