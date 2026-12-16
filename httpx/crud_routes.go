package httpx

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/repository"
	"github.com/irovee/starter-base/swaggerparams"
)

// CRUDHandlers contains optional handler factories for standard CRUD routes.
//
// Architecture role:
//   - Lets modules declare route wiring without importing a concrete Resource
//     type into route documentation generation.
type CRUDHandlers[Deps any] struct {
	Create  func(Deps) gin.HandlerFunc
	List    func(Deps) gin.HandlerFunc
	GetByID func(Deps) gin.HandlerFunc
	Update  func(Deps) gin.HandlerFunc
	Patch   func(Deps) gin.HandlerFunc
	Delete  func(Deps) gin.HandlerFunc
	Archive func(Deps) gin.HandlerFunc
	Restore func(Deps) gin.HandlerFunc
}

// CRUDRouteMiddleware wraps one CRUD route handler before runtime
// registration.
type CRUDRouteMiddleware func(gin.HandlerFunc) gin.HandlerFunc

// CRUDRouteMiddlewares configures optional per-operation runtime middleware.
type CRUDRouteMiddlewares struct {
	Create  CRUDRouteMiddleware
	List    CRUDRouteMiddleware
	GetByID CRUDRouteMiddleware
	Update  CRUDRouteMiddleware
	Patch   CRUDRouteMiddleware
	Delete  CRUDRouteMiddleware
	Archive CRUDRouteMiddleware
	Restore CRUDRouteMiddleware
}

// OverrideCRUDRoute replaces the bound CRUD operation with a fixed handler.
func OverrideCRUDRoute(handler gin.HandlerFunc) CRUDRouteMiddleware {
	return func(gin.HandlerFunc) gin.HandlerFunc {
		return handler
	}
}

// CRUDRouteConfig configures route and Swagger generation for a CRUD resource.
//
// Extension:
//   - Omit a handler to remove an unsupported operation while keeping generated
//     route names and docs deterministic for the remaining operations.
type CRUDRouteConfig[Deps any] struct {
	Tag        string
	BasePath   string
	Handlers   CRUDHandlers[Deps]
	DocBuilder RouteDocBuilder
	Defaults   SwaggerDefaults
	NamePrefix string
	Security   CRUDRouteSecurityConfig
}

// CRUDRouteSecurityConfig declares the module/resource pair used to derive the
// standard CRUD permission enum and route metadata security contract.
type CRUDRouteSecurityConfig struct {
	Module   string
	Resource string
}

// CRUDRouteBinding binds a base path to a concrete CRUD handler surface and
// optional per-operation runtime middleware.
type CRUDRouteBinding struct {
	Path        string
	Handlers    CRUDHandlers[struct{}]
	Middlewares CRUDRouteMiddlewares
}

// SpecCheckedCRUDRouteConfig binds spec-backed repository construction to a
// CRUD handler constructor and standard CRUD route registration.
//
// Composition contract:
//   - Keeps the common bootstrap shape "repo spec -> CRUD handler -> standard
//     CRUD routes" inside base instead of repeating it in modules.
//   - The module still owns the handler constructor and route middleware
//     policy.
type SpecCheckedCRUDRouteConfig[T any, ID comparable, K comparable, Repo any] struct {
	Path        string
	Spec        repository.Spec[T, ID, K]
	NewHandler  func(Repo) (CRUDHandler, error)
	Middlewares CRUDRouteMiddlewares
}

