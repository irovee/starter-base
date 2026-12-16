package httpx

import (
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/auditcontract"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/swaggerparams"
)

// RouteDef binds an HTTP route to both a Gin handler factory and Swagger docs.
//
// Architecture role:
//   - Keeps runtime route registration and generated route documentation derived
//     from the same declaration.
type RouteDef[Deps any] struct {
	Name     string
	Method   string
	Path     string
	Handler  func(Deps) gin.HandlerFunc
	Doc      swaggerparams.RouteDoc
	Security RouteSecurity
	Audit    *auditcontract.Definition
}

// RouteSecurity declares exactly one route security class: public,
// authenticated-only, or permission-protected.
type RouteSecurity struct {
	Public        bool
	Authenticated bool
	Permission    Permission
	AnyOf         []Permission
}

// RouteSwaggerConfig controls generated Swagger route stub output.
//
// Ownership:
//   - PackageName and OutputFile describe generated documentation artifacts, not
//     runtime route behavior.
type RouteSwaggerConfig struct {
	PackageName string
	OutputFile  string
}

// SwaggerRoutes converts route definitions into swaggerparams configs.
//
// Specification-as-code:
//   - RouteDef is the source of truth.
//   - Swagger stubs should be regenerated from route definitions instead of
//     hand-edited after API changes.
func SwaggerRoutes[Deps any](routes []RouteDef[Deps], outDir string, cfg RouteSwaggerConfig) []swaggerparams.RouteConfig {
	output := filepath.Join(outDir, cfg.OutputFile)
	out := make([]swaggerparams.RouteConfig, 0, len(routes))
	for _, route := range routes {
		name := route.Name
		if name == "" {
			name = strings.ToLower(route.Method) + "_" + swaggerPath(route.Path)
		}
		doc := route.Doc
		doc.Security = append([]string(nil), route.Doc.Security...)
		if route.Security.Authenticated || route.Security.Permission != "" || len(route.Security.AnyOf) > 0 {
			doc.Security = appendUniqueString(doc.Security, "BearerAuth")
		}
		out = append(out, swaggerparams.RouteConfig{
			Name:        name,
			Method:      route.Method,
			Path:        swaggerPath(route.Path),
			PackageName: cfg.PackageName,
			OutputPath:  output,
			Doc:         doc,
		})
	}
	return out
}

func appendUniqueString(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

// HealthRoute returns the base-owned liveness route metadata for generated
// Swagger docs.
//
// Architecture contract:
//   - Runtime registration belongs to NewGinRouter/NewHTTPMux with
//     RouterConfig{Health: true}.
//   - Modules may include this route only as generated API documentation
//     metadata; they must not register or implement /healthz themselves.
func HealthRoute[Deps any]() RouteDef[Deps] {
	return RouteDef[Deps]{
		Name:   "Health",
		Method: "GET",
		Path:   "/healthz",
		Doc: swaggerparams.RouteDoc{
			Tag:            "health",
			Summary:        "Get health",
			ResponseType:   "httpx.HealthStatus",
			ResponseImport: "github.com/irovee/starter-base/httpx",
		},
		Security: RouteSecurity{Public: true},
	}
}

func swaggerPath(path string) string {
	if path == "" {
		return path
	}
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ":") && len(part) > 1 {
			parts[i] = "{" + part[1:] + "}"
		}
	}
	return strings.Join(parts, "/")
}

// RouteDocBuilder builds standard Swagger docs for CRUD-style endpoints.
//
// AI-MAINTENANCE-NOTE:
// Keep list parameters aligned with query.ParseQuery. Do not add the removed
// search parameter; q and filter are the supported query mechanisms.
type RouteDocBuilder struct {
	ResponseImport string
}

