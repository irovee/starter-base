package basemetadata

import "sort"

// FilterableFieldNames returns public field names that are safe for root
// filters. Sensitive fields are always excluded.
//
// SECURITY-CONTRACT:
// This helper derives public query allowlists from metadata. Do not include
// sensitive fields even when the underlying database column exists.
func FilterableFieldNames(def ResourceDefinition) []string {
	out := make([]string, 0, len(def.Fields))
	for _, field := range def.Fields {
		if field.Sensitive || !field.Filterable {
			continue
		}
		out = append(out, field.JSONName)
	}
	sort.Strings(out)
	return out
}

// PatchableFieldNames returns public field names that may appear in PATCH
// payloads.
//
// Architecture role:
//   - Keeps PATCH field extraction aligned with ResourceDefinition instead of
//     request payload shape guesses.
func PatchableFieldNames(def ResourceDefinition) []string {
	out := make([]string, 0, len(def.Fields))
	for _, field := range def.Fields {
		if field.Sensitive || !field.Patchable {
			continue
		}
		out = append(out, field.JSONName)
	}
	sort.Strings(out)
	return out
}

// SortableFieldNames returns public root fields that may be used in sort
// parameters. Sensitive fields are always excluded.
func SortableFieldNames(def ResourceDefinition) []string {
	out := make([]string, 0, len(def.Fields))
	for _, field := range def.Fields {
		if field.Sensitive || !field.Sortable {
			continue
		}
		out = append(out, field.JSONName)
	}
	sort.Strings(out)
	return out
}

// SelectableFieldNames returns public root fields that may be projected in
// response payloads.
func SelectableFieldNames(def ResourceDefinition) []string {
	out := make([]string, 0, len(def.Fields))
	for _, field := range def.Fields {
		if field.Sensitive || !field.Selectable || !field.Responseable {
			continue
		}
		out = append(out, field.JSONName)
	}
	sort.Strings(out)
	return out
}

// FilterableFieldMap returns a public-name-to-typed-field map for query parsers.
func FilterableFieldMap[K ~string](def ResourceDefinition) map[string]K {
	out := map[string]K{}
	for _, name := range FilterableFieldNames(def) {
		out[name] = K(name)
	}
	return out
}

// PatchableFieldMap returns a public-name-to-typed-field map for patch handling.
func PatchableFieldMap[K ~string](def ResourceDefinition) map[string]K {
	out := map[string]K{}
	for _, name := range PatchableFieldNames(def) {
		out[name] = K(name)
	}
	return out
}

// SortableFieldMap returns a public-name-to-typed-field map for query sorting.
func SortableFieldMap[K ~string](def ResourceDefinition) map[string]K {
	out := map[string]K{}
	for _, name := range SortableFieldNames(def) {
		out[name] = K(name)
	}
	return out
}

// RelationFilterFieldMap returns filterable child fields for allowed relation
// paths.
func RelationFilterFieldMap(def ResourceDefinition, nested map[string]ResourceDefinition) map[string][]string {
	if len(nested) == 0 {
		return nil
	}
	out := map[string][]string{}
	for path, child := range nested {
		if path == "" {
			continue
		}
		allowed, ok := def.AllowedPaths[path]
		if !ok || !allowed.Filterable {
			continue
		}
		fields := FilterableFieldNames(child)
		if len(fields) == 0 {
			continue
		}
		out[path] = fields
	}
	return out
}

// SelectablePathNames returns all selectable root and nested relation field
// paths for Swagger and metadata responses.
//
// AI-MAINTENANCE-NOTE:
// Keep nested response field discovery metadata-driven. Do not infer selectable
// paths by walking DTO structs alone.
func SelectablePathNames(def ResourceDefinition, nested map[string]ResourceDefinition) []string {
	out := SelectableFieldNames(def)
	for path, child := range nested {
		if path == "" {
			continue
		}
		allowed, ok := def.AllowedPaths[path]
		if !ok || !allowed.Selectable {
			continue
		}
		for _, field := range SelectableFieldNames(child) {
			out = append(out, path+"."+field)
		}
	}
	sort.Strings(out)
	return uniqueNames(out)
}

// IncludePathNames returns allowed relation include paths.
func IncludePathNames(def ResourceDefinition) []string {
	out := make([]string, 0, len(def.AllowedPaths))
	for path, allowed := range def.AllowedPaths {
		if path == "" || !allowed.Selectable {
			continue
		}
		out = append(out, path)
	}
	sort.Strings(out)
	return uniqueNames(out)
}

func uniqueNames(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}