// BuildCRUDRoutes creates route definitions for the configured CRUD handlers.
//
// FRAMEWORK-EXTENSION-POINT:
// New resource modules should use this helper or httpx.Resource.Register so
// CRUD route shape remains consistent across generated services.
func BuildCRUDRoutes[Deps any](cfg CRUDRouteConfig[Deps]) []RouteDef[Deps] {
	tag := cfg.Tag
	if tag == "" {
		tag = inferTag(cfg.BasePath)
	}
	namePrefix := cfg.NamePrefix
	if namePrefix == "" {
		namePrefix = toTitle(singular(tag))
	}
	basePath := strings.TrimSuffix(cfg.BasePath, "/")
	itemPath := basePath + "/:id"

	routes := make([]RouteDef[Deps], 0, 6)
	if cfg.Handlers.Create != nil {
		doc := cfg.DocBuilder.CreateDoc(tag, namePrefix+"CreateRequest", namePrefix+"Response", 0)
		routes = append(routes, RouteDef[Deps]{
			Name:     namePrefix + "Create",
			Method:   "POST",
			Path:     basePath,
			Handler:  cfg.Handlers.Create,
			Doc:      withTenantHeader(doc, cfg.Defaults.TenantHeader, cfg.Defaults.TenantRequired),
			Security: standardCRUDRouteSecurity(cfg.Security, "POST"),
		})
	}
	if cfg.Handlers.List != nil {
		doc := cfg.DocBuilder.ListDoc(tag, namePrefix+"ListResponse", cfg.Defaults.RootFields, cfg.Defaults.RelationFilterFields, cfg.Defaults.SelectFields, cfg.Defaults.IncludeAliases)
		if cfg.Defaults.QueryMaxCost > 0 {
			costDesc := "Query cost budget: max " + strconv.Itoa(cfg.Defaults.QueryMaxCost) + "."
			if doc.Description == "" {
				doc.Description = costDesc
			} else {
				doc.Description += " " + costDesc
			}
		}
		if cfg.Defaults.SoftDeleteParam != "" {
			doc.Params = append(doc.Params, swaggerparams.RouteParam{
				Name:        cfg.Defaults.SoftDeleteParam,
				In:          "query",
				Type:        "bool",
				Required:    false,
				Description: "Include soft-deleted records",
			})
		}
		routes = append(routes, RouteDef[Deps]{
			Name:     namePrefix + "List",
			Method:   "GET",
			Path:     basePath,
			Handler:  cfg.Handlers.List,
			Doc:      withTenantHeader(doc, cfg.Defaults.TenantHeader, cfg.Defaults.TenantRequired),
			Security: standardCRUDRouteSecurity(cfg.Security, "GET"),
		})
	}
	if cfg.Handlers.GetByID != nil {
		doc := cfg.DocBuilder.GetDoc(tag, namePrefix+"Response")
		routes = append(routes, RouteDef[Deps]{
			Name:     namePrefix + "Get",
			Method:   "GET",
			Path:     itemPath,
			Handler:  cfg.Handlers.GetByID,
			Doc:      withTenantHeader(doc, cfg.Defaults.TenantHeader, cfg.Defaults.TenantRequired),
			Security: standardCRUDRouteSecurity(cfg.Security, "GET"),
		})
	}
	if cfg.Handlers.Update != nil {
		doc := cfg.DocBuilder.UpdateDoc(tag, namePrefix+"UpdateRequest", namePrefix+"Response")
		routes = append(routes, RouteDef[Deps]{
			Name:     namePrefix + "Update",
			Method:   "PUT",
			Path:     itemPath,
			Handler:  cfg.Handlers.Update,
			Doc:      withTenantHeader(doc, cfg.Defaults.TenantHeader, cfg.Defaults.TenantRequired),
			Security: standardCRUDRouteSecurity(cfg.Security, "PUT"),
		})
	}
	if cfg.Handlers.Patch != nil {
		doc := cfg.DocBuilder.PatchDoc(tag, namePrefix+"PatchRequest", namePrefix+"Response")
		routes = append(routes, RouteDef[Deps]{
			Name:     namePrefix + "Patch",
			Method:   "PATCH",
			Path:     itemPath,
			Handler:  cfg.Handlers.Patch,
			Doc:      withTenantHeader(doc, cfg.Defaults.TenantHeader, cfg.Defaults.TenantRequired),
			Security: standardCRUDRouteSecurity(cfg.Security, "PATCH"),
		})
	}
	if cfg.Handlers.Delete != nil {
		doc := cfg.DocBuilder.DeleteDoc(tag)
		routes = append(routes, RouteDef[Deps]{
			Name:     namePrefix + "Delete",
			Method:   "DELETE",
			Path:     itemPath,
			Handler:  cfg.Handlers.Delete,
			Doc:      withTenantHeader(doc, cfg.Defaults.TenantHeader, cfg.Defaults.TenantRequired),
			Security: standardCRUDRouteSecurity(cfg.Security, "DELETE"),
		})
	}
	if cfg.Handlers.Archive != nil {
		doc := cfg.DocBuilder.ArchiveDoc(tag)
		routes = append(routes, RouteDef[Deps]{
			Name:     namePrefix + "Archive",
			Method:   "POST",
			Path:     itemPath + "/archive",
			Handler:  cfg.Handlers.Archive,
			Doc:      withTenantHeader(doc, cfg.Defaults.TenantHeader, cfg.Defaults.TenantRequired),
			Security: standardCRUDActionSecurity(cfg.Security, ActionDelete),
		})
	}
	if cfg.Handlers.Restore != nil {
		doc := cfg.DocBuilder.RestoreDoc(tag)
		routes = append(routes, RouteDef[Deps]{
			Name:     namePrefix + "Restore",
			Method:   "POST",
			Path:     itemPath + "/restore",
			Handler:  cfg.Handlers.Restore,
			Doc:      withTenantHeader(doc, cfg.Defaults.TenantHeader, cfg.Defaults.TenantRequired),
			Security: standardCRUDActionSecurity(cfg.Security, ActionWrite),
		})
	}
	return routes
}

