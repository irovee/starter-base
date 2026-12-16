package httpx

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/irovee/starter-base/auditcontract"
	"github.com/irovee/starter-base/swaggerparams"
)

// ValidateRoutes validates module-owned route metadata before it is used for
// runtime registration or Swagger generation.
//
// Architecture contract:
//   - Route metadata is specification-as-code for custom HTTP endpoints.
//   - Generated and custom routes must keep method, path, documentation, and
//     unsupported query parameters aligned before artifacts are generated.
func ValidateRoutes[Deps any](routes []RouteDef[Deps]) error {
	if len(routes) == 0 {
		return fmt.Errorf("at least one route definition is required")
	}
	seen := map[string]struct{}{}
	for i, route := range routes {
		if err := validateRouteCore(i, route.Name, route.Method, route.Path, route.Doc, route.Audit); err != nil {
			return err
		}
		if route.Handler == nil && !isBaseHealthRoute(route.Name, route.Method, route.Path) {
			return fmt.Errorf("route %d %s %s handler is required", i, route.Method, route.Path)
		}
		key := strings.ToUpper(route.Method) + " " + route.Path
		if _, exists := seen[key]; exists {
			return fmt.Errorf("duplicate route metadata %s", key)
		}
		seen[key] = struct{}{}
	}
	return nil
}

// ValidateRouteMetadataSet validates typed route metadata carried in any
// instantiated []RouteDef[T] slice, without requiring zero-dependency handlers.
func ValidateRouteMetadataSet(routes any) error {
	entries, ok, err := routeMetadataEntries(routes)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if len(entries) == 0 {
		return fmt.Errorf("at least one route definition is required")
	}
	seen := map[string]struct{}{}
	for i, entry := range entries {
		if err := validateRouteCore(i, entry.Name, entry.Method, entry.Path, entry.Doc, entry.Audit); err != nil {
			return err
		}
		key := strings.ToUpper(entry.Method) + " " + entry.Path
		if _, exists := seen[key]; exists {
			return fmt.Errorf("duplicate route metadata %s", key)
		}
		seen[key] = struct{}{}
	}
	return nil
}

// RouteMetadataKeys extracts method/path keys from any instantiated
// []RouteDef[T] slice.
func RouteMetadataKeys(routes any) ([]string, bool, error) {
	entries, ok, err := routeMetadataEntries(routes)
	if err != nil || !ok {
		return nil, ok, err
	}
	keys := make([]string, 0, len(entries))
	for _, entry := range entries {
		keys = append(keys, strings.ToUpper(strings.TrimSpace(entry.Method))+" "+strings.TrimSpace(entry.Path))
	}
	return keys, true, nil
}

// ValidateSwaggerRouteConfigs validates generated Swagger route configs.
//
// Use this for modules that expose custom SwaggerRoutes without also exposing
// typed httpx.RouteDef metadata.
func ValidateSwaggerRouteConfigs(routes []swaggerparams.RouteConfig) error {
	if len(routes) == 0 {
		return fmt.Errorf("at least one Swagger route config is required")
	}
	seen := map[string]struct{}{}
	for i, route := range routes {
		if err := validateRouteCore(i, route.Name, route.Method, route.Path, route.Doc, nil); err != nil {
			return err
		}
		if strings.TrimSpace(route.PackageName) == "" {
			return fmt.Errorf("route %d %s %s package name is required", i, route.Method, route.Path)
		}
		if strings.TrimSpace(route.OutputPath) == "" {
			return fmt.Errorf("route %d %s %s output path is required", i, route.Method, route.Path)
		}
		key := strings.ToUpper(route.Method) + " " + route.Path
		if _, exists := seen[key]; exists {
			return fmt.Errorf("duplicate Swagger route config %s", key)
		}
		seen[key] = struct{}{}
	}
	return nil
}