// ListDoc builds Swagger docs for a metadata-aware list endpoint.
//
// API contract:
//   - Emits pagination, fields, include, filter, q, and sort documentation from
//     metadata-derived allowlists.
//   - Does not document unsupported query aliases.
func (b RouteDocBuilder) ListDoc(tag string, responseType string, rootFields []string, relationFilters []string, selectFields []string, includeAliases []string) swaggerparams.RouteDoc {
	if responseType == "" {
		responseType = defaultListResponseType(tag)
	}
	responseType = b.qualifyDTOType(responseType)
	params := []swaggerparams.RouteParam{
		{Name: "limit", In: "query", Type: "int", Required: false, Description: "Limit"},
		{Name: "offset", In: "query", Type: "int", Required: false, Description: "Offset"},
		{Name: "after", In: "query", Type: "string", Required: false, Description: "Opaque cursor for the next page"},
		{Name: "before", In: "query", Type: "string", Required: false, Description: "Opaque cursor for the previous page"},
		{Name: "count", In: "query", Type: "bool", Required: false, Description: "Include total count"},
	}
	if len(selectFields) > 0 {
		params = append(params, swaggerparams.RouteParam{
			Name:             "fields",
			In:               "query",
			Type:             "[]string",
			Required:         false,
			Description:      "Select fields",
			Enum:             selectFields,
			CollectionFormat: "multi",
		})
	}
	if len(includeAliases) > 0 {
		params = append(params, swaggerparams.RouteParam{
			Name:             "include",
			In:               "query",
			Type:             "[]string",
			Required:         false,
			Description:      "Include relations",
			Enum:             includeAliases,
			CollectionFormat: "multi",
		})
	}
	// include_deleted is optional and can be added by the caller via defaults.
	params = append(params, FilterParams(rootFields, relationFilters)...)

	return swaggerparams.RouteDoc{
		Tag:            tag,
		Summary:        "List " + tag,
		ResponseType:   responseType,
		ResponseImport: b.ResponseImport,
		Params:         params,
	}
}

// PatchDoc builds Swagger docs for a PATCH endpoint.
func (b RouteDocBuilder) PatchDoc(tag string, payloadType string, responseType string) swaggerparams.RouteDoc {
	if payloadType == "" {
		payloadType = defaultPatchType(tag)
	}
	if responseType == "" {
		responseType = defaultResponseType(tag)
	}
	payloadType = b.qualifyDTOType(payloadType)
	responseType = b.qualifyDTOType(responseType)
	params := []swaggerparams.RouteParam{
		{Name: "id", In: "path", Type: "string", Required: true, Description: "ID"},
		{Name: "payload", In: "body", Type: payloadType, Required: true, Description: "Payload"},
	}
	return swaggerparams.RouteDoc{
		Tag:            tag,
		Summary:        "Patch " + singular(tag),
		ResponseType:   responseType,
		ResponseImport: b.ResponseImport,
		Consumes:       []string{"json"},
		Params:         params,
	}
}

// CreateDoc builds Swagger docs for a create endpoint.
func (b RouteDocBuilder) CreateDoc(tag string, payloadType string, responseType string, responseCode int) swaggerparams.RouteDoc {
	code := responseCode
	if code == 0 {
		code = 201
	}
	if payloadType == "" {
		payloadType = defaultCreateType(tag)
	}
	if responseType == "" {
		responseType = defaultResponseType(tag)
	}
	payloadType = b.qualifyDTOType(payloadType)
	responseType = b.qualifyDTOType(responseType)
	return swaggerparams.RouteDoc{
		Tag:            tag,
		Summary:        "Create " + singular(tag),
		ResponseType:   responseType,
		ResponseImport: b.ResponseImport,
		ResponseCode:   code,
		Consumes:       []string{"json"},
		Params: []swaggerparams.RouteParam{
			{Name: "payload", In: "body", Type: payloadType, Required: true, Description: "Payload"},
		},
	}
}

// UpdateDoc builds Swagger docs for a full update endpoint.
func (b RouteDocBuilder) UpdateDoc(tag string, payloadType string, responseType string) swaggerparams.RouteDoc {
	if payloadType == "" {
		payloadType = defaultUpdateType(tag)
	}
	if responseType == "" {
		responseType = defaultResponseType(tag)
	}
	payloadType = b.qualifyDTOType(payloadType)
	responseType = b.qualifyDTOType(responseType)
	return swaggerparams.RouteDoc{
		Tag:            tag,
		Summary:        "Update " + singular(tag),
		ResponseType:   responseType,
		ResponseImport: b.ResponseImport,
		Consumes:       []string{"json"},
		Params: []swaggerparams.RouteParam{
			{Name: "id", In: "path", Type: "string", Required: true, Description: "ID"},
			{Name: "payload", In: "body", Type: payloadType, Required: true, Description: "Payload"},
		},
	}
}

