package httpx

import (
	"sort"

	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/query"
)

type fieldDefaultsConfig[K ~string] struct {
	ResourceDefinition          basemetadata.ResourceDefinition
	RelationResourceDefinitions map[string]basemetadata.ResourceDefinition
	RootFields                  map[string]K
	SortFields                  map[string]K
	PatchFields                 map[string]K
	FilterFields                []K
	RelationFields              map[string][]string
}

func rootFieldMap[K ~string](cfg fieldDefaultsConfig[K]) map[string]K {
	fields := basemetadata.FilterableFieldMap[K](cfg.ResourceDefinition)
	if len(fields) == 0 && len(cfg.RootFields) > 0 {
		fields = cfg.RootFields
	}
	if len(fields) == 0 && len(cfg.FilterFields) > 0 {
		fields = fieldsToRootMap(cfg.FilterFields)
	}
	return withoutTenantRootFields(fields)
}

func patchFieldMap[K ~string](cfg fieldDefaultsConfig[K]) map[string]K {
	fields := basemetadata.PatchableFieldMap[K](cfg.ResourceDefinition)
	if len(fields) == 0 && len(cfg.PatchFields) > 0 {
		fields = cfg.PatchFields
	}
	return fields
}

func sortFieldMap[K ~string](cfg fieldDefaultsConfig[K]) map[string]K {
	fields := basemetadata.SortableFieldMap[K](cfg.ResourceDefinition)
	if len(fields) == 0 && len(cfg.SortFields) > 0 {
		fields = cfg.SortFields
	}
	return fields
}

func relationFilterFieldMap[K ~string](cfg fieldDefaultsConfig[K]) map[string][]string {
	if len(cfg.RelationFields) > 0 {
		return withoutTenantRelationFields(cfg.RelationFields)
	}
	return withoutTenantRelationFields(basemetadata.RelationFilterFieldMap(cfg.ResourceDefinition, cfg.RelationResourceDefinitions))
}

func rootFieldNames[K ~string](cfg fieldDefaultsConfig[K]) []string {
	fields := basemetadata.FilterableFieldNames(cfg.ResourceDefinition)
	if len(fields) == 0 && len(cfg.RootFields) > 0 {
		fields = mapFieldNames(cfg.RootFields)
	}
	if len(fields) == 0 && len(cfg.FilterFields) > 0 {
		fields = typedFieldNames(cfg.FilterFields)
	}
	return withoutTenantFieldNames(fields)
}

func patchFieldNames[K ~string](cfg fieldDefaultsConfig[K]) []string {
	fields := basemetadata.PatchableFieldNames(cfg.ResourceDefinition)
	if len(fields) == 0 && len(cfg.PatchFields) > 0 {
		fields = mapFieldNames(cfg.PatchFields)
	}
	return fields
}

func fieldsToRootMap[K ~string](fields []K) map[string]K {
	if len(fields) == 0 {
		return nil
	}
	out := make(map[string]K, len(fields))
	for _, field := range fields {
		if field == "" {
			continue
		}
		out[string(field)] = field
	}
	return out
}

func mapFieldNames[K ~string](fields map[string]K) []string {
	if len(fields) == 0 {
		return nil
	}
	out := make([]string, 0, len(fields))
	for field := range fields {
		if field == "" {
			continue
		}
		out = append(out, field)
	}
	sort.Strings(out)
	return out
}

func typedFieldNames[K ~string](fields []K) []string {
	if len(fields) == 0 {
		return nil
	}
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if field == "" {
			continue
		}
		out = append(out, string(field))
	}
	sort.Strings(out)
	return uniqueStrings(out)
}

func withoutTenantRootFields[K ~string](fields map[string]K) map[string]K {
	if len(fields) == 0 {
		return fields
	}
	out := make(map[string]K, len(fields))
	for name, field := range fields {
		if isTenantFieldName(name) || isTenantFieldName(string(field)) {
			continue
		}
		out[name] = field
	}
	return out
}

func withoutTenantRelationFields(fields map[string][]string) map[string][]string {
	if len(fields) == 0 {
		return fields
	}
	out := make(map[string][]string, len(fields))
	for relation, names := range fields {
		filtered := withoutTenantFieldNames(names)
		if len(filtered) == 0 {
			continue
		}
		out[relation] = filtered
	}
	return out
}

func withoutTenantFieldNames(fields []string) []string {
	if len(fields) == 0 {
		return fields
	}
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if isTenantFieldName(field) {
			continue
		}
		out = append(out, field)
	}
	return out
}

func isTenantFieldName(field string) bool {
	return field == "tenant_id"
}

func relationFieldResolver[K ~string](
	relationFields map[string][]string,
	registry query.RelationRegistry,
) query.RelationFieldResolver[K] {
	return func(relation, field string) (K, bool) {
		if isTenantFieldName(field) {
			var zero K
			return zero, false
		}
		if len(relationFields) > 0 {
			if allowed, ok := relationFields[relation]; ok {
				for _, name := range allowed {
					if name == field {
						return K(relation + "." + field), true
					}
				}
			}
		}
		return query.RelationFilterFieldFromRegistry[K](relation, field, registry)
	}
}