func validateRouteCore(index int, name string, method string, path string, doc swaggerparams.RouteDoc, audit *auditcontract.Definition) error {
	name = strings.TrimSpace(name)
	method = strings.TrimSpace(method)
	path = strings.TrimSpace(path)
	if name == "" {
		return fmt.Errorf("route %d name is required", index)
	}
	if method == "" {
		return fmt.Errorf("route %d %s method is required", index, name)
	}
	if method != strings.ToUpper(method) || !validHTTPMethod(method) {
		return fmt.Errorf("route %d %s method %q is invalid", index, name, method)
	}
	if path == "" || !strings.HasPrefix(path, "/") {
		return fmt.Errorf("route %d %s path must start with /", index, name)
	}
	if strings.ContainsAny(path, " \t\r\n") {
		return fmt.Errorf("route %d %s path must not contain whitespace", index, name)
	}
	if err := validateGinPath(path); err != nil {
		return fmt.Errorf("route %d %s path is invalid: %w", index, name, err)
	}
	if strings.TrimSpace(doc.Tag) == "" {
		return fmt.Errorf("route %d %s doc tag is required", index, name)
	}
	if strings.TrimSpace(doc.Summary) == "" {
		return fmt.Errorf("route %d %s doc summary is required", index, name)
	}
	if strings.TrimSpace(doc.ResponseType) == "" && routeHasResponseBody(doc.ResponseCode) {
		return fmt.Errorf("route %d %s doc response type is required", index, name)
	}
	if audit != nil {
		definition := *audit
		if strings.TrimSpace(definition.Resource) == "" {
			definition.Resource = name
		}
		if err := auditcontract.ValidateDefinition(definition); err != nil {
			return fmt.Errorf("route %d %s audit definition: %w", index, name, err)
		}
	}
	for _, param := range doc.Params {
		if err := validateRouteParam(name, param); err != nil {
			return fmt.Errorf("route %d %s: %w", index, name, err)
		}
	}
	return nil
}

func validateRouteParam(routeName string, param swaggerparams.RouteParam) error {
	paramName := strings.TrimSpace(param.Name)
	if paramName == "" {
		return fmt.Errorf("parameter name is required")
	}
	if strings.EqualFold(paramName, "search") {
		return fmt.Errorf("unsupported search query parameter is forbidden; use q or filter")
	}
	switch param.In {
	case "body", "header", "path", "query":
	default:
		return fmt.Errorf("parameter %s has invalid location %q", paramName, param.In)
	}
	if strings.TrimSpace(param.Type) == "" {
		return fmt.Errorf("parameter %s type is required", paramName)
	}
	if param.In == "path" && !param.Required {
		return fmt.Errorf("path parameter %s must be required", paramName)
	}
	_ = routeName
	return nil
}

func validHTTPMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodHead:
		return true
	default:
		return false
	}
}

func routeHasResponseBody(code int) bool {
	switch code {
	case http.StatusNoContent, http.StatusNotModified:
		return false
	default:
		return true
	}
}

func isBaseHealthRoute(name string, method string, path string) bool {
	return name == "Health" && method == http.MethodGet && path == "/healthz"
}

func validateGinPath(path string) error {
	for _, segment := range strings.Split(path, "/") {
		if segment == "" {
			continue
		}
		colons := strings.Count(segment, ":")
		stars := strings.Count(segment, "*")
		if colons+stars == 0 {
			continue
		}
		if !(strings.HasPrefix(segment, ":") || strings.HasPrefix(segment, "*")) {
			continue
		}
		if colons+stars > 1 {
			return fmt.Errorf("path segment %q contains multiple wildcard markers", segment)
		}
		if len(segment) == 1 {
			return fmt.Errorf("path segment %q wildcard name is required", segment)
		}
	}
	return nil
}

type routeMetadataEntry struct {
	Name     string
	Method   string
	Path     string
	Doc      swaggerparams.RouteDoc
	Security RouteSecurity
	Audit    *auditcontract.Definition
}