// GetDoc builds Swagger docs for a get-by-id endpoint.
func (b RouteDocBuilder) GetDoc(tag string, responseType string) swaggerparams.RouteDoc {
	if responseType == "" {
		responseType = defaultResponseType(tag)
	}
	responseType = b.qualifyDTOType(responseType)
	return swaggerparams.RouteDoc{
		Tag:            tag,
		Summary:        "Get " + singular(tag),
		ResponseType:   responseType,
		ResponseImport: b.ResponseImport,
		Params: []swaggerparams.RouteParam{
			{Name: "id", In: "path", Type: "string", Required: true, Description: "ID"},
		},
	}
}

func (b RouteDocBuilder) qualifyDTOType(typeName string) string {
	if b.ResponseImport == "" || !isPlainTypeIdent(typeName) {
		return typeName
	}
	return filepath.Base(b.ResponseImport) + "." + typeName
}

func isPlainTypeIdent(typeName string) bool {
	if typeName == "" {
		return false
	}
	for i, r := range typeName {
		if r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	first := typeName[0]
	return first == '_' || first >= 'A' && first <= 'Z' || first >= 'a' && first <= 'z'
}

// DeleteDoc builds Swagger docs for a delete endpoint.
func (b RouteDocBuilder) DeleteDoc(tag string) swaggerparams.RouteDoc {
	return swaggerparams.RouteDoc{
		Tag:          tag,
		Summary:      "Delete " + singular(tag),
		ResponseCode: 204,
		Params: []swaggerparams.RouteParam{
			{Name: "id", In: "path", Type: "string", Required: true, Description: "ID"},
		},
	}
}

// ArchiveDoc builds Swagger docs for an archive endpoint.
func (b RouteDocBuilder) ArchiveDoc(tag string) swaggerparams.RouteDoc {
	return swaggerparams.RouteDoc{
		Tag:          tag,
		Summary:      "Archive " + singular(tag),
		ResponseCode: 204,
		Params: []swaggerparams.RouteParam{
			{Name: "id", In: "path", Type: "string", Required: true, Description: "ID"},
		},
	}
}

// RestoreDoc builds Swagger docs for a restore endpoint.
func (b RouteDocBuilder) RestoreDoc(tag string) swaggerparams.RouteDoc {
	return swaggerparams.RouteDoc{
		Tag:          tag,
		Summary:      "Restore " + singular(tag),
		ResponseCode: 204,
		Params: []swaggerparams.RouteParam{
			{Name: "id", In: "path", Type: "string", Required: true, Description: "ID"},
		},
	}
}

// RootFilterParams creates simple query params for root field filters.
func RootFilterParams(fields []string) []swaggerparams.RouteParam {
	params := make([]swaggerparams.RouteParam, 0, len(fields))
	for _, field := range fields {
		params = append(params, swaggerparams.RouteParam{
			Name:        field,
			In:          "query",
			Type:        "string",
			Required:    false,
			Description: "Filter by " + field,
		})
	}
	return params
}

// RelationFilterParams creates simple query params for relation field filters.
func RelationFilterParams(fields []string) []swaggerparams.RouteParam {
	params := make([]swaggerparams.RouteParam, 0, len(fields))
	for _, field := range fields {
		params = append(params, swaggerparams.RouteParam{
			Name:        field,
			In:          "query",
			Type:        "string",
			Required:    false,
			Description: "Filter by " + field,
		})
	}
	return params
}

// FilterParams creates the standard filter and q Swagger params.
func FilterParams(rootFields []string, relationFields []string) []swaggerparams.RouteParam {
	filterable := uniqueStrings(append(append([]string{}, rootFields...), relationFields...))
	if len(filterable) == 0 {
		return nil
	}
	return []swaggerparams.RouteParam{
		{
			Name:             "filter",
			In:               "query",
			Type:             "[]string",
			Required:         false,
			Description:      "Simple filters. Repeat for AND. Format: field:operator:value. Operators: eq, ne, gt, gte, lt, lte, like, in, is_null, not_null. Example: filter=status:eq:ACTIVE&filter=role.name:eq:ADMIN. Filterable fields: " + strings.Join(filterable, ", "),
			CollectionFormat: "multi",
		},
		{
			Name:        "q",
			In:          "query",
			Type:        "string",
			Required:    false,
			Description: "Advanced filter expression. Example: (status='ACTIVE' OR status='PENDING') AND (role.name='ADMIN' OR role.name='MANAGER')",
		},
	}
}

// BuildSelectFields combines root fields and relation fields into dot-path
// field names.
func BuildSelectFields(root []string, relations map[string][]string) []string {
	out := make([]string, 0, len(root))
	out = append(out, root...)
	for alias, fields := range relations {
		for _, field := range fields {
			if field == "" {
				continue
			}
			out = append(out, alias+"."+field)
		}
	}
	return out
}

// SwaggerDefaultsConfig controls metadata-derived route documentation defaults.
type SwaggerDefaultsConfig[K ~string] struct {
	Registry                    query.RelationRegistry
	ResourceDefinition          basemetadata.ResourceDefinition
	RelationResourceDefinitions map[string]basemetadata.ResourceDefinition
	RelationRegistries          map[string]query.RelationRegistry
	RootFields                  map[string]K
	PatchFields                 map[string]K
	FilterFields                []K
	RelationFields              map[string][]string
	Overrides                   SwaggerOverrides
	Tenant                      SwaggerTenantConfig
	SoftDeleteParam             string
	ExcludeIncludes             []string
	QueryLimits                 query.Limits
}

// SwaggerOverrides allows callers to replace metadata-derived Swagger defaults.
type SwaggerOverrides struct {
	RootFields     []string
	PatchFields    []string
	SelectFields   []string
	IncludeAliases []string
}

// SwaggerDefaults is the resolved set of fields, includes, and scoping params
// used by CRUD route docs.
type SwaggerDefaults struct {
	RootFields           []string
	PatchFields          []string
	RelationFilterFields []string
	SelectFields         []string
	IncludeAliases       []string
	TenantHeader         string
	TenantRequired       bool
	SoftDeleteParam      string
	QueryMaxCost         int
}

// SwaggerTenantConfig configures tenant header documentation.
type SwaggerTenantConfig struct {
	Header   string
	Required bool
}

// BuildSwaggerDefaults derives Swagger params from domain basemetadata.
func BuildSwaggerDefaults[K ~string](cfg SwaggerDefaultsConfig[K]) SwaggerDefaults {
	rootFields := cfg.Overrides.RootFields
	if len(rootFields) == 0 {
		rootFields = rootFieldNames(fieldDefaultsConfig[K]{
			ResourceDefinition:          cfg.ResourceDefinition,
			RelationResourceDefinitions: cfg.RelationResourceDefinitions,
			RootFields:                  cfg.RootFields,
			FilterFields:                cfg.FilterFields,
		})
	}
	patchFields := cfg.Overrides.PatchFields
	if len(patchFields) == 0 {
		patchFields = patchFieldNames(fieldDefaultsConfig[K]{
			ResourceDefinition:          cfg.ResourceDefinition,
			RelationResourceDefinitions: cfg.RelationResourceDefinitions,
			PatchFields:                 cfg.PatchFields,
		})
	}
	includeAliases := cfg.Overrides.IncludeAliases
	if len(includeAliases) == 0 {
		if len(cfg.Registry.Relationships) > 0 || len(cfg.RelationRegistries) > 0 {
			includeAliases = BuildIncludeAliases(cfg.Registry, cfg.RelationRegistries)
		} else {
			includeAliases = basemetadata.IncludePathNames(cfg.ResourceDefinition)
		}
	}
	if len(cfg.ExcludeIncludes) > 0 {
		includeAliases = filterIncludeAliases(includeAliases, cfg.ExcludeIncludes)
	}
	selectFields := cfg.Overrides.SelectFields
	if len(selectFields) == 0 {
		selectFields = basemetadata.SelectablePathNames(cfg.ResourceDefinition, cfg.RelationResourceDefinitions)
	}
	relationFields := relationFilterFieldMap(fieldDefaultsConfig[K]{
		ResourceDefinition:          cfg.ResourceDefinition,
		RelationResourceDefinitions: cfg.RelationResourceDefinitions,
		RelationFields:              cfg.RelationFields,
	})
	relationFilters := BuildRelationFilterFields(relationFields)
	limits := query.NormalizeLimits(cfg.QueryLimits)
	return SwaggerDefaults{
		RootFields:           rootFields,
		PatchFields:          patchFields,
		RelationFilterFields: relationFilters,
		SelectFields:         selectFields,
		IncludeAliases:       includeAliases,
		TenantHeader:         cfg.Tenant.Header,
		TenantRequired:       cfg.Tenant.Required,
		SoftDeleteParam:      cfg.SoftDeleteParam,
		QueryMaxCost:         limits.MaxCost,
	}
}

// BuildRelationFilterFields flattens relation filter metadata into dot paths.
func BuildRelationFilterFields(relations map[string][]string) []string {
	if len(relations) == 0 {
		return nil
	}
	out := make([]string, 0)
	for rel, fields := range relations {
		for _, field := range fields {
			if rel == "" || field == "" {
				continue
			}
			out = append(out, rel+"."+field)
		}
	}
	return out
}

func uniqueStrings(items []string) []string {
	if len(items) == 0 {
		return items
	}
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

func filterIncludeAliases(aliases []string, excludes []string) []string {
	if len(excludes) == 0 || len(aliases) == 0 {
		return aliases
	}
	deny := make(map[string]struct{}, len(excludes))
	for _, item := range excludes {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		deny[item] = struct{}{}
	}
	out := make([]string, 0, len(aliases))
	for _, alias := range aliases {
		if _, blocked := deny[alias]; blocked {
			continue
		}
		out = append(out, alias)
	}
	return out
}

func relationAliases(items []query.Relationship) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, rel := range items {
		out = append(out, rel.Alias)
	}
	return out
}

// BuildIncludeAliases returns all include paths exposed by a relation registry,
// including nested registries.
func BuildIncludeAliases(
	registry query.RelationRegistry,
	nested map[string]query.RelationRegistry,
) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	var walk func(prefix string, reg query.RelationRegistry)
	walk = func(prefix string, reg query.RelationRegistry) {
		for _, rel := range reg.Relationships {
			name := rel.Alias
			if prefix != "" {
				name = prefix + "." + rel.Alias
			}
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
			out = append(out, name)
			if nested == nil {
				continue
			}
			child, ok := nested[name]
			if !ok {
				child, ok = nested[rel.Alias]
			}
			if !ok {
				continue
			}
			walk(name, child)
		}
	}
	walk("", registry)
	return out
}

func singular(tag string) string {
	if strings.HasSuffix(tag, "ies") && len(tag) > 3 {
		return tag[:len(tag)-3] + "y"
	}
	if strings.HasSuffix(tag, "s") && len(tag) > 1 {
		return tag[:len(tag)-1]
	}
	return tag
}

func defaultResponseType(tag string) string {
	return "dto." + typeNameFromTag(tag) + "Response"
}

func defaultListResponseType(tag string) string {
	return "dto." + typeNameFromTag(tag) + "ListResponse"
}

func defaultCreateType(tag string) string {
	return "dto." + typeNameFromTag(tag) + "CreateRequest"
}

func defaultUpdateType(tag string) string {
	return "dto." + typeNameFromTag(tag) + "UpdateRequest"
}

func defaultPatchType(tag string) string {
	return "dto." + typeNameFromTag(tag) + "PatchRequest"
}

func typeNameFromTag(tag string) string {
	base := singular(tag)
	parts := strings.FieldsFunc(base, func(r rune) bool {
		return r == '_' || r == '-' || r == ' '
	})
	for i, part := range parts {
		if part == "" {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
	}
	return strings.Join(parts, "")
}