// StandardCRUDRouteMiddlewares returns the base-owned permission middleware
// surface for standard generated CRUD routes.
func StandardCRUDRouteMiddlewares(module string, resource string) CRUDRouteMiddlewares {
	read := string(ResourceAction(module, resource, ActionRead, "read "+resource).Code)
	write := string(ResourceAction(module, resource, ActionWrite, "write "+resource).Code)
	remove := string(ResourceAction(module, resource, ActionDelete, "delete "+resource).Code)
	return CRUDPermissionMiddlewares(read, write, remove)
}

// ExactStandardCRUDRouteMiddlewares returns the base-owned exact-permission
// middleware surface for public CRUD routes. Unlike the compatibility standard
// middleware, namespace and resource wildcard grants never satisfy this policy.
func ExactStandardCRUDRouteMiddlewares(module string, resource string) CRUDRouteMiddlewares {
	read := string(ResourceAction(module, resource, ActionRead, "read "+resource).Code)
	write := string(ResourceAction(module, resource, ActionWrite, "write "+resource).Code)
	remove := string(ResourceAction(module, resource, ActionDelete, "delete "+resource).Code)
	return ExactCRUDPermissionMiddlewares(read, write, remove)
}

// ExactReadStandardCRUDRouteMiddlewares requires an exact Auth grant for list
// and get-by-ID operations while retaining compatibility matching for writes
// and deletes.
func ExactReadStandardCRUDRouteMiddlewares(module string, resource string) CRUDRouteMiddlewares {
	read := string(ResourceAction(module, resource, ActionRead, "read "+resource).Code)
	write := string(ResourceAction(module, resource, ActionWrite, "write "+resource).Code)
	remove := string(ResourceAction(module, resource, ActionDelete, "delete "+resource).Code)
	middlewares := CRUDPermissionMiddlewares(read, write, remove)
	middlewares.List = RequireExactPermissionMiddleware(read)
	middlewares.GetByID = RequireExactPermissionMiddleware(read)
	return middlewares
}

// StandardCRUDRouteBinding creates an authored CRUD binding with the same
// permission contract used by monkgen-generated route registries.
func StandardCRUDRouteBinding(module, resource, path string, handlers CRUDHandlers[struct{}]) CRUDRouteBinding {
	return CRUDRouteBinding{
		Path:        path,
		Handlers:    handlers,
		Middlewares: StandardCRUDRouteMiddlewares(module, resource),
	}
}

// ExactStandardCRUDRouteBinding creates a CRUD binding whose operation grants
// must match the exact generated permission code.
func ExactStandardCRUDRouteBinding(module, resource, path string, handlers CRUDHandlers[struct{}]) CRUDRouteBinding {
	return CRUDRouteBinding{
		Path:        path,
		Handlers:    handlers,
		Middlewares: ExactStandardCRUDRouteMiddlewares(module, resource),
	}
}

// CRUDPermissionMiddlewares returns base-owned CRUD permission middleware for
// explicit read/write/delete permission codes.
func CRUDPermissionMiddlewares(readPermission string, writePermission string, deletePermission string) CRUDRouteMiddlewares {
	return CRUDRouteMiddlewares{
		Create:  RequirePermissionMiddleware(writePermission),
		List:    RequirePermissionMiddleware(readPermission),
		GetByID: RequirePermissionMiddleware(readPermission),
		Update:  RequirePermissionMiddleware(writePermission),
		Patch:   RequirePermissionMiddleware(writePermission),
		Delete:  RequirePermissionMiddleware(deletePermission),
		Archive: RequirePermissionMiddleware(deletePermission),
		Restore: RequirePermissionMiddleware(writePermission),
	}
}