func routeMetadataEntries(routes any) ([]routeMetadataEntry, bool, error) {
	if routes == nil {
		return nil, false, nil
	}
	rv := reflect.ValueOf(routes)
	if rv.Kind() != reflect.Slice {
		return nil, false, nil
	}
	elemType := rv.Type().Elem()
	if elemType.Kind() != reflect.Struct {
		return nil, false, nil
	}
	nameField, ok := elemType.FieldByName("Name")
	if !ok || nameField.Type.Kind() != reflect.String {
		return nil, false, nil
	}
	methodField, ok := elemType.FieldByName("Method")
	if !ok || methodField.Type.Kind() != reflect.String {
		return nil, false, nil
	}
	pathField, ok := elemType.FieldByName("Path")
	if !ok || pathField.Type.Kind() != reflect.String {
		return nil, false, nil
	}
	docField, ok := elemType.FieldByName("Doc")
	if !ok || docField.Type != reflect.TypeOf(swaggerparams.RouteDoc{}) {
		return nil, false, nil
	}
	entries := make([]routeMetadataEntry, 0, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		item := rv.Index(i)
		var security RouteSecurity
		var audit *auditcontract.Definition
		if securityField := item.FieldByName("Security"); securityField.IsValid() && securityField.Type() == reflect.TypeOf(RouteSecurity{}) {
			security = securityField.Interface().(RouteSecurity)
		}
		if auditField := item.FieldByName("Audit"); auditField.IsValid() && auditField.Type() == reflect.TypeOf((*auditcontract.Definition)(nil)) && !auditField.IsNil() {
			audit = auditField.Interface().(*auditcontract.Definition)
		}
		entries = append(entries, routeMetadataEntry{
			Name:     item.FieldByName("Name").String(),
			Method:   item.FieldByName("Method").String(),
			Path:     item.FieldByName("Path").String(),
			Doc:      item.FieldByName("Doc").Interface().(swaggerparams.RouteDoc),
			Security: security,
			Audit:    audit,
		})
	}
	return entries, true, nil
}

// ValidateRoutePermissions verifies that every non-public route references a
// permission enum declared in the module catalog.
func ValidateRoutePermissions[Deps any](routes []RouteDef[Deps], catalog []PermissionDefinition) error {
	entries := make([]routeMetadataEntry, 0, len(routes))
	for _, route := range routes {
		entries = append(entries, routeMetadataEntry{
			Name:     route.Name,
			Method:   route.Method,
			Path:     route.Path,
			Doc:      route.Doc,
			Security: route.Security,
			Audit:    route.Audit,
		})
	}
	return validateRoutePermissionEntries(entries, catalog)
}

// ValidateRouteMetadataSetPermissions verifies route permissions on any
// instantiated []RouteDef[T] slice.
func ValidateRouteMetadataSetPermissions(routes any, catalog []PermissionDefinition) error {
	entries, ok, err := routeMetadataEntries(routes)
	if err != nil || !ok {
		return err
	}
	return validateRoutePermissionEntries(entries, catalog)
}

func validateRoutePermissionEntries(entries []routeMetadataEntry, catalog []PermissionDefinition) error {
	allowed := PermissionCodeSet(catalog)
	for i, route := range entries {
		if isBaseHealthRoute(route.Name, route.Method, route.Path) {
			continue
		}
		if route.Security.Public {
			if route.Security.Authenticated || route.Security.Permission != "" || len(route.Security.AnyOf) > 0 {
				return fmt.Errorf("route %d %s %s cannot be public and require authentication or permissions", i, route.Method, route.Path)
			}
			continue
		}
		if route.Security.Authenticated {
			if route.Security.Permission != "" || len(route.Security.AnyOf) > 0 {
				return fmt.Errorf("route %d %s %s cannot be authenticated-only and require permissions", i, route.Method, route.Path)
			}
			continue
		}
		required := append([]Permission{}, route.Security.AnyOf...)
		if route.Security.Permission != "" {
			required = append(required, route.Security.Permission)
		}
		if len(required) == 0 {
			return fmt.Errorf("route %d %s %s must declare Public, Authenticated, or a permission enum", i, route.Method, route.Path)
		}
		for _, code := range required {
			if _, ok := allowed[code]; !ok {
				return fmt.Errorf("route %d %s %s references undeclared permission %q", i, route.Method, route.Path, code)
			}
		}
	}
	return nil
}
