package httpx

import (
	"reflect"
	"strings"
)

// PatchFieldsFromDTO returns a JSON-field keyed patch map for struct DTOs that
// model optional patch fields as pointers.
func PatchFieldsFromDTO(req any) map[string]any {
	fields := make(map[string]any)
	value := reflect.ValueOf(req)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return fields
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return fields
	}
	typ := value.Type()
	for i := 0; i < value.NumField(); i++ {
		field := value.Field(i)
		if field.Kind() != reflect.Pointer || field.IsNil() {
			continue
		}
		jsonName := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		if jsonName == "" || jsonName == "-" {
			continue
		}
		fields[jsonName] = field.Elem().Interface()
	}
	return fields
}