// ExactCRUDPermissionMiddlewares returns CRUD middleware that rejects
// namespace and resource wildcard grants for every operation.
func ExactCRUDPermissionMiddlewares(readPermission string, writePermission string, deletePermission string) CRUDRouteMiddlewares {
	return CRUDRouteMiddlewares{
		Create:  RequireExactPermissionMiddleware(writePermission),
		List:    RequireExactPermissionMiddleware(readPermission),
		GetByID: RequireExactPermissionMiddleware(readPermission),
		Update:  RequireExactPermissionMiddleware(writePermission),
		Patch:   RequireExactPermissionMiddleware(writePermission),
		Delete:  RequireExactPermissionMiddleware(deletePermission),
		Archive: RequireExactPermissionMiddleware(deletePermission),
		Restore: RequireExactPermissionMiddleware(writePermission),
	}
}

// RequirePermissionMiddleware wraps one route with the standard claims-based
// permission check.
func RequirePermissionMiddleware(permission string) CRUDRouteMiddleware {
	return func(next gin.HandlerFunc) gin.HandlerFunc {
		guard := RequirePermissionClaimsHandler(PermissionClaimsPolicy{
			RequiredPermission:      permission,
			PermissionDeniedCode:    "auth.permission_denied",
			PermissionDeniedMessage: "missing required permission",
		}, nil, next)
		return func(c *gin.Context) {
			c.Request = c.Request.WithContext(repository.WithAuthorizedPermission(c.Request.Context(), permission))
			if PermissionAlreadySatisfied(c) {
				next(c)
				return
			}
			guard(c)
		}
	}
}

// RequireExactPermissionMiddleware protects high-risk governed routes whose
// exact Auth-catalog grant must be present. Namespace and resource wildcard
// grants deliberately do not satisfy this policy.
func RequireExactPermissionMiddleware(permission string) CRUDRouteMiddleware {
	return func(next gin.HandlerFunc) gin.HandlerFunc {
		guard := RequirePermissionClaimsHandler(PermissionClaimsPolicy{
			RequiredPermission:      permission,
			ExactPermission:         true,
			PermissionDeniedCode:    "auth.permission_denied",
			PermissionDeniedMessage: "missing exact required permission",
		}, nil, next)
		return func(c *gin.Context) {
			c.Request = c.Request.WithContext(repository.WithAuthorizedPermission(c.Request.Context(), permission))
			guard(c)
		}
	}
}

const permissionSatisfiedContextKey = "httpx.permission_satisfied"

// MarkPermissionSatisfied records that an upstream route-level authorization
// decision already accepted the request. Generated CRUD middleware uses this to
// avoid requiring a second generated permission code after a module-specific
// route policy has already passed.
func MarkPermissionSatisfied(c *gin.Context) {
	if c == nil {
		return
	}
	c.Set(permissionSatisfiedContextKey, true)
}

// PermissionAlreadySatisfied reports whether an upstream route-level
// authorization decision already accepted the request.
func PermissionAlreadySatisfied(c *gin.Context) bool {
	if c == nil {
		return false
	}
	value, ok := c.Get(permissionSatisfiedContextKey)
	if !ok {
		return false
	}
	allowed, _ := value.(bool)
	return allowed
}

func standardCRUDRouteSecurity(cfg CRUDRouteSecurityConfig, method string) RouteSecurity {
	if strings.TrimSpace(cfg.Module) == "" || strings.TrimSpace(cfg.Resource) == "" {
		return RouteSecurity{}
	}
	action := ActionWrite
	switch method {
	case "GET", "HEAD", "OPTIONS":
		action = ActionRead
	case "DELETE":
		action = ActionDelete
	}
	return RouteSecurity{
		Permission: ResourceAction(cfg.Module, cfg.Resource, action, "").Code,
	}
}

func standardCRUDActionSecurity(cfg CRUDRouteSecurityConfig, action PermissionAction) RouteSecurity {
	if strings.TrimSpace(cfg.Module) == "" || strings.TrimSpace(cfg.Resource) == "" {
		return RouteSecurity{}
	}
	return RouteSecurity{
		Permission: ResourceAction(cfg.Module, cfg.Resource, action, "").Code,
	}
}

