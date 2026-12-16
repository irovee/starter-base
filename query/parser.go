package query

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// RelationFieldResolver maps relation + field keys to a typed filter field.
type RelationFieldResolver[K comparable] func(relation, field string) (K, bool)

// ParseFields splits a comma list into root fields and includes with sub-fields.
//
// API contract:
//   - Root fields become Query.Select.
//   - Dotted paths become Include trees used for nested response projection.
func ParseFields[K ~string](raw string) ([]K, []Include) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	fields := make([]K, 0, len(parts))
	includeMap := make(map[string]*Include)
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, ".") {
			segments := strings.Split(part, ".")
			path := make([]string, 0, len(segments))
			for _, seg := range segments {
				seg = strings.TrimSpace(seg)
				if seg == "" {
					continue
				}
				path = append(path, seg)
			}
			if len(path) < 2 {
				continue
			}
			addIncludeFieldPath(includeMap, path)
			continue
		}
		fields = append(fields, K(part))
	}

	return fields, sortedIncludeMap(includeMap)
}

// ParseIncludes splits a comma list into include names.
//
// API contract:
//   - Include paths request full related objects unless fields mode later
//     constrains nested fields.
func ParseIncludes(raw string) []Include {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	includeMap := make(map[string]*Include)
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		addIncludePath(includeMap, strings.Split(part, "."), true)
	}
	return sortedIncludeMap(includeMap)
}

// MergeIncludes unions include lists by name (including fields and children).
func MergeIncludes(base []Include, extra []Include) []Include {
	if len(extra) == 0 {
		return sortedIncludes(base)
	}
	merged := make(map[string]*Include, len(base)+len(extra))
	mergeInto(merged, base)
	mergeInto(merged, extra)
	return sortedIncludeMap(merged)
}

func sortedIncludeMap(items map[string]*Include) []Include {
	if len(items) == 0 {
		return nil
	}
	keys := make([]string, 0, len(items))
	for name := range items {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	out := make([]Include, 0, len(keys))
	for _, name := range keys {
		if items[name] == nil {
			continue
		}
		item := *items[name]
		item.Children = sortedIncludes(item.Children)
		out = append(out, item)
	}
	return out
}

func sortedIncludes(items []Include) []Include {
	if len(items) == 0 {
		return items
	}
	out := make([]Include, len(items))
	for i := range items {
		out[i] = items[i]
		out[i].Children = sortedIncludes(items[i].Children)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

func mergeInto(dst map[string]*Include, items []Include) {
	for i := range items {
		inc := items[i]
		if inc.Name == "" {
			continue
		}
		current, ok := dst[inc.Name]
		if !ok {
			copy := Include{Name: inc.Name, Full: inc.Full}
			copy.IncludeDeleted = inc.IncludeDeleted
			if len(inc.Fields) > 0 {
				copy.Fields = append([]string{}, inc.Fields...)
			}
			if len(inc.Children) > 0 {
				copy.Children = MergeIncludes(nil, inc.Children)
			}
			dst[inc.Name] = &copy
			continue
		}
		if inc.Full {
			current.Full = true
		}
		if inc.IncludeDeleted {
			current.IncludeDeleted = true
		}
		if len(inc.Fields) > 0 {
			current.Fields = mergeStrings(current.Fields, inc.Fields)
		}
		if len(inc.Children) > 0 {
			current.Children = MergeIncludes(current.Children, inc.Children)
		}
	}
}

func mergeStrings(base []string, extra []string) []string {
	if len(extra) == 0 {
		return base
	}
	seen := make(map[string]struct{}, len(base))
	out := make([]string, 0, len(base)+len(extra))
	for _, item := range base {
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	for _, item := range extra {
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

// AddRelationFilters consumes relation[field]=value parameters into the query
// filter.
//
// Compatibility:
//   - This helper preserves the historical non-strict signature. Prefer
//     AddRelationFiltersStrict for new parsing paths.
func AddRelationFilters[K comparable](values url.Values, current Expr[K], resolver RelationFieldResolver[K]) Expr[K] {
	next, _ := AddRelationFiltersStrict(values, current, resolver)
	return next
}

// AddRelationFiltersStrict consumes relation[field]=value parameters into the
// query filter.
//
// SECURITY-CONTRACT:
// Relation fields must resolve through RelationFieldResolver. Unknown relation
// query parameters are rejected rather than treated as raw column names.
func AddRelationFiltersStrict[K comparable](
	values url.Values,
	current Expr[K],
	resolver RelationFieldResolver[K],
	valueResolver ...RelationFilterValueResolver,
) (Expr[K], error) {
	var coerce RelationFilterValueResolver
	if len(valueResolver) > 0 {
		coerce = valueResolver[0]
	}
	for key, vals := range values {
		relation, field, ok := ParseRelationKey(key)
		if !ok || len(vals) == 0 {
			continue
		}
		sf, ok := resolver(relation, field)
		if !ok {
			return nil, fmt.Errorf("query parameter not allowed: %s", key)
		}
		value := any(vals[0])
		if coerce != nil {
			var err error
			value, err = coerce(relation, field, Eq, value)
			if err != nil {
				return nil, err
			}
		}
		current = addFilter[K](current, C[K](sf, Eq, value))
	}
	return current, nil
}

// ParseRelationKey extracts "relation[field]" into (relation, field).
func ParseRelationKey(key string) (string, string, bool) {
	open := strings.Index(key, "[")
	if open <= 0 || !strings.HasSuffix(key, "]") {
		if strings.Contains(key, ".") {
			parts := strings.SplitN(key, ".", 2)
			if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
				return parts[0], parts[1], true
			}
		}
		return "", "", false
	}
	relation := key[:open]
	field := strings.TrimSuffix(key[open+1:], "]")
	if relation == "" || field == "" {
		return "", "", false
	}
	return relation, field, true
}

func addIncludePath(root map[string]*Include, parts []string, full bool) {
	if len(parts) == 0 {
		return
	}
	name := strings.TrimSpace(parts[0])
	if name == "" {
		return
	}
	node, ok := root[name]
	if !ok {
		node = &Include{Name: name}
		root[name] = node
	}
	if full {
		node.Full = true
	}
	if len(parts) == 1 {
		return
	}
	childMap := make(map[string]*Include, len(node.Children))
	for i := range node.Children {
		child := node.Children[i]
		childMap[child.Name] = &child
	}
	addIncludePath(childMap, parts[1:], full)
	node.Children = sortedIncludeMap(childMap)
}

func addIncludeFieldPath(root map[string]*Include, parts []string) {
	if len(parts) == 0 {
		return
	}
	name := strings.TrimSpace(parts[0])
	if name == "" {
		return
	}
	node, ok := root[name]
	if !ok {
		node = &Include{Name: name}
		root[name] = node
	}
	if len(parts) > 1 {
		node.Full = false
	}
	if len(parts) == 1 {
		return
	}
	if len(parts) == 2 {
		field := strings.TrimSpace(parts[1])
		if field != "" {
			node.Fields = mergeStrings(node.Fields, []string{field})
		}
		return
	}
	childMap := make(map[string]*Include, len(node.Children))
	for i := range node.Children {
		child := node.Children[i]
		childMap[child.Name] = &child
	}
	addIncludeFieldPath(childMap, parts[1:])
	node.Children = sortedIncludeMap(childMap)
}

func addFilter[K comparable](current Expr[K], next Expr[K]) Expr[K] {
	if current == nil {
		return next
	}
	return AND[K](current, next)
}
