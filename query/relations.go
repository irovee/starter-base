package query

import "strings"

// Relationship defines how API aliases map to ORM relation fields.
//
// Security:
//   - Alias is the public API name.
//   - RelationName is the internal ORM relation alias used for qualified SQL.
//   - Callers must resolve aliases through registered relationships instead of
//     trusting raw request path segments.
type Relationship struct {
	Alias        string
	RelationName string
}

// RelationRegistry holds relationships and providers together.
//
// Architecture role:
//   - Centralizes relation filter, select, and value coercion metadata for HTTP
//     query parsing and repository SQL resolution.
type RelationRegistry struct {
	Relationships   []Relationship
	Providers       map[string]FieldProvider
	SelectProviders map[string]FieldProvider
	ValueResolvers  map[string]FilterValueResolver
}

func (r RelationRegistry) Relationship(alias string) (Relationship, bool) {
	for _, rel := range r.Relationships {
		if rel.Alias == alias {
			return rel, true
		}
	}
	return Relationship{}, false
}

func (r RelationRegistry) Provider(alias string) (FieldProvider, bool) {
	p, ok := r.Providers[alias]
	return p, ok
}

func (r RelationRegistry) SelectProvider(alias string) (FieldProvider, bool) {
	if r.SelectProviders != nil {
		if p, ok := r.SelectProviders[alias]; ok {
			return p, true
		}
	}
	return r.Provider(alias)
}

func (r RelationRegistry) ValueResolver(alias string) (FilterValueResolver, bool) {
	resolver, ok := r.ValueResolvers[alias]
	return resolver, ok
}

// RelationFilterField builds a typed field for relation filtering.
func RelationFilterField[K ~string](relation, field string, providers map[string]FieldProvider) (K, bool) {
	if provider, ok := providers[relation]; ok {
		if _, ok := provider.Column(field); ok {
			return K(relation + "." + field), true
		}
	}
	return "", false
}

// RelationFilterFieldFromRegistry builds a typed relation filter field using a
// RelationRegistry.
func RelationFilterFieldFromRegistry[K ~string](relation, field string, registry RelationRegistry) (K, bool) {
	return RelationFilterField[K](relation, field, registry.Providers)
}

// RelationFilterValueFromRegistry coerces a relation filter value through the
// relation metadata registered for the alias.
func RelationFilterValueFromRegistry(
	relation,
	field string,
	op Op,
	value any,
	registry RelationRegistry,
) (any, error) {
	resolver, ok := registry.ValueResolver(relation)
	if !ok || resolver == nil {
		return value, nil
	}
	return resolver(field, op, value)
}

// RelationColumn resolves a relation field to a qualified column.
//
// SECURITY-CONTRACT:
// Empty string means the relation/field pair is not allowlisted. Callers must
// treat that as invalid input, not as an instruction to use the raw field.
func RelationColumn(relation, field string, relationships []Relationship, providers map[string]FieldProvider) string {
	rel, ok := relationshipByAlias(relation, relationships)
	if !ok {
		return ""
	}
	provider := providers[relation]
	if provider == nil {
		return ""
	}
	col, ok := provider.Column(field)
	if !ok || col == "" {
		return ""
	}
	return "\"" + rel.RelationName + "\".\"" + col + "\""
}

// RelationColumnFromRegistry resolves a relation field through a RelationRegistry.
func RelationColumnFromRegistry(relation, field string, registry RelationRegistry) string {
	return RelationColumn(relation, field, registry.Relationships, registry.Providers)
}

// RelationSelectColumn resolves a relation field to a qualified select alias.
func RelationSelectColumn(
	relation,
	field string,
	relationships []Relationship,
	providers map[string]FieldProvider,
) string {
	rel, ok := relationshipByAlias(relation, relationships)
	if !ok {
		return ""
	}
	provider := providers[relation]
	if provider == nil {
		return ""
	}
	col, ok := provider.Column(field)
	if !ok || col == "" {
		return ""
	}
	return "\"" + rel.RelationName + "\".\"" + col + "\" AS \"" + rel.RelationName + "__" + col + "\""
}

// RelationSelectColumnFromRegistry resolves a relation select expression through
// a RelationRegistry.
func RelationSelectColumnFromRegistry(relation, field string, registry RelationRegistry) string {
	providers := registry.SelectProviders
	if len(providers) == 0 {
		providers = registry.Providers
	}
	return RelationSelectColumn(relation, field, registry.Relationships, providers)
}

// ResolveField handles root and relation fields using a registry.
//
// AI-MAINTENANCE-NOTE:
// Keep this as typed allowlist resolution. Do not make unresolved fields fall
// back to raw SQL column names.
func ResolveField[K ~string](field K, registry RelationRegistry, root func(K) string) string {
	raw := string(field)
	if relation, sub, ok := SplitRelationField(raw); ok {
		return RelationColumnFromRegistry(relation, sub, registry)
	}
	return root(field)
}

// IsRelationField checks whether a field belongs to the given relation alias.
func IsRelationField[K ~string](field K, relation string) bool {
	rel, _, ok := SplitRelationField(string(field))
	return ok && rel == relation
}

// SplitRelationField splits "relation.field" into components.
func SplitRelationField(raw string) (string, string, bool) {
	parts := strings.SplitN(raw, ".", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	if parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// ExcludeIncludes removes include paths that match the exclude list.
// Excludes are dot-separated paths like "comments.replies".
func ExcludeIncludes(includes []Include, excludes []string) []Include {
	if len(excludes) == 0 || len(includes) == 0 {
		return includes
	}
	deny := make(map[string]struct{}, len(excludes))
	for _, item := range excludes {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		deny[item] = struct{}{}
	}
	return filterExcludes(includes, "", deny)
}

func filterExcludes(includes []Include, prefix string, deny map[string]struct{}) []Include {
	out := make([]Include, 0, len(includes))
	for _, inc := range includes {
		path := inc.Name
		if prefix != "" {
			path = prefix + "." + inc.Name
		}
		if _, blocked := deny[path]; blocked {
			continue
		}
		inc.Children = filterExcludes(inc.Children, path, deny)
		out = append(out, inc)
	}
	return out
}

func relationshipByAlias(alias string, relationships []Relationship) (Relationship, bool) {
	for _, rel := range relationships {
		if rel.Alias == alias {
			return rel, true
		}
	}
	return Relationship{}, false
}