// AdaptCRUDHandler exposes a concrete CRUDHandler through the optional
// CRUDHandlers surface used by runtime route registration helpers.
func AdaptCRUDHandler(handler CRUDHandler) CRUDHandlers[struct{}] {
	if handler == nil {
		return CRUDHandlers[struct{}]{}
	}
	handlers := CRUDHandlers[struct{}]{
		Create:  func(struct{}) gin.HandlerFunc { return handler.Create },
		List:    func(struct{}) gin.HandlerFunc { return handler.List },
		GetByID: func(struct{}) gin.HandlerFunc { return handler.GetByID },
		Update:  func(struct{}) gin.HandlerFunc { return handler.Update },
		Patch:   func(struct{}) gin.HandlerFunc { return handler.Patch },
		Delete:  func(struct{}) gin.HandlerFunc { return handler.Delete },
	}
	if lifecycle, ok := any(handler).(CRUDHandlerArchiveRestore); ok {
		handlers.Archive = func(struct{}) gin.HandlerFunc { return lifecycle.Archive }
		handlers.Restore = func(struct{}) gin.HandlerFunc { return lifecycle.Restore }
	}
	return handlers
}

// AdaptCRUDHandlerReadOnly exposes list/get operations while omitting every
// mutation and lifecycle route.
func AdaptCRUDHandlerReadOnly(handler CRUDHandlerReadOnly) CRUDHandlers[struct{}] {
	if handler == nil {
		return CRUDHandlers[struct{}]{}
	}
	return CRUDHandlers[struct{}]{
		List:    func(struct{}) gin.HandlerFunc { return handler.List },
		GetByID: func(struct{}) gin.HandlerFunc { return handler.GetByID },
	}
}

// AdaptCRUDHandlerNoDelete exposes a create/list/get/update/patch handler
// through the optional CRUDHandlers surface used by route registration
// helpers.
func AdaptCRUDHandlerNoDelete(handler CRUDHandlerNoDelete) CRUDHandlers[struct{}] {
	if handler == nil {
		return CRUDHandlers[struct{}]{}
	}
	return CRUDHandlers[struct{}]{
		Create:  func(struct{}) gin.HandlerFunc { return handler.Create },
		List:    func(struct{}) gin.HandlerFunc { return handler.List },
		GetByID: func(struct{}) gin.HandlerFunc { return handler.GetByID },
		Update:  func(struct{}) gin.HandlerFunc { return handler.Update },
		Patch:   func(struct{}) gin.HandlerFunc { return handler.Patch },
	}
}

// AdaptCRUDHandlerNoUpdate exposes a create/list/get/patch/delete handler
// through the optional CRUDHandlers surface used by route registration
// helpers.
func AdaptCRUDHandlerNoUpdate(handler CRUDHandlerNoUpdate) CRUDHandlers[struct{}] {
	if handler == nil {
		return CRUDHandlers[struct{}]{}
	}
	return CRUDHandlers[struct{}]{
		Create:  func(struct{}) gin.HandlerFunc { return handler.Create },
		List:    func(struct{}) gin.HandlerFunc { return handler.List },
		GetByID: func(struct{}) gin.HandlerFunc { return handler.GetByID },
		Patch:   func(struct{}) gin.HandlerFunc { return handler.Patch },
		Delete:  func(struct{}) gin.HandlerFunc { return handler.Delete },
	}
}

// AdaptCRUDHandlerCreateListGetByID exposes a create/list/get handler through
// the optional CRUDHandlers surface used by route registration helpers.
func AdaptCRUDHandlerCreateListGetByID(handler CRUDHandlerCreateListGetByID) CRUDHandlers[struct{}] {
	if handler == nil {
		return CRUDHandlers[struct{}]{}
	}
	return CRUDHandlers[struct{}]{
		Create:  func(struct{}) gin.HandlerFunc { return handler.Create },
		List:    func(struct{}) gin.HandlerFunc { return handler.List },
		GetByID: func(struct{}) gin.HandlerFunc { return handler.GetByID },
	}
}

// RegisterCRUDRoutes attaches runtime CRUD routes for the provided handler set.
//
// Composition contract:
//   - Keeps standard CRUD verb/path wiring in base instead of module-local
//     Gin registration helpers.
//   - Supports partial CRUD surfaces by omitting handlers.
//   - Modules may still wrap operations with business-specific middleware such
//     as permission checks.
func RegisterCRUDRoutes(routes gin.IRoutes, basePath string, handlers CRUDHandlers[struct{}], middleware CRUDRouteMiddlewares) {
	basePath = strings.TrimSuffix(basePath, "/")
	itemPath := basePath + "/:id"
	registerCRUDRoute(routes, "POST", basePath, handlers.Create, middleware.Create)
	registerCRUDRoute(routes, "GET", basePath, handlers.List, middleware.List)
	registerCRUDRoute(routes, "GET", itemPath, handlers.GetByID, middleware.GetByID)
	registerCRUDRoute(routes, "PUT", itemPath, handlers.Update, middleware.Update)
	registerCRUDRoute(routes, "PATCH", itemPath, handlers.Patch, middleware.Patch)
	registerCRUDRoute(routes, "DELETE", itemPath, handlers.Delete, middleware.Delete)
	registerCRUDRoute(routes, "POST", itemPath+"/archive", handlers.Archive, middleware.Archive)
	registerCRUDRoute(routes, "POST", itemPath+"/restore", handlers.Restore, middleware.Restore)
}

// RegisterCRUDRouteBindings attaches multiple CRUD route sets to the provided
// route group. Bindings with zero-value handler surfaces register nothing.
func RegisterCRUDRouteBindings(routes gin.IRoutes, bindings ...CRUDRouteBinding) {
	for _, binding := range bindings {
		RegisterCRUDRoutes(routes, binding.Path, binding.Handlers, binding.Middlewares)
	}
}

// RegisterSpecCheckedCRUDRoutes constructs a spec-backed repository, resolves
// a CRUD handler from it, and registers the standard CRUD runtime routes.
//
// Composition contract:
//   - Bootstrap code should use this when the route shape is standard CRUD and
//     the only custom parts are the module-owned handler constructor and route
//     middleware policy.
func RegisterSpecCheckedCRUDRoutes[T any, ID comparable, K comparable, Repo any](
	routes gin.IRoutes,
	database repository.SpecDatabase,
	cfg SpecCheckedCRUDRouteConfig[T, ID, K, Repo],
) error {
	repoPort, err := repository.NewRepositoryPortFromSpecDatabaseChecked(database, cfg.Spec)
	if err != nil {
		return err
	}
	repo, ok := any(repoPort).(Repo)
	if !ok {
		return fmt.Errorf("spec-backed repository does not implement requested repository type for path %s", cfg.Path)
	}
	handler, err := cfg.NewHandler(repo)
	if err != nil {
		return err
	}
	RegisterCRUDRoutes(routes, cfg.Path, AdaptCRUDHandler(handler), cfg.Middlewares)
	return nil
}

func registerCRUDRoute(routes gin.IRoutes, method string, path string, factory func(struct{}) gin.HandlerFunc, wrapper CRUDRouteMiddleware) {
	if routes == nil || factory == nil {
		return
	}
	handler := factory(struct{}{})
	if wrapper != nil {
		handler = wrapper(handler)
	}
	handler = enforceRouteRequestBoundary(nil, handler)
	switch method {
	case "POST":
		routes.POST(path, handler)
	case "GET":
		routes.GET(path, handler)
	case "PUT":
		routes.PUT(path, handler)
	case "PATCH":
		routes.PATCH(path, handler)
	case "DELETE":
		routes.DELETE(path, handler)
	}
}

func withTenantHeader(doc swaggerparams.RouteDoc, header string, required bool) swaggerparams.RouteDoc {
	if header == "" {
		return doc
	}
	params := make([]swaggerparams.RouteParam, 0, len(doc.Params)+1)
	params = append(params, swaggerparams.RouteParam{
		Name:        header,
		In:          "header",
		Type:        "string",
		Required:    required,
		Description: "Tenant ID",
	})
	params = append(params, doc.Params...)
	doc.Params = params
	return doc
}

func inferTag(path string) string {
	path = strings.Trim(path, "/")
	if path == "" {
		return ""
	}
	parts := strings.Split(path, "/")
	if len(parts) == 0 {
		return ""
	}
	return parts[len(parts)-1]
}

func toTitle(value string) string {
	if value == "" {
		return ""
	}
	return strings.ToUpper(value[:1]) + value[1:]
}
