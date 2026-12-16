package staticcheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	basevalidation "github.com/irovee/starter-base/validation"
)

func TestStaticCheckRuleCodesAreRegistered(t *testing.T) {
	codes := basevalidation.CodeSet()
	for _, rule := range rules() {
		if _, ok := codes[rule.code]; !ok {
			t.Fatalf("staticcheck rule code %q must be registered in base validation registry", rule.code)
		}
	}
}

func TestValidateModuleRejectsForbiddenGinNew(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "router.go", `package app

import "github.com/gin-gonic/gin"

func router() *gin.Engine {
	return gin.New()
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "gin_new")
}

func TestValidateModuleExcludesOnlyRootInactiveTrees(t *testing.T) {
	forbidden := "package app\nimport \"github.com/gin-gonic/gin\"\nfunc router() *gin.Engine { return gin.New() }\n"
	dir := t.TempDir()
	for _, inactive := range []string{"archive", ".development_archive", ".worktrees"} {
		writeStaticCheckFile(t, dir, filepath.Join(inactive, "legacy", "router.go"), forbidden)
	}
	activePath := "internal/archive/router.go"
	writeStaticCheckFile(t, dir, activePath, forbidden)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	if len(report.Violations) != 1 || report.Violations[0].Code != "gin_new" || filepath.ToSlash(report.Violations[0].File) != activePath {
		t.Fatalf("inactive root or nested active production boundary drift: %#v", report.Violations)
	}
}

func TestSwaggerValidationExcludesOnlyRootInactiveTrees(t *testing.T) {
	removedSearch := `{"swagger":"2.0","paths":{"/v1/items":{"get":{"parameters":[{"name":"search","in":"query"}]}}}}`
	dir := t.TempDir()
	for _, inactive := range []string{"archive", ".development_archive", ".worktrees"} {
		writeStaticCheckFile(t, dir, filepath.Join(inactive, "docs", "swagger.json"), removedSearch)
	}
	writeStaticCheckFile(t, dir, "docs/swagger.json", removedSearch)
	writeStaticCheckFile(t, dir, "active/archive/docs/swagger.json", removedSearch)

	violations := validateSwaggerArtifacts(dir)
	if len(violations) != 4 {
		t.Fatalf("inactive root or active Swagger boundary drift: %#v", violations)
	}
	files := map[string]bool{}
	for _, violation := range violations {
		files[filepath.ToSlash(violation.File)] = true
	}
	if !files["docs/swagger.json"] || !files["active/archive/docs/swagger.json"] {
		t.Fatalf("canonical or nested active Swagger artifact was not scanned: %#v", violations)
	}
}

func TestValidateModuleAllowsAnnotatedGinNew(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "router.go", `package app

import "github.com/gin-gonic/gin"

func router() *gin.Engine {
	// base:allow-gin-new
	return gin.New()
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsIncompleteRouterConfig(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "router.go", `package app

import "github.com/irovee/starter-base/httpx"

func router() {
	_ = httpx.NewGinRouter(httpx.RouterConfig{})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_security_disabled")
	assertCode(t, report, "router_access_logs_disabled")
	assertCode(t, report, "router_readiness_missing")
}

func TestValidateModuleRejectsDirectJSONSuccess(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "handler.go", `package app

import "github.com/gin-gonic/gin"

func handler(c *gin.Context) {
	c.JSON(200, gin.H{"status": "ok"})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "direct_json_success")
}

func TestValidateModuleRejectsLocalWorkflowHTTPHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/workflow.go", `package handlers

import "github.com/gin-gonic/gin"

func bindWorkflowJSON(c *gin.Context, out any) bool {
	return true
}

func bindStrict(c *gin.Context, out any) bool {
	return true
}

func writeWorkflowResponse(c *gin.Context, payload any, err error) {
}

func writeWorkflowError(c *gin.Context, err error) {
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "workflow_http_helper_duplicate")
}

func TestValidateModuleRejectsLocalHTTPBodyReadGuard(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/body_guard.go", `package httpapi

import (
	"io"

	"github.com/gin-gonic/gin"
)

func rejectBodyFields(c *gin.Context) {
	_, _ = io.ReadAll(c.Request.Body)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "workflow_http_helper_duplicate")
}

func TestValidateModuleRejectsLocalTenantFromClaimsOrHeaderWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/security.go", `package httpapi

import "github.com/gin-gonic/gin"

func tenantFromClaimsOrHeader() gin.HandlerFunc {
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_tenant_helper_duplicate")
}

func TestValidateModuleRejectsLocalTenantFromHeaderWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/security.go", `package httpapi

import "github.com/gin-gonic/gin"

func tenantFromHeader() gin.HandlerFunc {
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_tenant_helper_duplicate")
}

func TestValidateModuleRejectsDirectSwaggerUIRegistration(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"github.com/gin-gonic/gin"
)

func NewRouter() *gin.Engine {
	r := gin.New()
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	return r
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_swagger_ui_registration_duplicate")
}

func TestValidateModuleRejectsNilCheckCRUDRouteWiring(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

type deps struct{
	Item httpx.CRUDHandler
}

func router(d deps, v1 any) {
	if d.Item != nil {
		httpx.RegisterCRUDRoutes(v1.(interface{ POST(string, ...any) }), "/items", httpx.AdaptCRUDHandler(d.Item), httpx.CRUDRouteMiddlewares{})
	}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_crud_route_binding_duplicate")
}

func TestValidateModuleRejectsDirectClaimsFromContextOutsideHandlers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/security.go", `package httpapi

import (
	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/auth"
)

func middleware(c *gin.Context) {
	_, _ = auth.ClaimsFromContext(c.Request.Context())
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_auth_context_helper_duplicate")
}

func TestValidateModuleRejectsLocalHTTPPermissionHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/permissions.go", `package httpapi

func hasPermission(items []string, want string) bool {
	return false
}

func splitPermissionHeader(raw string) []string {
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_permission_helper_duplicate")
}

func TestValidateModuleRejectsLocalEducationPermissionHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/authz.go", `package httpapi

func hasEducationPermission(raw string, want string) bool {
	return false
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_permission_helper_duplicate")
}

func TestValidateModuleRejectsOrderedRouteHeaderPermissionWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/authz.go", `package httpapi

import (
	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/auth"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/httpx"
)

var educationPermissionRules []httpx.RouteRule[string]

func requireEducationPermission() gin.HandlerFunc {
	return func(c *gin.Context) {
		permission, ok := httpx.MatchRouteRule(c.Request.Method, c.FullPath(), educationPermissionRules)
		if !ok {
			c.Next()
			return
		}
		if auth.PermissionInHeader(c.GetHeader("X-PERMISSIONS"), permission) {
			c.Next()
			return
		}
		httpx.WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, baseerrors.CodeAuthForbidden, "missing permission", nil), nil)
		c.Abort()
	}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_permission_helper_duplicate")
}

func TestValidateModuleRejectsWorkflowPermissionGuardWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/authz.go", `package httpapi

import (
	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/httpx"
)

func requestHasPermission(c *gin.Context, permission string) bool {
	return false
}

func requireAnyPermission(permissions ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, permission := range permissions {
			if requestHasPermission(c, permission) {
				c.Next()
				return
			}
		}
		httpx.WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, baseerrors.CodeAuthForbidden, "missing permission", nil), nil)
		c.Abort()
	}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_permission_helper_duplicate")
}

func TestValidateModuleRejectsExactRouteAnyPermissionWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/route_permissions.go", `package httpapi

import (
	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/httpx"
)

type routePermissionRule struct {
	Permissions []string
}

func requestHasPermission(c *gin.Context, permission string) bool {
	return false
}

func explicitRoutePermissionGuard() gin.HandlerFunc {
	return httpx.RequireExactRouteRule(httpx.ExactRouteRuleConfig[routePermissionRule]{
		Authorize: func(c *gin.Context, rule routePermissionRule) bool {
			for _, permission := range rule.Permissions {
				if requestHasPermission(c, permission) {
					c.Set("route_permission", permission)
					return true
				}
			}
			httpx.WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, baseerrors.CodeAuthForbidden, "missing permission", nil), nil)
			return false
		},
	})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_permission_helper_duplicate")
}

func TestValidateModuleRejectsLocalHTTPCRUDRoutePolicyHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/route_permissions.go", `package httpapi

func appendCRUDPolicy() {
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_crud_route_policy_helper_duplicate")
}

func TestValidateModuleRejectsLocalHTTPCRUDRouteRegistrarHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/registry_routes.go", `package httpapi

func RegisterCRUD() {
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_crud_route_registrar_duplicate")
}

func TestValidateModuleRejectsHandwrittenCRUDRouteWiringOnCRUDHandlers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

type crudHandler interface {
	Create(any)
	List(any)
	GetByID(any)
	Patch(any)
	Delete(any)
}

type handlerSet struct {
	product crudHandler
}

func route(v1 any, handlers handlerSet) {
	v1.GET("/products", handlers.product.List)
	v1.POST("/products", handlers.product.Create)
	v1.GET("/products/:id", handlers.product.GetByID)
	v1.PATCH("/products/:id", handlers.product.Patch)
	v1.DELETE("/products/:id", handlers.product.Delete)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_crud_route_registrar_duplicate")
}

func TestValidateModuleRejectsLocalBlockedCRUDWriteHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	"github.com/irovee/starter-base/httpx"
	baseerrors "github.com/irovee/starter-base/errors"
)

func disabledGeneratedWrite(code string, msg string) any {
	return func(c any) {
		httpx.WriteError(c, baseerrors.NewWithCode(baseerrors.KindConflict, code, msg, nil), nil)
	}
}

type crudHandler interface {
	List(any)
	GetByID(any)
	Patch(any)
	Delete(any)
}

type handlerSet struct {
	order crudHandler
}

func route(v1 any, handlers handlerSet) {
	v1.GET("/orders", handlers.order.List)
	v1.POST("/orders", disabledGeneratedWrite("x", "y"))
	v1.GET("/orders/:id", handlers.order.GetByID)
	v1.PATCH("/orders/:id", disabledGeneratedWrite("x", "y"))
		v1.DELETE("/orders/:id", disabledGeneratedWrite("x", "y"))
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_crud_route_policy_helper_duplicate")
}

func TestValidateModuleRejectsLocalForbiddenPatchPolicyHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func rejectInventoryLevelDirectPatch(next any) any {
	return func(c any) {
		if !httpx.RejectForbiddenJSONFields(c, httpx.ForbiddenBodyFieldPolicy{}, "reserved", "committed") {
			return
		}
		next(c)
	}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_crud_route_policy_helper_duplicate")
}

func TestValidateModuleRejectsRouteTimeCustomHandlerSetConstruction(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

type handlerSet struct{}

func buildCustomHandlers(any) (handlerSet, error) { return handlerSet{}, nil }

func Routes() []any {
	return []any{
		func(deps any) any {
			handlers, err := buildCustomHandlers(deps)
			_, _ = handlers, err
			return nil
		},
	}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_route_handler_construction_duplicate")
}

func TestValidateModuleRejectsTenantGuardedCRUDHandlerDuplication(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/user_handler.go", `package handlers

import "github.com/irovee/starter-base/httpx"

type Entity struct{}
type FilterField string
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}
type Response struct{}
type Service interface {
	ListByUser(any, string, string, any) ([]Response, error)
}
type AccessGuard interface{}

func NewUserHandler(service Service, accessGuard AccessGuard) any {
	_, _ = httpx.NewResourceFromDomainConfig[Entity, string, FilterField, CreateRequest, UpdateRequest, PatchRequest, Response](service, httpx.DomainHTTPConfig[FilterField, Response]{})
	return nil
}

func ensureTenantMember(...any) error { return nil }
func resolveTenantForRecord(...any) (string, error) { return "", nil }

func (h *UserHandler) Create() { _ = ensureTenantMember(nil, nil, "", "") }
func (h *UserHandler) List() { _, _ = h.service.ListByUser(nil, "", "", nil) }
func (h *UserHandler) GetByID() { _, _ = resolveTenantForRecord(nil, nil, "", "", "") }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_tenant_guarded_crud_handler_duplicate")
}

func TestValidateModuleAllowsBaseTenantGuardedCRUDHandler(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/user_handler.go", `package handlers

import "github.com/irovee/starter-base/httpx"

type Entity struct{}
type FilterField string
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}
type Response struct{}
type Service interface {
	ListByUser(any, string, string, any) ([]Response, error)
}
type AccessGuard interface{}

type UserHandler struct {
	*httpx.TenantGuardedListCRUDHandler[Entity, FilterField, CreateRequest, UpdateRequest, PatchRequest, Response]
}

func NewUserHandler(service Service, accessGuard AccessGuard) any {
	_, _ = httpx.NewTenantGuardedListCRUDHandler(httpx.TenantGuardedListCRUDHandlerConfig[Entity, FilterField, CreateRequest, UpdateRequest, PatchRequest, Response]{})
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsRouteTimeHandlerConstruction(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "example.com/app/internal/api/httpapi/handlers"

func Routes() []any {
	return []any{
		func(deps any) any {
			handler, _ := handlers.NewWorkflowHandler(deps)
			_ = handler
			return nil
		},
	}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_route_handler_construction_duplicate")
}

func TestValidateModuleAllowsPrebuiltHandlerSetRoutes(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

type handlerSet struct {
	workflow any
}

func Routes() []any {
	return []any{
		func(deps handlerSet) any {
			_ = deps.workflow
			return nil
		},
	}
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsLocalHTTPExactRoutePolicyHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/route_permissions.go", `package httpapi

func appendPolicy() {
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_exact_route_policy_helper_duplicate")
}

func TestValidateModuleRejectsMapperOnlyHTTPCRUDResourceConstructors(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/item_handler.go", `package handlers

import (
	"context"

	"github.com/irovee/starter-base/httpx"
)

func NewItemHandler(repo any) (httpx.CRUDHandler, error) {
	_, err := httpx.NewStringIDAuditCRUDDomainResource(httpx.CRUDDomainResourceConfig[
		struct{},
		string,
		struct{},
		struct{},
		struct{},
		struct{},
	]{
		Create: func(ctx context.Context, req struct{}) (*struct{}, error) {
			return mapCreate(req), nil
		},
		Update: func(ctx context.Context, entity *struct{}, req struct{}) error {
			mapUpdate(entity, req)
			return nil
		},
		Patch: func(ctx context.Context, entity *struct{}, req struct{}) error {
			mapPatch(entity, req)
			return nil
		},
		Response: func(ctx context.Context, entity *struct{}) struct{} {
			return mapResponse(entity)
		},
	})
	return nil, err
}

func mapCreate(req struct{}) *struct{} { return &struct{}{} }
func mapUpdate(entity *struct{}, req struct{}) {}
func mapPatch(entity *struct{}, req struct{}) {}
func mapResponse(entity *struct{}) struct{} { return struct{}{} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_mapped_crud_resource_constructor_duplicate")
}

func TestValidateModuleRejectsPublicMappedCRUDHTTPResourceLiteral(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/thing_handler.go", `package handlers

import "github.com/irovee/starter-base/httpx"

func NewThingHandler(repo any, httpCfg any) (any, error) {
	return httpx.NewMappedStringIDAuditCRUDDomainResource(httpx.MappedCRUDDomainResourceConfig[
		struct{},
		string,
		struct{},
		struct{},
		struct{},
		struct{},
	]{
		Repo:         repo,
		HTTP:         httpCfg,
		CreateMapper: mapCreate,
		UpdateMapper: mapUpdate,
		PatchMapper:  mapPatch,
		ToResponse:   mapResponse,
		Public:       true,
	})
}

func mapCreate(req struct{}) *struct{} { return &struct{}{} }
func mapUpdate(entity *struct{}, req struct{}) {}
func mapPatch(entity *struct{}, req struct{}) {}
func mapResponse(entity *struct{}) struct{} { return struct{}{} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_mapped_crud_resource_constructor_duplicate")
}

func TestValidateModuleRejectsMapperOnlyCRUDHTTPResourceRegistrarOutsideHandlers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/thing_routes.go", `package httpapi

import (
	"context"

	"github.com/irovee/starter-base/httpx"
)

func registerThing(repo any, routes any, path string) error {
	resource, err := httpx.NewStringIDAuditCRUDDomainResource(httpx.CRUDDomainResourceConfig[
		struct{},
		string,
		struct{},
		struct{},
		struct{},
		struct{},
	]{
		Repo: repo,
		Create: func(ctx context.Context, req struct{}) (*struct{}, error) {
			return mapCreate(req), nil
		},
		Update: func(ctx context.Context, entity *struct{}, req struct{}) error {
			mapUpdate(entity, req)
			return nil
		},
		Patch: func(ctx context.Context, entity *struct{}, req struct{}) error {
			mapPatch(entity, req)
			return nil
		},
		Response: func(ctx context.Context, entity *struct{}) struct{} {
			return mapResponse(entity)
		},
		Public: true,
		HTTP:   httpx.DomainHTTPConfig[string, struct{}]{},
	})
	if err != nil {
		return err
	}
	_ = routes
	_ = path
	_ = resource
	return nil
}

func mapCreate(req struct{}) *struct{} { return &struct{}{} }
func mapUpdate(entity *struct{}, req struct{}) {}
func mapPatch(entity *struct{}, req struct{}) {}
func mapResponse(entity *struct{}) struct{} { return struct{}{} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_mapped_crud_resource_constructor_duplicate")
}

func TestValidateModuleRejectsValidatedPublicMappedCRUDHTTPResourceLiteral(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/thing_handler.go", `package handlers

import (
	"context"

	"github.com/irovee/starter-base/httpx"
)

func NewThingHandler(repo any, httpCfg any) (any, error) {
	return httpx.NewMappedStringIDAuditCRUDDomainResource(httpx.MappedCRUDDomainResourceConfig[
		struct{},
		string,
		struct{},
		struct{},
		struct{},
		struct{},
	]{
		Repo:         repo,
		HTTP:         httpCfg,
		CreateMapper: mapCreate,
		UpdateMapper: mapUpdate,
		PatchMapper:  mapPatch,
		ToResponse:   mapResponse,
		Validate:     validateThing,
		Public:       true,
	})
}

func mapCreate(req struct{}) *struct{} { return &struct{}{} }
func mapUpdate(entity *struct{}, req struct{}) {}
func mapPatch(entity *struct{}, req struct{}) {}
func mapResponse(entity *struct{}) struct{} { return struct{}{} }
func validateThing(context.Context, *struct{}) error { return nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_mapped_crud_resource_constructor_duplicate")
}

func TestValidateModuleRejectsPlainPublicCRUDHandlerConstructorWhenGeneratedHandlersExist(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) {
	return GeneratedCRUDHandlers{}, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/item_handler.go", `package handlers

import "github.com/irovee/starter-base/httpx"

func NewItemHandler(repo any, httpCfg any, create any, update any, patch any, response any) (any, error) {
	return httpx.NewPublicMappedStringIDAuditCRUDDomainResource(repo, httpCfg, create, update, patch, response)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "http_mapped_crud_resource_constructor_duplicate")
}

func TestValidateModuleAllowsCustomPublicCRUDHandlerWithHooksWhenGeneratedHandlersExist(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) {
	return GeneratedCRUDHandlers{}, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/item_handler.go", `package handlers

import "github.com/irovee/starter-base/httpx"

func NewItemHandler(repo any, cfg any) (any, error) {
	return httpx.NewPublicMappedStringIDAuditCRUDDomainResourceWithHooks(cfg)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertNoCode(t, report, "http_mapped_crud_resource_constructor_duplicate")
}

func TestValidateModuleRejectsLocalCRUDUseCaseWrapperStruct(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/document/crud.go", `package document

import "github.com/irovee/starter-base/usecase"

type CRUDUseCase struct {
	*usecase.CRUDUseCase[struct{}, string, string, struct{}, struct{}, struct{}, struct{}]
}

func NewCRUDUseCase(repo any) (*CRUDUseCase, error) {
	base, err := usecase.NewPublicMappedStringIDAuditDomainCRUDUseCase(
		repo,
		mapCreate,
		mapUpdate,
		mapPatch,
		mapResponse,
	)
	if err != nil {
		return nil, err
	}
	return &CRUDUseCase{CRUDUseCase: base}, nil
}

func mapCreate(req struct{}) *struct{} { return &struct{}{} }
func mapUpdate(entity *struct{}, req struct{}) {}
func mapPatch(entity *struct{}, req struct{}) {}
func mapResponse(entity *struct{}) struct{} { return struct{}{} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "crud_constructor_wrapper_duplicate")
}

func TestValidateModuleRejectsRegisteredPublicMappedCRUDUseCaseAssembly(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/user_usecase.go", `package usecase

import (
	base "github.com/irovee/starter-base"
	baseusecase "github.com/irovee/starter-base/usecase"
)

type Entity struct{}
type FilterField string

func build(app *base.App, repo any) (any, error) {
	return base.NewRegisteredMappedStringIDAuditDomainCRUDUseCase(app, "example", baseusecase.MappedDomainCRUDConfig[
		Entity,
		FilterField,
		struct{},
		struct{},
		struct{},
		struct{},
	]{
		Repo:         repo,
		CreateMapper: mapCreate,
		UpdateMapper: mapUpdate,
		PatchMapper:  mapPatch,
		ToResponse:   mapResponse,
		Public:       true,
	}, base.RegisteredCRUDHookNames{
		BeforeCreate: "entity.before_create",
	})
}

func mapCreate(req struct{}) *Entity { return &Entity{} }
func mapUpdate(entity *Entity, req struct{}) {}
func mapPatch(entity *Entity, req struct{}) {}
func mapResponse(entity *Entity) struct{} { return struct{}{} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "crud_constructor_wrapper_duplicate")
}

func TestValidateModuleRejectsSpecCheckedRepoPlusPublicCRUDUseCaseAssembly(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"github.com/irovee/starter-base/repository"
	baseusecase "github.com/irovee/starter-base/usecase"
	"gorm.io/gorm"
)

type Entity struct{}
type FilterField string

var entitySpec repository.Spec[Entity, string, FilterField]

func build(db *gorm.DB) (any, error) {
	entityRepo, err := repository.NewRepositoryPortFromSpecChecked(db, entitySpec)
	if err != nil {
		return nil, err
	}
	return baseusecase.NewPublicMappedStringIDAuditDomainCRUDUseCase(
		entityRepo,
		mapCreate,
		mapUpdate,
		mapPatch,
		mapResponse,
	)
}

func mapCreate(req struct{}) *Entity { return &Entity{} }
func mapUpdate(entity *Entity, req struct{}) {}
func mapPatch(entity *Entity, req struct{}) {}
func mapResponse(entity *Entity) struct{} { return struct{}{} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "crud_constructor_wrapper_duplicate")
}

func TestValidateModuleRejectsBootstrapLocalSpecCheckedRepositoryConstruction(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

type Entity struct{}
type FilterField string

var entitySpec repository.Spec[Entity, string, FilterField]

func build(db *gorm.DB) (any, error) {
	entityRepo, err := repository.NewRepositoryPortFromSpecChecked(db, entitySpec)
	if err != nil {
		return nil, err
	}
	return entityRepo, nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "spec_checked_repository_bootstrap_duplicate")
}

func TestValidateModuleAllowsBaseDBSpecCheckedRepositoryHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

type Entity struct{}
type FilterField string

var entitySpec repository.Spec[Entity, string, FilterField]

func build(db *gorm.DB) (any, error) {
	entityRepo, err := basedb.NewSpecCheckedRepository(db, entitySpec)
	if err != nil {
		return nil, err
	}
	return entityRepo, nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDirectSpecCheckedRepositoryCallsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

type Entity struct{}
type FilterField string

var entitySpec repository.Spec[Entity, string, FilterField]

func build(db *gorm.DB) error {
	entityRepo, err := basedb.NewSpecCheckedRepository(db, entitySpec)
	if err != nil {
		return err
	}
	_ = entityRepo
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "spec_checked_repository_bootstrap_duplicate")
}

func TestValidateModuleAllowsSpecCheckedRepositorySlotsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

type Entity struct{}
type FilterField string

var entitySpec repository.Spec[Entity, string, FilterField]

func build(db *gorm.DB) error {
	entityRepo := basedb.NewSpecCheckedRepositorySlot(entitySpec)
	if err := basedb.LoadSpecCheckedRepositories(db, entityRepo); err != nil {
		return err
	}
	_ = entityRepo.Value()
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDirectCheckedValueConstructorBatchesInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"github.com/yourorg/module/internal/repository/postgres"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooRepo, err := postgres.NewFooRepository(db)
	if err != nil {
		return err
	}
	barRepo, err := postgres.NewBarRepository(db)
	if err != nil {
		return err
	}
	_, _ = fooRepo, barRepo
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleRejectsDirectRepoConstructionInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/service"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooSvc := service.FooService{
		Repo: &postgres.FooRepository{DB: db},
	}
	_ = fooSvc
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleAllowsCheckedValueSlotsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooRepo := basedb.NewCheckedValueSlot(postgres.NewFooRepository)
	barRepo := basedb.NewCheckedValueSlot(postgres.NewBarRepository)
	if err := basedb.LoadCheckedValues(db, fooRepo, barRepo); err != nil {
		return err
	}
	_, _ = fooRepo.Value(), barRepo.Value()
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDirectValueConstructorBatchesInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooRepo := postgres.NewFooRepository(db)
	barRepo := postgres.NewBarRepository(db)
	taskSvc := usecase.NewTaskUseCase(fooRepo, barRepo)
	_ = taskSvc
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleAllowsValueSlotsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooRepo := basedb.NewValueSlot(postgres.NewFooRepository)
	barRepo := basedb.NewValueSlot(postgres.NewBarRepository)
	basedb.LoadValues(db, fooRepo, barRepo)
	taskSvc := basedb.NewCapturedValueSlot(func() *usecase.TaskUseCase {
		return usecase.NewTaskUseCase(fooRepo.Value(), barRepo.Value())
	})
	basedb.LoadCapturedValues(taskSvc)
	_ = taskSvc.Value()
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDirectRepoBackedServiceBatchesInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/service"
	"gorm.io/gorm"
)

func build(db *gorm.DB) any {
	return struct {
		Foo service.FooService
		Bar service.BarService
	}{
		Foo: service.FooService{Repo: postgres.NewFooRepository(db)},
		Bar: service.BarService{Repo: postgres.NewBarRepository(db)},
	}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleAllowsLiftedRepoBackedServiceSlotsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/service"
	"gorm.io/gorm"
)

func build(db *gorm.DB) any {
	fooSvc := basedb.NewLiftedDBBackedValueSlot(postgres.NewFooRepository, func(repo postgres.FooRepository) service.FooService {
		return service.FooService{Repo: repo}
	})
	barSvc := basedb.NewLiftedDBBackedValueSlot(postgres.NewBarRepository, func(repo postgres.BarRepository) service.BarService {
		return service.BarService{Repo: repo}
	})
	basedb.LoadValues(db, fooSvc, barSvc)
	return struct {
		Foo service.FooService
		Bar service.BarService
	}{
		Foo: fooSvc.Value(),
		Bar: barSvc.Value(),
	}
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDirectAdaptedValueBatchesInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type fooRepo interface{}
type barRepo interface{}

func build(db *gorm.DB) error {
	fooSvc, err := basedb.NewAdaptedCheckedDBBackedValue[*postgres.FooRepository, fooRepo](db, postgres.NewFooRepository, usecase.NewFooUseCase)
	if err != nil {
		return err
	}
	barSvc, err := basedb.NewAdaptedDBBackedValueValue[*postgres.BarStore, barRepo](db, postgres.NewBarStore, usecase.NewBarUseCase)
	if err != nil {
		return err
	}
	_, _ = fooSvc, barSvc
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleAllowsAdaptedValueSlotsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type fooRepo interface{}
type barRepo interface{}

func build(db *gorm.DB) error {
	fooSvc := basedb.NewAdaptedCheckedDBBackedValueSlot[*postgres.FooRepository, fooRepo](postgres.NewFooRepository, usecase.NewFooUseCase)
	barSvc := basedb.NewAdaptedDBBackedValueValueSlot[*postgres.BarStore, barRepo](postgres.NewBarStore, usecase.NewBarUseCase)
	if err := basedb.LoadCheckedValues(db, fooSvc, barSvc); err != nil {
		return err
	}
	_, _ = fooSvc.Value(), barSvc.Value()
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDirectCapturedValueConstructionInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooRepo := basedb.NewValueSlot(postgres.NewFooRepository)
	basedb.LoadValues(db, fooRepo)
	fooSvc := usecase.NewFooUseCase(fooRepo.Value())
	_ = fooSvc
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleAllowsCapturedValueSlotsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooRepo := basedb.NewValueSlot(postgres.NewFooRepository)
	basedb.LoadValues(db, fooRepo)
	fooSvc := basedb.NewCapturedValueSlot(func() *usecase.FooUseCase {
		return usecase.NewFooUseCase(fooRepo.Value())
	})
	basedb.LoadCapturedValues(fooSvc)
	_ = fooSvc.Value()
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDBLoadersForCapturedSlotsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooRepo := basedb.NewValueSlot(postgres.NewFooRepository)
	basedb.LoadValues(db, fooRepo)
	fooSvc := basedb.NewCapturedValueSlot(func() *usecase.FooUseCase {
		return usecase.NewFooUseCase(fooRepo.Value())
	})
	basedb.LoadValues(db, fooSvc)
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleAllowsCapturedSlotLoadersInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooRepo := basedb.NewValueSlot(postgres.NewFooRepository)
	basedb.LoadValues(db, fooRepo)
	fooSvc := basedb.NewCapturedValueSlot(func() *usecase.FooUseCase {
		return usecase.NewFooUseCase(fooRepo.Value())
	})
	basedb.LoadCapturedValues(fooSvc)
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDirectHandlerConstructionInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/api/httpapi/handlers"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooSvc := basedb.NewCapturedValueSlot(func() *usecase.FooUseCase { return &usecase.FooUseCase{} })
	basedb.LoadCapturedValues(fooSvc)
	fooHandler := handlers.NewFooHandler(fooSvc.Value())
	_ = fooHandler
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleRejectsGlobalServiceFactoryMutationInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import "github.com/yourorg/module/internal/service"

func init() {
	service.SetFooFactory(func() service.Foo { return service.Foo{} })
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleRejectsSlotValueMutatorCallsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"gorm.io/gorm"
)

type fooService struct{}

func (*fooService) SetBar(string) {}

func build(db *gorm.DB) error {
	fooSvc := basedb.NewCapturedValueSlot(func() *fooService { return &fooService{} })
	basedb.LoadCapturedValues(fooSvc)
	fooSvc.Value().SetBar("x")
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleAllowsHandlerSlotsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/api/httpapi/handlers"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooSvc := basedb.NewCapturedValueSlot(func() *usecase.FooUseCase { return &usecase.FooUseCase{} })
	basedb.LoadCapturedValues(fooSvc)
	fooHandler := basedb.NewCapturedValueSlot(func() *handlers.FooHandler {
		return handlers.NewFooHandler(fooSvc.Value())
	})
	basedb.LoadCapturedValues(fooHandler)
	_ = fooHandler.Value()
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleAllowsFullyConfiguredCapturedCheckedValueSlotsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"gorm.io/gorm"
)

type fooService struct{}
type barService struct{ foo *fooService }

func newBarService(foo *fooService) (*barService, error) { return &barService{foo: foo}, nil }

func build(db *gorm.DB) error {
	fooSvc := basedb.NewCapturedValueSlot(func() *fooService { return &fooService{} })
	basedb.LoadCapturedValues(fooSvc)
	barSvc := basedb.NewCapturedCheckedValueSlot(func() (*barService, error) {
		return newBarService(fooSvc.Value())
	})
	return basedb.LoadCapturedCheckedValues(barSvc)
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDirectCapturedCheckedValueBatchesInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooRepo := basedb.NewCheckedValueSlot(postgres.NewFooRepository)
	barRepo := basedb.NewCheckedValueSlot(postgres.NewBarRepository)
	if err := basedb.LoadCheckedValues(db, fooRepo, barRepo); err != nil {
		return err
	}
	fooSvc, err := usecase.NewFooUseCase(fooRepo.Value())
	if err != nil {
		return err
	}
	barSvc, err := usecase.NewBarUseCase(barRepo.Value())
	if err != nil {
		return err
	}
	_, _ = fooSvc, barSvc
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleRejectsSingleDirectCapturedCheckedValueConstructionInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooRepo := basedb.NewCheckedValueSlot(postgres.NewFooRepository)
	if err := basedb.LoadCheckedValues(db, fooRepo); err != nil {
		return err
	}
	fooSvc, err := usecase.NewFooUseCase(fooRepo.Value())
	if err != nil {
		return err
	}
	_ = fooSvc
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleAllowsCapturedCheckedValueSlotsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooRepo := basedb.NewCheckedValueSlot(postgres.NewFooRepository)
	barRepo := basedb.NewCheckedValueSlot(postgres.NewBarRepository)
	if err := basedb.LoadCheckedValues(db, fooRepo, barRepo); err != nil {
		return err
	}
	fooSvc := basedb.NewCapturedCheckedValueSlot(func() (*usecase.FooUseCase, error) {
		return usecase.NewFooUseCase(fooRepo.Value())
	})
	barSvc := basedb.NewCapturedCheckedValueSlot(func() (*usecase.BarUseCase, error) {
		return usecase.NewBarUseCase(barRepo.Value())
	})
	if err := basedb.LoadCapturedCheckedValues(fooSvc, barSvc); err != nil {
		return err
	}
	_, _ = fooSvc.Value(), barSvc.Value()
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDirectSpecCheckedCRUDResourceBatchesInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	baseusecase "github.com/irovee/starter-base/usecase"
	"github.com/yourorg/module/internal/domain/foo"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooCRUD, err := baseusecase.NewPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked(
		db,
		foo.RepositorySpec,
		foo.CreateToDomain,
		foo.UpdateToDomain,
		foo.PatchToDomain,
		foo.ToResponse,
	)
	if err != nil {
		return err
	}
	barCRUD, err := baseusecase.NewPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked(
		db,
		foo.RepositorySpec,
		foo.CreateToDomain,
		foo.UpdateToDomain,
		foo.PatchToDomain,
		foo.ToResponse,
	)
	if err != nil {
		return err
	}
	_, _ = fooCRUD, barCRUD
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleAllowsSpecCheckedCRUDResourceSlotsInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	baseusecase "github.com/irovee/starter-base/usecase"
	"github.com/yourorg/module/internal/domain/foo"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	fooCRUD := basedb.NewCheckedValueSlot(func(db *gorm.DB) (baseusecase.SpecCheckedCRUDResource[foo.Entity, foo.FilterField, foo.CreateRequest, foo.UpdateRequest, foo.PatchRequest, foo.Response], error) {
		return baseusecase.NewPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked(
			db,
			foo.RepositorySpec,
			foo.CreateToDomain,
			foo.UpdateToDomain,
			foo.PatchToDomain,
			foo.ToResponse,
		)
	})
	barCRUD := basedb.NewCheckedValueSlot(func(db *gorm.DB) (baseusecase.SpecCheckedCRUDResource[foo.Entity, foo.FilterField, foo.CreateRequest, foo.UpdateRequest, foo.PatchRequest, foo.Response], error) {
		return baseusecase.NewPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked(
			db,
			foo.RepositorySpec,
			foo.CreateToDomain,
			foo.UpdateToDomain,
			foo.PatchToDomain,
			foo.ToResponse,
		)
	})
	if err := basedb.LoadCheckedValues(db, fooCRUD, barCRUD); err != nil {
		return err
	}
	_, _ = fooCRUD.Value(), barCRUD.Value()
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsSpecCheckedRepoFanoutWhenGeneratedCRUDHandlersExist(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) {
	return GeneratedCRUDHandlers{}, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

type Entity struct{}
type FilterField string

var aSpec repository.Spec[Entity, string, FilterField]
var bSpec repository.Spec[Entity, string, FilterField]
var cSpec repository.Spec[Entity, string, FilterField]

func build(db *gorm.DB) (any, error) {
	aRepo, err := repository.NewRepositoryPortFromSpecChecked(db, aSpec)
	if err != nil {
		return nil, err
	}
	bRepo, err := repository.NewRepositoryPortFromSpecChecked(db, bSpec)
	if err != nil {
		return nil, err
	}
	cRepo, err := repository.NewRepositoryPortFromSpecChecked(db, cSpec)
	if err != nil {
		return nil, err
	}
	return httpapi.NewRouter(httpapi.Deps{
		ARepository: aRepo,
		BRepository: bRepo,
		CRepository: cRepo,
	})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_crud_handler_bootstrap_duplicate")
}

func TestValidateModuleRejectsOldGeneratedCRUDBootstrapHelperWithRouterHandoff(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type Deps struct{}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (any, error) {
			return httpapi.NewRouter(httpapi.Deps{})
		},
	)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_crud_handler_bootstrap_duplicate")
}

func TestValidateModuleRejectsOldRouterRuntimeHelperWithRouterHandoff(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntime(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		func(cfg config.Config, db *gorm.DB) (any, error) {
			_ = cfg
			_ = db
			return httpapi.NewRouter(httpapi.Deps{})
		},
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/config/config.go", `package config

import basedb "github.com/irovee/starter-base/db"

type Config struct {
	basedb.StandardPostgresRuntimeSettings
}

func Load() (Config, error) {
	settings, err := basedb.LoadStandardPostgresRuntimeSettings(basedb.StandardPostgresRuntimeLoadOptions{
		DefaultAddr:  ":8080",
		RequiredHint: "APP_DB_DSN is required",
		DSNEnvKeys:   []string{"APP_DB_DSN", "DB_DSN"},
		RequireDSN:   true,
	})
	if err != nil {
		return Config{}, err
	}
	return Config{StandardPostgresRuntimeSettings: settings}, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

type Deps struct{}

func NewRouter(Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleAllowsRouterRuntimeHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

type Deps struct{}

func NewRouter(Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertNoCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsStandardPostgresRuntimeConfigSelectorWrappers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return cfg.Env == "dev" },
		"APP_DB_DSN is required",
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

type Deps struct{}

func NewRouter(Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleAllowsStandardPostgresRuntimeHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

type Deps struct{}

func NewRouter(Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertNoCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRequiresStandardPostgresRuntimeSettingsEmbedding(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/config/config.go", `package config

import "github.com/irovee/starter-base/httpx"

type DBConfig struct{ DSN string }
type Config struct {
	Env  string
	HTTP httpx.ServerConfig
	DB   DBConfig
}

func Load() (Config, error) { return Config{}, nil }
func (c Config) RuntimeHTTPConfig() httpx.ServerConfig { return c.HTTP }
func (c Config) RuntimePostgresDSN() string            { return c.DB.DSN }
func (c Config) RuntimePostgresDebug() bool            { return c.Env == "dev" }
func (c Config) RuntimePostgresRequiredHint() string   { return "APP_DB_DSN is required" }
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

type Deps struct{}

func NewRouter(Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "standard_postgres_runtime_config_duplicate")
}

func TestValidateModuleRejectsStandardRuntimeEnvHelperWrappers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/config/config.go", `package config

import (
	basedb "github.com/irovee/starter-base/db"
	baseenv "github.com/irovee/starter-base/env"
)

type Config struct {
	basedb.StandardPostgresRuntimeSettings
}

func Load() (Config, error) {
	settings, err := basedb.LoadStandardPostgresRuntimeSettings(basedb.StandardPostgresRuntimeLoadOptions{
		DefaultAddr:  ":8080",
		RequiredHint: "APP_DB_DSN is required",
		DSNEnvKeys:   []string{"APP_DB_DSN"},
		RequireDSN:   true,
	})
	if err != nil {
		return Config{}, err
	}
	return Config{StandardPostgresRuntimeSettings: settings}, nil
}

func getEnv(key, def string) string {
	return baseenv.String(key, def)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

type Deps struct{}

func NewRouter(Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "standard_runtime_env_helper_duplicate")
}

func TestValidateModuleRejectsDirectStandardRouteMetadataHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteMetadata(httpapi.Routes(), nil); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/app:ping"} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")
}

func TestValidateModuleAllowsStandardRouteMetadataHelperFamily(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/app:ping"} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDefaultDocsStandardRouteMetadataHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardRouteMetadataWithSwagger(httpapi.Routes(), httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

func Routes() []string { return []string{"/v1/app:ping"} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")
}

func TestValidateModuleRejectsDirectStandardRouteRuntimeHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterRouteRuntime("runtime", base.RouteRuntimeConfig{
		EnableSecurity: true,
		AccessLogs:     true,
		Health:         true,
		Readiness: map[string]base.HealthCheck{
			"self": func(context.Context) error { return nil },
		},
	}, httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")
}

func TestValidateModuleAllowsStandardRouteRuntimeHelperFamily(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDefaultDocsStandardRouteRuntimeHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness("runtime", httpapi.Routes(), httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")
}

func TestValidateModuleRejectsMissingStandardRouteRuntimeSetNamesHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   []string{"runtime"},
		RouteValidators: basecontract.StandardRouteValidators(httpapi.Routes()),
	})
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.test_missing")
}

func TestValidateModuleRejectsMissingStandardRouteRuntimeValidatorsHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   basecontract.StandardRouteRuntimeSetNames("runtime", false),
		RouteValidators: basecontract.StandardRouteValidators(httpapi.Routes()),
	})
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.test_missing")
}

func TestValidateModuleRejectsMissingStandardRouteRuntimeValidatorsWithDocsSwaggerHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   basecontract.StandardRouteRuntimeSetNames("runtime", true),
		RouteValidators: basecontract.StandardRouteValidatorsWithDocsSwagger(httpapi.Routes(), httpapi.SwaggerRoutes),
	})
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.test_missing")
}

func TestValidateModuleAllowsStandardRouteRuntimeModuleContractHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   basecontract.StandardRouteRuntimeSetNames("runtime", true),
		RouteValidators: basecontract.StandardRouteRuntimeValidatorsWithDocsSwagger(httpapi.Routes(), httpapi.SwaggerRoutes),
	})
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	assertClean(t, dir)
}

func TestValidateModuleAllowsStandardRuntimeModuleContractTestHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardRuntimeModuleContractsWithDocsSwagger(t,
		Module{},
		"runtime",
		httpapi.Routes(),
		httpapi.SwaggerRoutes,
		basecontract.WithRegisteredHTTPHandler(t, Module{}),
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	assertClean(t, dir)
}

func TestValidateModuleAllowsStandardPublishedRuntimeModuleContractTestHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(t,
		Module{},
		httpapi.Routes(),
		httpapi.SwaggerRoutes,
		basecontract.WithRegisteredHTTPHandler(t, Module{}),
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsNoopStandardRouteRuntimeHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardRouteRuntime("runtime", "self", func(context.Context) error { return nil }, httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleRejectsDirectStandardCRUDHookBindingHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/usecase"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHookBinding("product.before_create", usecase.ProductHooks{}); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "internal/usecase/hooks.go", `package usecase

type ProductHooks struct{}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleRejectsBulkStandardCRUDHookBindingHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/usecase"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterHookBindings(base.NamedHook{
		Name: "product.before_create",
		Hook: usecase.ProductHooks{},
	}); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "internal/usecase/hooks.go", `package usecase

type ProductHooks struct{}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleAllowsStandardCRUDHookBindingHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/usecase"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardCRUDHookBindings("product", usecase.ProductHooks{}, base.CRUDBeforeCreate); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "internal/usecase/hooks.go", `package usecase

type ProductHooks struct{}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsMissingStandardRouteMetadataValidatorsHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteMetadata(httpapi.Routes()); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   basecontract.StandardRouteMetadataSetNames(false),
		RouteValidators: basecontract.StandardRouteValidators(httpapi.Routes()),
	})
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.test_missing")
}

func TestValidateModuleRejectsMissingStandardRouteMetadataValidatorsWithDocsSwaggerHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   basecontract.StandardRouteMetadataSetNames(true),
		RouteValidators: basecontract.StandardRouteValidatorsWithDocsSwagger(httpapi.Routes(), httpapi.SwaggerRoutes),
	})
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.test_missing")
}

func TestValidateModuleAllowsStandardRouteMetadataModuleContractHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:          Module{},
		RouteSetNames:   basecontract.StandardRouteMetadataSetNames(true),
		RouteValidators: basecontract.StandardRouteMetadataValidatorsWithDocsSwagger(httpapi.Routes(), httpapi.SwaggerRoutes),
	})
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	assertClean(t, dir)
}

func TestValidateModuleAllowsStandardMetadataModuleContractTestHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardMetadataModuleContractsWithDocsSwagger(t,
		Module{},
		httpapi.Routes(),
		httpapi.SwaggerRoutes,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	assertClean(t, dir)
}

func TestValidateModuleAllowsStandardPublishedMetadataModuleContractTestHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"context"
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterStandardPublishedRouteMetadata(httpapi.Routes(), httpapi.SwaggerRoutes); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardPublishedModuleContractsWithDocsSwagger(t,
		Module{},
		httpapi.Routes(),
		httpapi.SwaggerRoutes,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/routes.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

func Routes() []httpx.RouteDef[struct{}] { return []httpx.RouteDef[struct{}]{{}} }

func SwaggerRoutes(string) []string { return []string{"/v1/app:ping"} }
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsMissingSwaggerRouteSetNamesHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterSwaggerRouteMetadata(httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		RouteSetNames: []string{"swagger-route-metadata"},
		RouteValidators: []basecontract.ContractValidator{
			basecontract.SwaggerRouteMetadataValidatorWithDocs(httpapi.SwaggerRoutes),
		},
	})
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/swagger_routes.go", `package httpapi

import "github.com/irovee/starter-base/swaggerparams"

func SwaggerRoutes(string) []swaggerparams.RouteConfig {
	return []swaggerparams.RouteConfig{{Name: "Ping"}}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.test_missing")
}

func TestValidateModuleAllowsSwaggerRouteSetNamesHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "module.go", `package app

import (
	"io/fs"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/yourorg/module/internal/api/httpapi"
)

type Module struct{}

var _ base.Module = Module{}

func (Module) Name() string { return "app" }
func (Module) Resources() []basemetadata.ResourceDefinition { return nil }
func (Module) Register(app *base.App) error {
	if err := app.RegisterSwaggerRouteMetadata(httpapi.SwaggerRoutes("docs")); err != nil {
		return err
	}
	return nil
}
func (Module) Migrations() fs.FS { return nil }
`)
	writeStaticCheckFile(t, dir, "module_contract_test.go", `package app

import (
	"testing"

	"github.com/irovee/starter-base/basecontract"
	"github.com/yourorg/module/internal/api/httpapi"
)

func TestModuleContract(t *testing.T) {
	basecontract.TestStandardModuleContracts(t, basecontract.StandardModuleContract{
		Module:        Module{},
		RouteSetNames: basecontract.SwaggerRouteSetNames(),
		RouteValidators: []basecontract.ContractValidator{
			basecontract.SwaggerRouteMetadataValidatorWithDocs(httpapi.SwaggerRoutes),
		},
	})
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/swagger_routes.go", `package httpapi

import "github.com/irovee/starter-base/swaggerparams"

func SwaggerRoutes(string) []swaggerparams.RouteConfig {
	return []swaggerparams.RouteConfig{{Name: "Ping"}}
}
`)

	assertClean(t, dir)
}

func TestValidateModuleAcceptsCanonicalBootstrappedServerHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/bootstrap"
)

func main() {
	runtimeApp, err := bootstrap.NewApp()
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := base.RunModuleRuntime(module.Module{}, runtimeApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertNoCode(t, report, "module_contract.missing")
}

func TestValidateModuleRejectsRunBootstrappedModuleHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/bootstrap"
)

func main() {
	if err := base.RunBootstrappedModule(module.Module{}, bootstrap.NewApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")
}

func TestValidateModuleRejectsPureGeneratedCRUDPostgresBootstrapPassthrough(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/bootstrap"
)

func main() {
	if err := base.RunBootstrappedModule(module.Module{}, bootstrap.NewApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPRouterValue(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		httpapi.NewRouter,
	)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")
}

func TestValidateModuleRejectsOpenCodedStandardPostgresRouterRuntimeHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"
	"net/http"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/config"
)

type deps struct{}

func buildRouter(deps) (http.Handler, error) { return http.NewServeMux(), nil }

func main() {
	runtimeApp, err := basedb.NewLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(config.Config, any) (deps, error) { return deps{}, nil },
		buildRouter,
	)
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := base.RunModuleRuntime(module.Module{}, runtimeApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")
}

func TestValidateModuleRejectsOpenCodedStandardRegisteredPreparedGeneratedCRUDRuntimeHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"
	"net/http"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/config"
)

type generated struct{}
type deps struct{}

func main() {
	runtimeApp, err := basedb.NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(
		module.Module{},
		config.Load,
		func(any) (generated, error) { return generated{}, nil },
		func(*base.App, config.Config, any) (deps, error) { return deps{}, nil },
		func(deps, config.Config) http.Handler { return http.NewServeMux() },
	)
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := base.RunModuleRuntime(module.Module{}, runtimeApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")
}

func TestValidateModuleRejectsOpenCodedStandardPreparedGeneratedHookedCRUDRuntimeHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"
	"net/http"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/config"
)

type generated struct{}
type deps struct{}
type hooks struct{}
type hooked struct{}

func main() {
	runtimeApp, err := basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(any) (generated, error) { return generated{}, nil },
		func(config.Config, any) (deps, hooks, error) { return deps{}, hooks{}, nil },
		func(any, hooks) (hooked, error) { return hooked{}, nil },
		func(*deps, generated, hooked) {},
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := base.RunModuleRuntime(module.Module{}, runtimeApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")
}

func TestValidateModuleAllowsPureGeneratedCRUDPostgresRunHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
)

	func main() {
		if err := basedb.RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue(
			module.Module{},
			config.Load,
			httpapi.NewGeneratedCRUDHandlers,
		httpapi.NewRouter,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
		}
	}
`)

	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPRouterValue(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		httpapi.NewRouter,
	)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")

	_ = os.Remove(filepath.Join(dir, "internal", "bootstrap", "app.go"))
	assertClean(t, dir)
}

func TestValidateModuleRejectsPreparedGeneratedCRUDPostgresBootstrapPassthrough(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/bootstrap"
)

func main() {
	if err := base.RunBootstrappedModule(module.Module{}, bootstrap.NewApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		func(config.Config, *gorm.DB) (httpapi.Deps, error) { return httpapi.Deps{}, nil },
		httpapi.NewRouter,
	)
}
`)

	writeStaticCheckFile(t, dir, "internal/config/config.go", `package config

import basedb "github.com/irovee/starter-base/db"

type Config struct {
	basedb.StandardPostgresRuntimeSettings
}

func Load() (Config, error) { return Config{}, nil }
`)

	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}

type GeneratedCRUDHandlers struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(Deps) http.Handler { return http.NewServeMux() }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")

	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		func(config.Config, *gorm.DB) (httpapi.Deps, error) { return httpapi.Deps{}, nil },
		httpapi.NewRouter,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	report, err = ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module direct helper: %v", err)
	}
	assertCode(t, report, "module_contract.missing")

	_ = os.Remove(filepath.Join(dir, "internal", "bootstrap", "app.go"))
	assertClean(t, dir)
}

func TestValidateModuleRejectsPreparedGeneratedCRUDPostgresBootstrapPassthroughWithRouterError(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/bootstrap"
)

func main() {
	if err := base.RunBootstrappedModule(module.Module{}, bootstrap.NewApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		func(config.Config, *gorm.DB) (httpapi.Deps, error) { return httpapi.Deps{}, nil },
		httpapi.NewRouter,
	)
}
`)

	writeStaticCheckFile(t, dir, "internal/config/config.go", `package config

import basedb "github.com/irovee/starter-base/db"

type Config struct {
	basedb.StandardPostgresRuntimeSettings
}

func Load() (Config, error) { return Config{}, nil }
`)

	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}

type GeneratedCRUDHandlers struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")

	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		func(config.Config, *gorm.DB) (httpapi.Deps, error) { return httpapi.Deps{}, nil },
		httpapi.NewRouter,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	report, err = ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module direct helper: %v", err)
	}
	assertCode(t, report, "module_contract.missing")

	_ = os.Remove(filepath.Join(dir, "internal", "bootstrap", "app.go"))
	assertClean(t, dir)
}

func TestValidateModuleRejectsPreparedGeneratedHookedCRUDPostgresBootstrapPassthrough(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/bootstrap"
)

func main() {
	if err := base.RunBootstrappedModule(module.Module{}, bootstrap.NewApp); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		func(config.Config, *gorm.DB) (httpapi.Deps, httpapi.GeneratedHookedCRUDHooks, error) {
			return httpapi.Deps{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		httpapi.NewRouter,
	)
}
`)

	writeStaticCheckFile(t, dir, "internal/config/config.go", `package config

import basedb "github.com/irovee/starter-base/db"

type Config struct {
	basedb.StandardPostgresRuntimeSettings
}

func Load() (Config, error) { return Config{}, nil }
`)

	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "net/http"

type Deps struct {
	GeneratedCRUDHandlers   GeneratedCRUDHandlers
	GeneratedHookedHandlers GeneratedHookedCRUDHandlers
}

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}

func NewGeneratedCRUDHandlers(any) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(any, GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouter(Deps) (http.Handler, error) { return http.NewServeMux(), nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "module_contract.missing")

	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	basedb "github.com/irovee/starter-base/db"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	"gorm.io/gorm"
)

func main() {
	if err := basedb.RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(
		module.Module{},
		config.Load,
		httpapi.NewGeneratedCRUDHandlers,
		func(_ *base.App, _ config.Config, _ *gorm.DB) (httpapi.Deps, httpapi.GeneratedHookedCRUDHooks, error) {
			return httpapi.Deps{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		httpapi.NewRouter,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)

	report, err = ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module direct helper: %v", err)
	}
	assertCode(t, report, "module_contract.missing")

	_ = os.Remove(filepath.Join(dir, "internal", "bootstrap", "app.go"))
	assertClean(t, dir)
}

func TestValidateModuleRequiresStandardHTTPRuntimeSettingsEmbedding(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/config"
)

func main() {
	if err := base.RunLoadedStandardRegisteredHTTPModule(module.Module{}, config.Load, nil); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	writeStaticCheckFile(t, dir, "internal/config/config.go", `package config

import "github.com/irovee/starter-base/httpx"

type Config struct {
	HTTP httpx.ServerConfig
}

func Load() (Config, error) { return Config{}, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "standard_http_runtime_config_duplicate")
}

func TestValidateModuleRejectsLegacyStandardHTTPRuntimeHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	"log"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/httpx"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/config"
)

func main() {
	if err := base.RunLoadedRegisteredHTTPModule(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		nil,
	); err != nil {
		log.Fatalf("runtime error: %v", err)
	}
}
`)
	writeStaticCheckFile(t, dir, "internal/config/config.go", `package config

import base "github.com/irovee/starter-base"

type Config struct {
	base.StandardHTTPRuntimeSettings
}

func Load() (Config, error) {
	settings, err := base.LoadStandardHTTPRuntimeSettings(":8080")
	if err != nil {
		return Config{}, err
	}
	return Config{StandardHTTPRuntimeSettings: settings}, nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "standard_http_runtime_helper_duplicate")
}

func TestValidateModuleRejectsNoOpRouterFactoryWrapperForRouterRuntimeHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

		import (
			basedb "github.com/irovee/starter-base/db"
			"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return httpapi.Deps{}, nil
		},
		func(deps httpapi.Deps) (http.Handler, error) { return httpapi.NewRouter(deps) },
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import (
	"gorm.io/gorm"
)

type GeneratedCRUDHandlers struct{}
type Deps struct{}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleAllowsRouterRuntimeHelperWithDirectRouterFactory(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return httpapi.Deps{}, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import (
	"gorm.io/gorm"
)

type GeneratedCRUDHandlers struct{}
type Deps struct{}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertNoCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsOldGeneratedCRUDRouterCarrierHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{GeneratedCRUDHandlers: generatedHandlers}, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type Deps struct{ GeneratedCRUDHandlers GeneratedCRUDHandlers }

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleAllowsPreparedGeneratedCRUDRouterCarrierHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		basedb.BindGeneratedCRUDHandlers[httpapi.Deps, httpapi.GeneratedCRUDHandlers],
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type Deps struct{ GeneratedCRUDHandlers GeneratedCRUDHandlers }

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertNoCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsStandardGeneratedCRUDBinderWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		func(deps *httpapi.Deps, generatedHandlers httpapi.GeneratedCRUDHandlers) {
			deps.GeneratedCRUDHandlers = generatedHandlers
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type Deps struct{ GeneratedCRUDHandlers GeneratedCRUDHandlers }

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsOldGeneratedValidatedRouterCarrierHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (httpapi.Deps, httpapi.GeneratedValidatedCRUDValidators, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return httpapi.Deps{}, httpapi.GeneratedValidatedCRUDValidators{}, nil
		},
		httpapi.NewGeneratedValidatedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers, deps httpapi.Deps, generatedValidatedHandlers httpapi.GeneratedValidatedCRUDHandlers) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return httpapi.Deps{GeneratedValidatedHandlers: generatedValidatedHandlers}, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type GeneratedValidatedCRUDValidators struct{}
type GeneratedValidatedCRUDHandlers struct{}
type Deps struct{ GeneratedValidatedHandlers GeneratedValidatedCRUDHandlers }

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedValidatedCRUDHandlers(db *gorm.DB, validators GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {
	return GeneratedValidatedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleAllowsPreparedGeneratedValidatedRouterCarrierHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, httpapi.GeneratedValidatedCRUDValidators, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, httpapi.GeneratedValidatedCRUDValidators{}, nil
		},
		httpapi.NewGeneratedValidatedCRUDHandlers,
		basedb.BindGeneratedValidatedCRUDHandlers[httpapi.Deps, httpapi.GeneratedCRUDHandlers, httpapi.GeneratedValidatedCRUDHandlers],
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type GeneratedValidatedCRUDValidators struct{}
type GeneratedValidatedCRUDHandlers struct{}
type Deps struct{
	GeneratedCRUDHandlers GeneratedCRUDHandlers
	GeneratedValidatedHandlers GeneratedValidatedCRUDHandlers
}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedValidatedCRUDHandlers(db *gorm.DB, validators GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {
	return GeneratedValidatedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertNoCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsStandardGeneratedValidatedBinderWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, httpapi.GeneratedValidatedCRUDValidators, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, httpapi.GeneratedValidatedCRUDValidators{}, nil
		},
		httpapi.NewGeneratedValidatedCRUDHandlers,
		func(deps *httpapi.Deps, generatedHandlers httpapi.GeneratedCRUDHandlers, generatedValidatedHandlers httpapi.GeneratedValidatedCRUDHandlers) {
			deps.GeneratedCRUDHandlers = generatedHandlers
			deps.GeneratedValidatedHandlers = generatedValidatedHandlers
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type GeneratedValidatedCRUDValidators struct{}
type GeneratedValidatedCRUDHandlers struct{}
type Deps struct{
	GeneratedCRUDHandlers GeneratedCRUDHandlers
	GeneratedValidatedHandlers GeneratedValidatedCRUDHandlers
}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedValidatedCRUDHandlers(db *gorm.DB, validators GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {
	return GeneratedValidatedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsOldGeneratedHookedRouterCarrierHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (httpapi.Deps, httpapi.GeneratedHookedCRUDHooks, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return httpapi.Deps{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers, deps httpapi.Deps, generatedHookedHandlers httpapi.GeneratedHookedCRUDHandlers) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			_ = generatedHandlers
			return httpapi.Deps{GeneratedHookedHandlers: generatedHookedHandlers}, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}
type GeneratedHookedCRUDHandlers struct{}
type Deps struct{ GeneratedHookedHandlers GeneratedHookedCRUDHandlers }

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(db *gorm.DB, hooks GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleAllowsPreparedGeneratedHookedRouterCarrierHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, httpapi.GeneratedHookedCRUDHooks, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		basedb.BindGeneratedHookedCRUDHandlers[httpapi.Deps, httpapi.GeneratedCRUDHandlers, httpapi.GeneratedHookedCRUDHandlers],
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}
type GeneratedHookedCRUDHandlers struct{}
type Deps struct{
	GeneratedCRUDHandlers GeneratedCRUDHandlers
	GeneratedHookedHandlers GeneratedHookedCRUDHandlers
}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(db *gorm.DB, hooks GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertNoCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsStandardGeneratedHookedBinderWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, httpapi.GeneratedHookedCRUDHooks, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		func(deps *httpapi.Deps, generatedHandlers httpapi.GeneratedCRUDHandlers, generatedHookedHandlers httpapi.GeneratedHookedCRUDHandlers) {
			deps.GeneratedCRUDHandlers = generatedHandlers
			deps.GeneratedHookedHandlers = generatedHookedHandlers
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}
type GeneratedHookedCRUDHandlers struct{}
type Deps struct{
	GeneratedCRUDHandlers GeneratedCRUDHandlers
	GeneratedHookedHandlers GeneratedHookedCRUDHandlers
}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(db *gorm.DB, hooks GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsStandardReadinessBinding(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			return httpapi.Deps{Readiness: basedb.GORMReadiness("db", db)}, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

type Deps struct{ Readiness map[string]httpx.HealthCheck }

func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsInlineBindReadiness(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			deps := httpapi.Deps{}
			basedb.BindReadiness(&deps, "db", db)
			return deps, nil
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

type Deps struct{ Readiness map[string]httpx.HealthCheck }

func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleAllowsPreparedPostgresReadinessHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		basedb.PrepareWithPostgresReadiness(func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			return httpapi.Deps{}, nil
		}),
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

type Deps struct{ Readiness map[string]httpx.HealthCheck }

func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertNoCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsGenericPostgresReadinessHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithReadiness("db", func(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		}),
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "github.com/irovee/starter-base/httpx"

type Deps struct{ Readiness map[string]httpx.HealthCheck }

func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsGeneratedValidatedProjectionWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.Deps, httpapi.GeneratedValidatedCRUDValidators, error) {
			_ = cfg
			_ = db
			return httpapi.Deps{}, httpapi.GeneratedValidatedCRUDValidators{}, nil
		},
		httpapi.NewGeneratedValidatedCRUDHandlers,
		func(deps *httpapi.Deps, generatedHandlers httpapi.GeneratedCRUDHandlers, validatedHandlers httpapi.GeneratedValidatedCRUDHandlers) {
			deps.Generated = generatedHandlers
			deps.Subject = validatedHandlers.EducationSubject
			deps.Topic = validatedHandlers.EducationTopic
		},
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type GeneratedValidatedCRUDValidators struct{}
type GeneratedValidatedCRUDHandlers struct{
	EducationSubject any
	EducationTopic any
}
type Deps struct{
	Generated any
	Subject any
	Topic any
}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedValidatedCRUDHandlers(db *gorm.DB, validators GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {
	return GeneratedValidatedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsGeneratedHookedProjectionWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB) (httpapi.RouterOptions, httpapi.GeneratedHookedCRUDHooks, error) {
			_ = cfg
			_ = db
			return httpapi.RouterOptions{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		func(opts *httpapi.RouterOptions, generatedHandlers httpapi.GeneratedCRUDHandlers, hookedHandlers httpapi.GeneratedHookedCRUDHandlers) {
			opts.GeneratedCRUDHandlers = generatedHandlers
			opts.AIProvider = hookedHandlers.AIProvider
			opts.AIPromptVersion = hookedHandlers.AIPromptVersion
		},
		httpapi.NewRouterWithOptions,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}
type GeneratedHookedCRUDHandlers struct{
	AIProvider any
	AIPromptVersion any
}
type RouterOptions struct{
	GeneratedCRUDHandlers any
	AIProvider any
	AIPromptVersion any
}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(db *gorm.DB, hooks GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouterWithOptions(opts RouterOptions) (any, error) { return nil, nil }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsRegisteredGeneratedCRUDRouterConfigDepsWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"net/http"

	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

type routeDeps struct {
	Config config.Config
	Deps   httpapi.Deps
}

func NewApp() (*App, error) {
	return basedb.NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(app *base.App, cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (routeDeps, error) {
			_ = app
			_ = db
			return routeDeps{
				Config: cfg,
				Deps:   httpapi.Deps{GeneratedCRUDHandlers: generatedHandlers},
			}, nil
		},
		basedb.HTTPHandlerValueFactory(func(input routeDeps) http.Handler {
			return httpapi.NewRouter(input.Deps, input.Config)
		}),
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import (
	"net/http"
	"gorm.io/gorm"
)

type GeneratedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}
type Config struct{}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps, cfg Config) http.Handler {
	_ = deps
	_ = cfg
	return http.NewServeMux()
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleAllowsRegisteredGeneratedCRUDRouterWithConfigHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(app *base.App, cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
			_ = app
			_ = cfg
			_ = db
			return httpapi.Deps{}, nil
		},
		basedb.BindGeneratedCRUDHandlers[httpapi.Deps, httpapi.GeneratedCRUDHandlers],
		httpapi.NewRouter,
	)
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import (
	"net/http"
	"gorm.io/gorm"
)

type GeneratedCRUDHandlers struct{}
type Deps struct {
	GeneratedCRUDHandlers GeneratedCRUDHandlers
}
type Config struct{}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewRouter(deps Deps, cfg Config) http.Handler {
	_ = deps
	_ = cfg
	return http.NewServeMux()
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertNoCode(t, report, "router_runtime_helper_duplicate")
}

func TestValidateModuleRejectsStaleGeneratedCRUDRouteSurface(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type GeneratedCRUDRegistrar func(gin.IRoutes) error

func NewGeneratedCRUDRegistrar(db *gorm.DB) GeneratedCRUDRegistrar {
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_crud_route_surface_stale")
}

func TestValidateModuleAllowsGeneratedCRUDRouteHandlerSurface(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type GeneratedCRUDRegistrar func(gin.IRoutes) error
type GeneratedCRUDHandlers struct{}

func RegisterGeneratedCRUDHandlers(v1 gin.IRoutes, handlers GeneratedCRUDHandlers) error {
	return nil
}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) {
	return GeneratedCRUDHandlers{}, nil
}

func NewGeneratedCRUDRegistrar(db *gorm.DB) GeneratedCRUDRegistrar {
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleAllowsGeneratedCRUDHandlerBootstrapUsage(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) {
	return GeneratedCRUDHandlers{}, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

type Entity struct{}
type FilterField string

var aSpec repository.Spec[Entity, string, FilterField]

func build(db *gorm.DB) (any, error) {
	generatedHandlers, err := httpapi.NewGeneratedCRUDHandlers(db)
	if err != nil {
		return nil, err
	}
	aRepo, err := basedb.NewSpecCheckedRepository(db, aSpec)
	if err != nil {
		return nil, err
	}
	return httpapi.NewRouter(httpapi.Deps{
		GeneratedCRUDHandlers: generatedHandlers,
		ARepository:           aRepo,
	})
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsAuthoredValidatedCRUDConstructorWhenGeneratedVariantExists(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import (
	"context"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string
type Response struct{}
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}

func NewItemValidatedCRUDHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField], validate func(context.Context, *Entity) error) (httpx.CRUDHandler, error) {
	return nil, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/slice.go", `package httpapi

import (
	"context"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string
type Response struct{}
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}

func validate(context.Context, *Entity) error { return nil }

func NewItemHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField]) (httpx.CRUDHandler, error) {
	return httpx.NewValidatedPublicMappedStringIDAuditCRUDHandler(repo, httpx.DomainHTTPConfig[FilterField, Response]{},
		func(CreateRequest) *Entity { return nil },
		func(*Entity, UpdateRequest) {},
		func(*Entity, PatchRequest) {},
		func(*Entity) Response { return Response{} },
		validate,
	)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_validated_crud_handler_constructor_duplicate")
}

func TestValidateModuleAllowsThinWrapperAroundGeneratedValidatedCRUDConstructor(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import (
	"context"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string

func NewItemValidatedCRUDHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField], validate func(context.Context, *Entity) error) (httpx.CRUDHandler, error) {
	return nil, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/slice.go", `package httpapi

import (
	"context"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string

func validate(context.Context, *Entity) error { return nil }

func NewValidatedItemCRUDHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField]) (httpx.CRUDHandler, error) {
	return NewItemValidatedCRUDHandler(repo, validate)
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsValidatedCRUDBootstrapAssemblyWhenGeneratedHandlerSetExists(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import (
	"context"
	"github.com/irovee/starter-base/httpx"
	"gorm.io/gorm"
)

type GeneratedValidatedCRUDHandlers struct {
	Item httpx.CRUDHandler
}

type GeneratedValidatedCRUDValidators struct {
	Item func(context.Context, *Entity) error
}

type Entity struct{}

func NewGeneratedValidatedCRUDHandlers(db *gorm.DB, validators GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {
	return GeneratedValidatedCRUDHandlers{}, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"context"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
	"github.com/yourorg/example/internal/domain/item"
	"github.com/yourorg/example/internal/api/httpapi/handlers"
	"gorm.io/gorm"
)

func validate(context.Context, *item.Item) error { return nil }

func build(db *gorm.DB) (any, error) {
	itemRepo, err := repository.NewRepositoryPortFromSpecChecked(db, item.RepositorySpec)
	if err != nil {
		return nil, err
	}
	otherRepo, err := repository.NewRepositoryPortFromSpecChecked(db, item.RepositorySpec)
	if err != nil {
		return nil, err
	}
	thirdRepo, err := repository.NewRepositoryPortFromSpecChecked(db, item.RepositorySpec)
	if err != nil {
		return nil, err
	}
	itemHandler, err := handlers.NewValidatedItemCRUDHandler(itemRepo, nil)
	if err != nil {
		return nil, err
	}
	otherHandler, err := handlers.NewValidatedOtherCRUDHandler(otherRepo, nil)
	if err != nil {
		return nil, err
	}
	thirdHandler, err := handlers.NewValidatedThirdCRUDHandler(thirdRepo, nil)
	if err != nil {
		return nil, err
	}
	return struct{
		A httpx.CRUDHandler
		B httpx.CRUDHandler
		C httpx.CRUDHandler
	}{itemHandler, otherHandler, thirdHandler}, nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_validated_crud_handler_bootstrap_duplicate")
}

func TestValidateModuleRejectsDirectGeneratedValidatedCRUDBootstrapFactoryCall(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedValidatedCRUDHandlers struct{}
type GeneratedValidatedCRUDValidators struct{}

func NewGeneratedValidatedCRUDHandlers(db *gorm.DB, validators GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {
	return GeneratedValidatedCRUDHandlers{}, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"gorm.io/gorm"
	"github.com/yourorg/module/internal/api/httpapi"
)

func build(db *gorm.DB) (any, error) {
	validatedHandlers, err := httpapi.NewGeneratedValidatedCRUDHandlers(db, httpapi.GeneratedValidatedCRUDValidators{})
	if err != nil {
		return nil, err
	}
	return validatedHandlers, nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_validated_crud_handler_bootstrap_duplicate")
}

func TestValidateModuleRejectsOldValidatedCRUDBootstrapHelperWithRouterHandoff(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type GeneratedValidatedCRUDHandlers struct{}
type GeneratedValidatedCRUDValidators struct{}
type Deps struct{}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedValidatedCRUDHandlers(db *gorm.DB, validators GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {
	return GeneratedValidatedCRUDHandlers{}, nil
}
func NewRouter(deps Deps) (any, error) { return nil, nil }
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (struct{}, httpapi.GeneratedValidatedCRUDValidators, error) {
			return struct{}{}, httpapi.GeneratedValidatedCRUDValidators{}, nil
		},
		httpapi.NewGeneratedValidatedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers, aux struct{}, validatedHandlers httpapi.GeneratedValidatedCRUDHandlers) (any, error) {
			return httpapi.NewRouter(httpapi.Deps{})
		},
	)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_validated_crud_handler_bootstrap_duplicate")
}

func TestValidateModuleRejectsTrivialDBBackedDependencyChain(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	ideaRepo, err := postgres.NewIdeaRepository(db)
	if err != nil {
		return err
	}
	ideaSvc, err := usecase.NewIdeaUseCase(ideaRepo)
	if err != nil {
		return err
	}
	_ = ideaSvc
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "db_dependency_chain_duplicate")
}

func TestValidateModuleAllowsReusedDBBackedDependency(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	leadRepo, err := postgres.NewLeadRepository(db)
	if err != nil {
		return err
	}
	leadSvc, err := usecase.NewLeadUseCase(leadRepo)
	if err != nil {
		return err
	}
	publicSvc, err := usecase.NewPublicUseCase(leadRepo)
	if err != nil {
		return err
	}
	_, _ = leadSvc, publicSvc
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDBBackedDependencyChainHelperWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	ideaSvc, err := basedb.NewCheckedDBBackedValue(db, postgres.NewIdeaRepository, func(repo *postgres.IdeaRepository) (*usecase.IdeaUseCase, error) {
		return usecase.NewIdeaUseCase(repo)
	})
	if err != nil {
		return err
	}
	_ = ideaSvc
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "db_dependency_chain_duplicate")
}

func TestValidateModuleRejectsLiftedDBBackedDependencyChainHelperWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func build(db *gorm.DB) error {
	ideaSvc, err := basedb.NewCheckedDBBackedValue(db, postgres.NewIdeaStore, basedb.LiftValueBuilder(func(store *postgres.IdeaStore) *usecase.IdeaUseCase {
		return usecase.NewIdeaUseCase(store)
	}))
	if err != nil {
		return err
	}
	_ = ideaSvc
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "db_dependency_chain_duplicate")
}

func TestValidateModuleRejectsDBBackedDependencyChainAdapterHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type ideaRepo interface{}

func build(db *gorm.DB) error {
	ideaSvc, err := basedb.NewCheckedDBBackedValue(db, postgres.NewIdeaRepository, basedb.AdaptValueBuilder[*postgres.IdeaRepository, ideaRepo](usecase.NewIdeaUseCase))
	if err != nil {
		return err
	}
	ideaSvc2, err := basedb.NewCheckedDBBackedValue(db, postgres.NewIdeaStore, basedb.AdaptValueBuilderValue[*postgres.IdeaStore, ideaRepo](usecase.NewIdeaUseCase))
	if err != nil {
		return err
	}
	_, _ = ideaSvc, ideaSvc2
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "db_dependency_chain_duplicate")
}

func TestValidateModuleAllowsCombinedAdaptedDBBackedDependencyHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type ideaRepo interface{}

func build(db *gorm.DB) error {
	ideaSvcSlot := basedb.NewAdaptedCheckedDBBackedValueSlot[*postgres.IdeaRepository, ideaRepo](postgres.NewIdeaRepository, usecase.NewIdeaUseCase)
	ideaSvc2Slot := basedb.NewAdaptedCheckedDBBackedValueValueSlot[*postgres.IdeaStore, ideaRepo](postgres.NewIdeaStore, usecase.NewIdeaUseCase)
	if err := basedb.LoadCheckedValues(db, &ideaSvcSlot, &ideaSvc2Slot); err != nil {
		return err
	}
	ideaSvc := ideaSvcSlot.Value()
	ideaSvc2 := ideaSvc2Slot.Value()
	_, _ = ideaSvc, ideaSvc2
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsLiftedOrBoundSecondArgDBBackedDependencyHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type cfg struct{}

func build(db *gorm.DB, c cfg) error {
	ideaSvc, err := basedb.NewDBBackedValue(db, postgres.NewIdeaRepository, basedb.LiftValueBuilder(usecase.NewIdeaUseCase))
	if err != nil {
		return err
	}
	ideaSvc2, err := basedb.NewDBBackedValue(db, postgres.NewIdeaRepository, basedb.BindSecondArg(c, usecase.NewIdeaWithConfigUseCase))
	if err != nil {
		return err
	}
	ideaSvc3, err := basedb.NewDBBackedValue(db, postgres.NewIdeaRepository, basedb.BindSecondArgValue(c, usecase.NewIdeaValueWithConfigUseCase))
	if err != nil {
		return err
	}
	_, _, _ = ideaSvc, ideaSvc2, ideaSvc3
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "db_dependency_chain_duplicate")
}

func TestValidateModuleRejectsAdaptedBoundFirstArgDBBackedDependencyHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type ideaRepo interface{}

func build(app *base.App, db *gorm.DB) error {
	ideaSvc, err := basedb.NewAdaptedCheckedDBBackedValue[*postgres.IdeaRepository, ideaRepo](db, postgres.NewIdeaRepository, basedb.BindFirstArg(app, usecase.NewIdeaUseCase))
	if err != nil {
		return err
	}
	_ = ideaSvc
	return nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "db_dependency_chain_duplicate")
}

func TestValidateModuleAllowsAdaptedBoundFirstArgDBBackedDependencyHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	base "github.com/irovee/starter-base"
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type ideaRepo interface{}

func build(app *base.App, db *gorm.DB) error {
	ideaSvc := basedb.NewAdaptedBoundFirstArgCheckedDBBackedValueSlot[*base.App, *postgres.IdeaRepository, ideaRepo](postgres.NewIdeaRepository, app, usecase.NewIdeaUseCase)
	if err := basedb.LoadCheckedValues(db, ideaSvc); err != nil {
		return err
	}
	_ = ideaSvc.Value()
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDiscardedRuntimeConfigHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/httpapi"
	"gorm.io/gorm"
)

func build(cfg config.Config, db *gorm.DB) (httpapi.Deps, error) {
	_ = db
	return httpapi.Deps{}, nil
}

var _ = basedb.PrepareWithPostgresReadiness(build)
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
}

func TestValidateModuleAllowsPrepareWithoutConfigHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/httpapi"
	"gorm.io/gorm"
)

var _ = basedb.PrepareWithoutConfigWithPostgresReadiness[config.Config](func(_ *gorm.DB) (httpapi.Deps, error) {
	return httpapi.Deps{}, nil
})
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsNestedPrepareWithoutConfigReadinessHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/httpapi"
	"gorm.io/gorm"
)

var _ = basedb.PrepareWithPostgresReadiness(basedb.PrepareWithoutConfig[config.Config](func(_ *gorm.DB) (httpapi.Deps, error) {
	return httpapi.Deps{}, nil
}))
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleContractMissing)
	found := false
	for _, violation := range report.Violations {
		if strings.Contains(violation.Message, "db-only cmd/server runtime prep with standard Postgres readiness must use basedb.PrepareWithoutConfigWithPostgresReadiness or basedb.PrepareWithoutConfigValueWithPostgresReadiness instead of nesting basedb.PrepareWithPostgresReadiness over basedb.PrepareWithoutConfig") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected nested readiness helper violation, got %#v", report.Violations)
	}
}

func TestValidateModuleAllowsCombinedLiftedAndBoundSecondArgDBBackedHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

type cfg struct{}

func build(db *gorm.DB, c cfg) error {
	ideaSvc := basedb.NewLiftedDBBackedValueSlot(postgres.NewIdeaRepository, usecase.NewIdeaUseCase)
	ideaSvc2 := basedb.NewBoundSecondArgDBBackedValueSlot(postgres.NewIdeaRepository, c, usecase.NewIdeaWithConfigUseCase)
	ideaSvc3 := basedb.NewBoundSecondArgDBBackedValueValueSlot(postgres.NewIdeaRepository, c, usecase.NewIdeaValueWithConfigUseCase)
	if err := basedb.LoadCheckedValues(db, ideaSvc2, ideaSvc3); err != nil {
		return err
	}
	basedb.LoadValues(db, ideaSvc)
	_, _, _ = ideaSvc.Value(), ideaSvc2.Value(), ideaSvc3.Value()
	return nil
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsNestedDBBackedDependencyChainInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	_ = basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithPostgresReadiness(func(cfg config.Config, db *gorm.DB) (struct{}, error) {
			ideaRepo, err := postgres.NewIdeaRepository(db)
			if err != nil {
				return struct{}{}, err
			}
			ideaSvc, err := usecase.NewIdeaUseCase(ideaRepo)
			if err != nil {
				return struct{}{}, err
			}
			_ = cfg
			_ = ideaSvc
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "db_dependency_chain_duplicate")
}

func TestValidateModuleRejectsNestedDirectDBBackedDependencyCallInCmdServer(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import (
	basedb "github.com/irovee/starter-base/db"
	module "github.com/yourorg/module"
	"github.com/yourorg/module/internal/config"
	"github.com/yourorg/module/internal/repository/postgres"
	"github.com/yourorg/module/internal/usecase"
	"gorm.io/gorm"
)

func main() {
	_ = basedb.RunLoadedStandardModulePostgresRuntimeWithRouter(
		module.Module{},
		config.Load,
		basedb.PrepareWithPostgresReadiness(func(cfg config.Config, db *gorm.DB) (struct{}, error) {
			ideaSvc := usecase.NewIdeaUseCase(postgres.NewIdeaRepository(db))
			_ = cfg
			_ = ideaSvc
			return struct{}{}, nil
		}),
		func(struct{}) (any, error) { return nil, nil },
	)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "db_dependency_chain_duplicate")
}

func TestValidateModuleRejectsEmptyBootstrapAuxPlaceholder(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

type aiHookedAux struct{}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "empty_bootstrap_aux_duplicate")
}

func TestValidateModuleRejectsBootstrapAuxWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

type shoppingHookedAux struct {
	CartCommandUseCase any
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "bootstrap_aux_wrapper_duplicate")
}

func TestValidateModuleAllowsAnonymousBootstrapAuxPlaceholder(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

func build() struct{} {
	return struct{}{}
}
`)

	assertClean(t, dir)
}

func TestValidateModuleAllowsHTTPAPIDepsBootstrapCarrier(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import "example.com/app/internal/api/httpapi"

func buildDeps() httpapi.Deps {
	return httpapi.Deps{}
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDirectGeneratedValidatedCRUDHelperBootstrapCall(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedValidatedCRUDHandlers struct{}
type GeneratedValidatedCRUDValidators struct{}

func NewGeneratedValidatedCRUDHandlers(db *gorm.DB, validators GeneratedValidatedCRUDValidators) (GeneratedValidatedCRUDHandlers, error) {
	return GeneratedValidatedCRUDHandlers{}, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/validated_handlers.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package handlers

import (
	"context"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string

func NewGeneratedItemValidatedCRUDHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField], validate func(context.Context, *Entity) error) (httpx.CRUDHandler, error) {
	return nil, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"context"

	"github.com/irovee/starter-base/repository"
	crudhandlers "github.com/yourorg/module/internal/api/httpapi/handlers"
	"github.com/yourorg/module/internal/domain/item"
	"gorm.io/gorm"
)

func validate(context.Context, *crudhandlers.Entity) error { return nil }

func build(db *gorm.DB) (any, error) {
	itemRepo, err := repository.NewRepositoryPortFromSpecChecked(db, item.RepositorySpec)
	if err != nil {
		return nil, err
	}
	return crudhandlers.NewGeneratedItemValidatedCRUDHandler(itemRepo, validate)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_validated_crud_handler_bootstrap_duplicate")
}

func TestValidateModuleRejectsHandlerPackageValidatedCRUDConstructorWhenGeneratedHelperExists(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/validated_handlers.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package handlers

import (
	"context"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string

func newGeneratedItemValidatedCRUDHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField], validate func(context.Context, *Entity) error) (httpx.CRUDHandler, error) {
	return nil, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/item_handler.go", `package handlers

import (
	"context"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string
type Response struct{}
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}

func validate(context.Context, *Entity) error { return nil }

func NewItemHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField]) (httpx.CRUDHandler, error) {
	return httpx.NewValidatedPublicMappedStringIDAuditCRUDHandler(repo, httpx.DomainHTTPConfig[FilterField, Response]{},
		func(CreateRequest) *Entity { return nil },
		func(*Entity, UpdateRequest) {},
		func(*Entity, PatchRequest) {},
		func(*Entity) Response { return Response{} },
		validate,
	)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_validated_crud_handler_constructor_duplicate")
}

func TestValidateModuleAllowsThinWrapperAroundGeneratedValidatedHandlerHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/validated_handlers.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package handlers

import (
	"context"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string

func newGeneratedItemValidatedCRUDHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField], validate func(context.Context, *Entity) error) (httpx.CRUDHandler, error) {
	return nil, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/item_handler.go", `package handlers

import (
	"context"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string

func validate(context.Context, *Entity) error { return nil }

func NewItemHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField]) (httpx.CRUDHandler, error) {
	return newGeneratedItemValidatedCRUDHandler(repo, validate)
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsHTTPAPIPackageGeneratedValidatedCRUDHelperConstructorWhenGeneratedHelperExists(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/validated_handlers.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package handlers

import (
	"context"

	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string

func NewGeneratedItemValidatedCRUDHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField], validate func(context.Context, *Entity) error) (httpx.CRUDHandler, error) {
	return nil, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/item_routes.go", `package httpapi

import (
	"context"

	"github.com/irovee/starter-base/repository"
	crudhandlers "github.com/yourorg/module/internal/api/httpapi/handlers"
)

type Entity struct{}
type FilterField string

type ItemRepository = repository.BaseRepositoryPort[Entity, string, FilterField]

func validate(context.Context, *Entity) error { return nil }

func build(repo ItemRepository) error {
	_, err := crudhandlers.NewGeneratedItemValidatedCRUDHandler(repo, validate)
	return err
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_validated_crud_handler_constructor_duplicate")
}

func TestValidateModuleRejectsHandlerPackageHookedCRUDConstructorWhenGeneratedHelperExists(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/hooked_handlers.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package handlers

import (
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}
type Response struct{}

type generatedItemHookedCRUDHandlerHooks = httpx.PublicMappedCRUDHooks[Entity, FilterField, CreateRequest, UpdateRequest, PatchRequest, Response]

func newGeneratedItemHookedCRUDHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField], hooks generatedItemHookedCRUDHandlerHooks) (httpx.CRUDHandler, error) {
	return nil, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/item_handler.go", `package handlers

import (
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}
type Response struct{}

func NewItemHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField]) (httpx.CRUDHandler, error) {
	return httpx.NewPublicMappedStringIDAuditCRUDDomainResourceWithHooks(httpx.PublicMappedCRUDDomainResourceConfig[
		Entity,
		FilterField,
		CreateRequest,
		UpdateRequest,
		PatchRequest,
		Response,
	]{Repo: repo})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_hooked_crud_handler_constructor_duplicate")
}

func TestValidateModuleRejectsHookedCRUDBootstrapAssemblyWhenGeneratedHandlerSetExists(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedHookedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}

func NewGeneratedHookedCRUDHandlers(db *gorm.DB, hooks GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
	"github.com/yourorg/module/internal/api/httpapi/handlers"
	"github.com/yourorg/module/internal/domain/item"
	"gorm.io/gorm"
)

func build(db *gorm.DB) (any, error) {
	itemRepo, err := repository.NewRepositoryPortFromSpecChecked(db, item.RepositorySpec)
	if err != nil {
		return nil, err
	}
	otherRepo, err := repository.NewRepositoryPortFromSpecChecked(db, item.RepositorySpec)
	if err != nil {
		return nil, err
	}
	thirdRepo, err := repository.NewRepositoryPortFromSpecChecked(db, item.RepositorySpec)
	if err != nil {
		return nil, err
	}
	itemHandler, err := handlers.NewItemHookedCRUDHandler(itemRepo, handlers.GeneratedItemHookedCRUDHandlerHooks{})
	if err != nil {
		return nil, err
	}
	otherHandler, err := handlers.NewOtherHookedCRUDHandler(otherRepo, handlers.GeneratedOtherHookedCRUDHandlerHooks{})
	if err != nil {
		return nil, err
	}
	thirdHandler, err := handlers.NewThirdHookedCRUDHandler(thirdRepo, handlers.GeneratedThirdHookedCRUDHandlerHooks{})
	if err != nil {
		return nil, err
	}
	return struct {
		A httpx.CRUDHandler
		B httpx.CRUDHandler
		C httpx.CRUDHandler
	}{itemHandler, otherHandler, thirdHandler}, nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_hooked_crud_handler_bootstrap_duplicate")
}

func TestValidateModuleRejectsDirectGeneratedHookedCRUDBootstrapFactoryCall(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedHookedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}

func NewGeneratedHookedCRUDHandlers(db *gorm.DB, hooks GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"gorm.io/gorm"
	"github.com/yourorg/module/internal/api/httpapi"
)

func build(db *gorm.DB) (any, error) {
	hookedHandlers, err := httpapi.NewGeneratedHookedCRUDHandlers(db, httpapi.GeneratedHookedCRUDHooks{})
	if err != nil {
		return nil, err
	}
	return hookedHandlers, nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_hooked_crud_handler_bootstrap_duplicate")
}

func TestValidateModuleRejectsDirectGeneratedHookedCRUDHelperBootstrapCall(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedHookedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}

func NewGeneratedHookedCRUDHandlers(db *gorm.DB, hooks GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/hooked_handlers.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package handlers

import (
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}
type Response struct{}

type GeneratedItemHookedCRUDHandlerHooks = httpx.PublicMappedCRUDHooks[Entity, FilterField, CreateRequest, UpdateRequest, PatchRequest, Response]

func NewGeneratedItemHookedCRUDHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField], hooks GeneratedItemHookedCRUDHandlerHooks) (httpx.CRUDHandler, error) {
	return nil, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"github.com/irovee/starter-base/repository"
	crudhandlers "github.com/yourorg/module/internal/api/httpapi/handlers"
	"github.com/yourorg/module/internal/domain/item"
	"gorm.io/gorm"
)

func build(db *gorm.DB) (any, error) {
	itemRepo, err := repository.NewRepositoryPortFromSpecChecked(db, item.RepositorySpec)
	if err != nil {
		return nil, err
	}
	return crudhandlers.NewGeneratedItemHookedCRUDHandler(itemRepo, crudhandlers.GeneratedItemHookedCRUDHandlerHooks{})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_hooked_crud_handler_bootstrap_duplicate")
}

func TestValidateModuleRejectsOldHookedCRUDBootstrapHelperWithRouterHandoff(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/crud_routes.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package httpapi

import "gorm.io/gorm"

type GeneratedCRUDHandlers struct{}
type GeneratedHookedCRUDHandlers struct{}
type GeneratedHookedCRUDHooks struct{}
type RouterOptions struct{}

func NewGeneratedCRUDHandlers(db *gorm.DB) (GeneratedCRUDHandlers, error) { return GeneratedCRUDHandlers{}, nil }
func NewGeneratedHookedCRUDHandlers(db *gorm.DB, hooks GeneratedHookedCRUDHooks) (GeneratedHookedCRUDHandlers, error) {
	return GeneratedHookedCRUDHandlers{}, nil
}
func NewRouterWithOptions(opts RouterOptions) (any, error) { return nil, nil }
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/httpx"
	"github.com/yourorg/module/internal/api/httpapi"
	"github.com/yourorg/module/internal/config"
	module "github.com/yourorg/module"
	"gorm.io/gorm"
)

type App = httpx.Runtime[config.Config]

func NewApp() (*App, error) {
	return basedb.NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers(
		module.Module{},
		config.Load,
		func(cfg config.Config) httpx.ServerConfig { return cfg.HTTP },
		func(cfg config.Config) string { return cfg.DB.DSN },
		func(cfg config.Config) bool { return false },
		"APP_DB_DSN is required",
		httpapi.NewGeneratedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers) (struct{}, httpapi.GeneratedHookedCRUDHooks, error) {
			return struct{}{}, httpapi.GeneratedHookedCRUDHooks{}, nil
		},
		httpapi.NewGeneratedHookedCRUDHandlers,
		func(cfg config.Config, db *gorm.DB, generatedHandlers httpapi.GeneratedCRUDHandlers, aux struct{}, hookedHandlers httpapi.GeneratedHookedCRUDHandlers) (any, error) {
			return httpapi.NewRouterWithOptions(httpapi.RouterOptions{})
		},
	)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_hooked_crud_handler_bootstrap_duplicate")
}

func TestValidateModuleAllowsThinWrapperAroundGeneratedHookedHandlerHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/hooked_handlers.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package handlers

import (
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}
type Response struct{}

type generatedItemHookedCRUDHandlerHooks = httpx.PublicMappedCRUDHooks[Entity, FilterField, CreateRequest, UpdateRequest, PatchRequest, Response]

func newGeneratedItemHookedCRUDHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField], hooks generatedItemHookedCRUDHandlerHooks) (httpx.CRUDHandler, error) {
	return nil, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/item_handler.go", `package handlers

import (
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}
type Response struct{}

func NewItemHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField]) (httpx.CRUDHandler, error) {
	return newGeneratedItemHookedCRUDHandler(repo, generatedItemHookedCRUDHandlerHooks{})
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsHTTPAPIPackageHookedCRUDRouteConstructorWhenGeneratedHelperExists(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/hooked_handlers.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package handlers

import (
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}
type Response struct{}

type generatedItemHookedCRUDHandlerHooks = httpx.PublicMappedCRUDHooks[Entity, FilterField, CreateRequest, UpdateRequest, PatchRequest, Response]

func newGeneratedItemHookedCRUDHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField], hooks generatedItemHookedCRUDHandlerHooks) (httpx.CRUDHandler, error) {
	return nil, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/item_routes.go", `package httpapi

import (
	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}
type Response struct{}

type ItemRepository = repository.BaseRepositoryPort[Entity, string, FilterField]

func registerItemResource(v1 gin.IRoutes, repo ItemRepository) error {
	return httpx.NewPublicMappedStringIDAuditCRUDDomainResourceWithHooks(httpx.PublicMappedCRUDDomainResourceConfig[
		Entity,
		FilterField,
		CreateRequest,
		UpdateRequest,
		PatchRequest,
		Response,
	]{Repo: repo}).Register(v1, "/items")
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_hooked_crud_handler_constructor_duplicate")
}

func TestValidateModuleRejectsHTTPAPIPackageGeneratedHookedCRUDHelperConstructorWhenGeneratedHelperExists(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/hooked_handlers.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Generator: monkgen base.v1
package handlers

import (
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/repository"
)

type Entity struct{}
type FilterField string

type GeneratedItemHookedCRUDHandlerHooks = httpx.PublicMappedCRUDHooks[Entity, FilterField, struct{}, struct{}, struct{}, struct{}]

func NewGeneratedItemHookedCRUDHandler(repo repository.BaseRepositoryPort[Entity, string, FilterField], hooks GeneratedItemHookedCRUDHandlerHooks) (httpx.CRUDHandler, error) {
	return nil, nil
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/item_routes.go", `package httpapi

import (
	"github.com/irovee/starter-base/repository"
	crudhandlers "github.com/yourorg/module/internal/api/httpapi/handlers"
)

type Entity struct{}
type FilterField string

type ItemRepository = repository.BaseRepositoryPort[Entity, string, FilterField]

func build(repo ItemRepository) error {
	_, err := crudhandlers.NewGeneratedItemHookedCRUDHandler(repo, crudhandlers.GeneratedItemHookedCRUDHandlerHooks{})
	return err
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_hooked_crud_handler_constructor_duplicate")
}

func TestValidateModuleRejectsDirectGinBindingInHTTPAPI(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handler.go", `package httpapi

import "github.com/gin-gonic/gin"

func handler(c *gin.Context) {
	var req struct {
		Name string `+"`json:\"name\"`"+`
	}
	_ = c.ShouldBindJSON(&req)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "workflow_http_helper_duplicate")
}

func TestValidateModuleRejectsRepositoryConstructorWrappers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/repository/postgres/item_repo.go", `package postgres

import (
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

type Item struct{}
type FilterField string

type ItemRepository struct {
	*repository.BaseRepository[Item, string, FilterField]
}

var itemSpec repository.Spec[Item, string, FilterField]

func NewItemRepository(db *gorm.DB) (*ItemRepository, error) {
	base, err := repository.NewRepositoryFromSpecChecked(db, itemSpec)
	if err != nil {
		return nil, err
	}
	return &ItemRepository{BaseRepository: base}, nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "repository_constructor_wrapper_duplicate")
}

func TestValidateModuleRejectsDomainRepositoryConstructorWrappers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/repository/postgres/item_repo.go", `package postgres

import (
	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

type Item struct{}
type FilterField string

type ItemRepository struct {
	*repository.BaseRepository[Item, string, FilterField]
}

func NewItemRepository(db *gorm.DB) (*ItemRepository, error) {
	base, err := repository.NewRepositoryFromDomain(repository.DomainConfig[Item, string, FilterField]{
		DB:       db,
		Model:    &Item{},
		Table:    "items",
		IDColumn: "id",
		Fields:   query.FieldResolverFunc[FilterField](func(f FilterField) string { return string(f) }),
	})
	if err != nil {
		return nil, err
	}
	return &ItemRepository{BaseRepository: base}, nil
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "repository_constructor_wrapper_duplicate")
}

func TestValidateModuleRejectsRawHTTPXBindJSONInHTTPAPI(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handler.go", `package httpapi

import (
	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
)

func handler(c *gin.Context) {
	var req struct {
		Name string `+"`json:\"name\"`"+`
	}
	_ = httpx.BindJSON(c, &req)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "workflow_http_helper_duplicate")
}

func TestValidateModuleRejectsLocalMetadataFieldBuilderWrappers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/productmeta/fields.go", `package productmeta

import "github.com/irovee/starter-base/basemetadata"

func StringField(name, json, gorm string, required bool) basemetadata.FieldDefinition {
	return basemetadata.StringField(name, json, gorm, required, true, true, true, true)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeMetadataFieldBuilderDuplicate)
}

func TestValidateModuleRejectsDuplicateCRUDAuditLifecycleInHandler(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/product_handler.go", `package handlers

import (
	"time"

	"github.com/irovee/starter-base/httpx"
	baseusecase "github.com/irovee/starter-base/usecase"
)

func handler() {
	_, _ = httpx.NewCRUDDomainResource(httpx.CRUDDomainResourceConfig[struct{
		ID string
		CreatedAt time.Time
		UpdatedAt time.Time
	}, string, any, any, any, any]{
		BeforeAdd: func(entity *struct{
			ID string
			CreatedAt time.Time
			UpdatedAt time.Time
		}) error {
			now := time.Now().UTC()
			entity.ID = baseusecase.DefaultIDGenerator()
			entity.CreatedAt = now
			entity.UpdatedAt = now
			return nil
		},
		BeforeWrite: func(entity *struct{
			ID string
			CreatedAt time.Time
			UpdatedAt time.Time
		}) error {
			entity.UpdatedAt = time.Now().UTC()
			return nil
		},
	})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeCRUDAuditLifecycleDuplicate)
}

func TestValidateModuleRejectsDuplicateCRUDConstructorWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/product_usecase.go", `package usecase

import (
	"context"

	"github.com/irovee/starter-base/usecase"
)

type entity struct {
	ID string
}

type request struct {
	Name string
}

type response struct {
	Name string
}

type repo struct{}

func build(r repo) (usecase.CRUDUseCasePort[entity, string, string, request, request, request, response], error) {
	return usecase.NewDomainCRUDUseCase(usecase.WithStringIDAuditLifecycle(usecase.DomainCRUDConfig[entity, string, request, request, request, response]{
		Repo: r,
		Create: func(context.Context, request) (*entity, error) { return &entity{}, nil },
		Update: func(context.Context, *entity, request) error { return nil },
		Patch: func(context.Context, *entity, request) error { return nil },
		Response: func(context.Context, *entity) response { return response{} },
		Public: true,
	}))
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeCRUDConstructorWrapperDuplicate)
}

func TestValidateModuleAllowsBaseCRUDConstructorHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/product_usecase.go", `package usecase

import "github.com/irovee/starter-base/usecase"

type entity struct {
	ID string
}

type request struct {
	Name string
}

type response struct {
	Name string
}

type repo struct{}

func build(r repo) (usecase.CRUDUseCasePort[entity, string, string, request, request, request, response], error) {
	return usecase.NewPublicMappedStringIDAuditDomainCRUDUseCase(
		r,
		func(request) *entity { return &entity{} },
		func(*entity, request) {},
		func(*entity, request) {},
		func(*entity) response { return response{} },
	)
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsPlainCRUDHTTPHandlerWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/product_handler.go", `package handlers

import (
	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
)

type ProductHandler struct {
	resource *httpx.Resource[struct{}, string, string, struct{}, struct{}, struct{}, struct{}]
}

func (h *ProductHandler) Create(c *gin.Context) { h.resource.Create(c) }
func (h *ProductHandler) GetByID(c *gin.Context) { h.resource.GetByID(c) }
func (h *ProductHandler) List(c *gin.Context) { h.resource.List(c) }
func (h *ProductHandler) Update(c *gin.Context) { h.resource.Update(c) }
func (h *ProductHandler) Patch(c *gin.Context) { h.resource.Patch(c) }
func (h *ProductHandler) Delete(c *gin.Context) { h.resource.Delete(c) }
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeCRUDHTTPHandlerWrapperDuplicate)
}

func TestValidateModuleRejectsConcreteCRUDHTTPHandlerWithExtraBehavior(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/product_handler.go", `package handlers

import (
	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
)

type service struct{}

type ProductHandler struct {
	resource *httpx.Resource[struct{}, string, string, struct{}, struct{}, struct{}, struct{}]
	svc      *service
}

func (h *ProductHandler) Create(c *gin.Context) { h.resource.Create(c) }
func (h *ProductHandler) GetByID(c *gin.Context) { h.resource.GetByID(c) }
func (h *ProductHandler) List(c *gin.Context) { h.resource.List(c) }
func (h *ProductHandler) Update(c *gin.Context) { h.resource.Update(c) }
func (h *ProductHandler) Patch(c *gin.Context) { h.resource.Patch(c) }
func (h *ProductHandler) Delete(c *gin.Context) { h.resource.Delete(c) }
func (h *ProductHandler) Extra(c *gin.Context) {}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeCRUDHTTPHandlerWrapperDuplicate)
}

func TestValidateModuleRejectsLocalPatchFieldHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/helpers.go", `package handlers

import "reflect"

func patchFieldsFromDTO(req any) map[string]any {
	fields := make(map[string]any)
	value := reflect.ValueOf(req)
	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	return fields
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeHTTPPatchFieldHelperDuplicate)
}

func TestValidateModuleAllowsBasePatchFieldHelperUsage(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/patch.go", `package handlers

import "github.com/irovee/starter-base/httpx"

func build(req any) map[string]any {
	return httpx.PatchFieldsFromDTO(req)
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsLocalTenantHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/helpers.go", `package handlers

import "github.com/gin-gonic/gin"

func requireTenant(c *gin.Context) (string, bool) {
	return "", false
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeHTTPTenantHelperDuplicate)
}

func TestValidateModuleAllowsBaseTenantHelperUsage(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/tenant.go", `package handlers

import (
	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
)

func readTenant(c *gin.Context) (string, bool) {
	return httpx.RequireTenantID(c)
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDirectAuthClaimsContextUsageInHTTPHandlers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/authz.go", `package handlers

import (
		"github.com/gin-gonic/gin"
		"github.com/irovee/starter-base/auth"
)

func actorID(c *gin.Context) string {
		claims, _ := auth.ClaimsFromContext(c.Request.Context())
		if claims == nil {
			return ""
		}
		return claims.Subject
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeHTTPAuthContextHelperDuplicate)
}

func TestValidateModuleAllowsBaseAuthContextHelperUsage(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/authz.go", `package handlers

import (
		"github.com/gin-gonic/gin"
		"github.com/irovee/starter-base/httpx"
)

func actorID(c *gin.Context) string {
		claims, _ := httpx.RequireSubjectClaims(c, httpx.SubjectClaimsPolicy{})
		if claims == nil {
			return ""
		}
		return claims.Subject
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDuplicateMappedCRUDUseCaseWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import (
	"context"

	"github.com/irovee/starter-base/usecase"
)

type entity struct {
	ID string
}

type request struct {
	Name string
}

type response struct {
	Name string
}

type repo struct{}

func CreateToDomain(req request) *entity { return &entity{} }
func UpdateToDomain(entity *entity, req request) {}
func PatchToDomain(entity *entity, req request) {}
func ToResponse(entity *entity) response { return response{} }

func build(r repo) (usecase.CRUDUseCasePort[entity, string, string, request, request, request, response], error) {
	return usecase.NewStringIDAuditDomainCRUDUseCase(usecase.DomainCRUDConfig[entity, string, request, request, request, response]{
		Repo: r,
		Create: func(_ context.Context, req request) (*entity, error) { return CreateToDomain(req), nil },
		Update: func(_ context.Context, entity *entity, req request) error { UpdateToDomain(entity, req); return nil },
		Patch: func(_ context.Context, entity *entity, req request) error { PatchToDomain(entity, req); return nil },
		Response: func(_ context.Context, entity *entity) response { return ToResponse(entity) },
		Public: true,
	})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeCRUDConstructorWrapperDuplicate)
}

func TestValidateModuleRejectsBootstrapCRUDServiceWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import "github.com/irovee/starter-base/usecase"

type entity struct {
	ID string
}

type request struct {
	Name string
}

type response struct {
	Name string
}

type repo struct{}

func CreateToDomain(req request) *entity { return &entity{} }
func UpdateToDomain(entity *entity, req request) {}
func PatchToDomain(entity *entity, req request) {}
func ToResponse(entity *entity) response { return response{} }

func newThingService(r repo) (usecase.CRUDUseCasePort[entity, string, string, request, request, request, response], error) {
	return usecase.NewMappedStringIDAuditDomainCRUDUseCase(usecase.MappedDomainCRUDConfig[entity, string, request, request, request, response]{
		Repo:         r,
		CreateMapper: CreateToDomain,
		UpdateMapper: UpdateToDomain,
		PatchMapper:  PatchToDomain,
		ToResponse:   ToResponse,
		Public:       true,
	})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeCRUDConstructorWrapperDuplicate)
}

func TestValidateModuleRejectsValidatedPublicMappedCRUDUseCaseLiteral(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/thing_usecase.go", `package usecase

import (
	"context"

	"github.com/irovee/starter-base/usecase"
)

type entity struct {
	ID string
}

type request struct {
	Name string
}

type response struct {
	Name string
}

type repo struct{}

func CreateToDomain(req request) *entity { return &entity{} }
func UpdateToDomain(entity *entity, req request) {}
func PatchToDomain(entity *entity, req request) {}
func ToResponse(entity *entity) response { return response{} }
func Validate(context.Context, *entity) error { return nil }

func NewThingUseCase(r repo) (usecase.CRUDUseCasePort[entity, string, string, request, request, request, response], error) {
	return usecase.NewMappedStringIDAuditDomainCRUDUseCase(usecase.MappedDomainCRUDConfig[entity, string, request, request, request, response]{
		Repo:         r,
		CreateMapper: CreateToDomain,
		UpdateMapper: UpdateToDomain,
		PatchMapper:  PatchToDomain,
		ToResponse:   ToResponse,
		Validate:     Validate,
		Public:       true,
	})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeCRUDConstructorWrapperDuplicate)
}

func TestValidateModuleRejectsDuplicateCRUDResourceConstructorWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/product_handler.go", `package handlers

import (
	"context"

	"github.com/irovee/starter-base/httpx"
)

type entity struct {
	ID string
}

type request struct {
	Name string
}

type response struct {
	Name string
}

type repo struct{}

func build(r repo) (any, error) {
	return httpx.NewCRUDDomainResource(httpx.CRUDDomainResourceConfig[entity, string, request, request, request, response]{
		Repo: r,
		Create: func(context.Context, request) (*entity, error) { return &entity{}, nil },
		Update: func(context.Context, *entity, request) error { return nil },
		Patch: func(context.Context, *entity, request) error { return nil },
		Response: func(context.Context, *entity) response { return response{} },
		Public: true,
		UseStringIDAuditLifecycle: true,
	})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeCRUDConstructorWrapperDuplicate)
}

func TestValidateModuleAllowsBaseCRUDResourceConstructorHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/product_handler.go", `package handlers

import (
	"context"

	"github.com/irovee/starter-base/httpx"
)

type entity struct {
	ID string
}

type request struct {
	Name string
}

type response struct {
	Name string
}

type repo struct{}

func build(r repo) (any, error) {
	return httpx.NewStringIDAuditCRUDDomainResource(httpx.CRUDDomainResourceConfig[entity, string, request, request, request, response]{
		Repo: r,
		Create: func(context.Context, request) (*entity, error) { return &entity{}, nil },
		Update: func(context.Context, *entity, request) error { return nil },
		Patch: func(context.Context, *entity, request) error { return nil },
		Response: func(context.Context, *entity) response { return response{} },
		Public: true,
	})
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDuplicateCRUDAuditLifecycleInHTTPAPIRouteFile(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/product_lifecycle_routes.go", `package httpapi

import (
	"time"

	"github.com/irovee/starter-base/httpx"
	baseusecase "github.com/irovee/starter-base/usecase"
)

func route() {
	_, _ = httpx.NewCRUDDomainResource(httpx.CRUDDomainResourceConfig[struct{
		ID string
		CreatedAt time.Time
		UpdatedAt time.Time
	}, string, any, any, any, any]{
		BeforeAdd: func(entity *struct{
			ID string
			CreatedAt time.Time
			UpdatedAt time.Time
		}) error {
			now := time.Now().UTC()
			entity.ID = baseusecase.DefaultIDGenerator()
			entity.CreatedAt = now
			entity.UpdatedAt = now
			return nil
		},
		BeforeWrite: func(entity *struct{
			ID string
			CreatedAt time.Time
			UpdatedAt time.Time
		}) error {
			entity.UpdatedAt = time.Now().UTC()
			return nil
		},
	})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeCRUDAuditLifecycleDuplicate)
}

func TestValidateModuleAllowsBaseCRUDAuditLifecycleHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/product_usecase.go", `package usecase

	import (
		"time"

		"github.com/irovee/starter-base/httpx"
	)

func build() {
	_, _ = httpx.NewStringIDAuditCRUDDomainResource(httpx.CRUDDomainResourceConfig[struct{
		ID string
		CreatedAt time.Time
		UpdatedAt time.Time
	}, string, any, any, any, any]{
	})
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDuplicateWorkflowAuditLifecycleWithEmbeddedBaseModel(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/workflow.go", `package usecase

import (
	"time"

	"github.com/irovee/starter-base/model"
	baseusecase "github.com/irovee/starter-base/usecase"
)

type record struct {
	model.BaseModel
	ID string
}

func build(now time.Time) record {
	return record{
		BaseModel: model.BaseModel{
			CreatedAt: now,
			UpdatedAt: now,
		},
		ID: baseusecase.DefaultIDGenerator(),
	}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeWorkflowAuditLifecycleDuplicate)
}

func TestValidateModuleAllowsEmbeddedBaseModelLifecycleHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/workflow.go", `package usecase

import (
	"time"

	"github.com/irovee/starter-base/model"
	baseusecase "github.com/irovee/starter-base/usecase"
)

type record struct {
	model.BaseModel
	ID string
}

func build(now time.Time) record {
	row := record{ID: baseusecase.DefaultIDGenerator()}
	_ = baseusecase.InitializeStringIDAuditEntityWithIDAt(&row, row.ID, now)
	return row
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDuplicateDirectWorkflowAuditLifecycle(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/workflow.go", `package usecase

import (
	"time"

	"github.com/google/uuid"
)

type record struct {
	ID        string
	CreatedAt time.Time
	UpdatedAt time.Time
	CreatedBy string
	UpdatedBy string
}

func build(now time.Time, actorID string) record {
	return record{
		ID:        uuid.NewString(),
		CreatedAt: now,
		UpdatedAt: now,
		CreatedBy: actorID,
		UpdatedBy: actorID,
	}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeWorkflowAuditLifecycleDuplicate)
}

func TestValidateModuleAllowsDirectWorkflowLifecycleHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/workflow.go", `package usecase

import (
	"time"

	"github.com/google/uuid"
	baseusecase "github.com/irovee/starter-base/usecase"
)

type record struct {
	ID        string
	CreatedAt time.Time
	UpdatedAt time.Time
	CreatedBy string
	UpdatedBy string
}

func build(now time.Time, actorID string) record {
	row := record{}
	_ = baseusecase.InitializeStringIDAuditActorEntityWithIDAt(&row, uuid.NewString(), actorID, now)
	return row
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsDirectWorkflowNowCommandLifecycle(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/workflow.go", `package usecase

import (
	"time"

	"github.com/google/uuid"
)

type createCommand struct {
	ID  string
	Now time.Time
}

func build(now time.Time) createCommand {
	return createCommand{
		ID:  uuid.NewString(),
		Now: now,
	}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeWorkflowAuditLifecycleDuplicate)
}

func TestValidateModuleAllowsWorkflowNowCommandLifecycleHelper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/workflow.go", `package usecase

import (
	"time"

	"github.com/google/uuid"
	baseusecase "github.com/irovee/starter-base/usecase"
)

type createCommand struct {
	ID  string
	Now time.Time
}

func build(now time.Time) createCommand {
	row := createCommand{}
	_ = baseusecase.InitializeStringIDNowCommandWithIDAt(&row, uuid.NewString(), now)
	return row
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsResourceDefinitionLocalFieldHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/order/resource_definition.go", `package order

import "github.com/irovee/starter-base/basemetadata"

func idField() basemetadata.FieldDefinition {
	return basemetadata.FieldDefinition{
		Name: "ID", JSONName: "id", DBColumn: "id", DataType: basemetadata.STRING, GoType: "string",
	}
}

func stringField(name, json string) basemetadata.FieldDefinition {
	return basemetadata.StringField(name, json, "size:120", false, true, true, true, true)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeMetadataFieldBuilderDuplicate)
}

func TestValidateModuleRejectsResourceDefinitionLocalFieldBuilderVars(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/order/resource_definition.go", `package order

import "github.com/irovee/starter-base/basemetadata"

var idField = basemetadata.FieldDefinition{
	Name: "ID", JSONName: "id", DBColumn: "id", DataType: basemetadata.STRING, GoType: "string",
}

var auditFields = map[string]basemetadata.FieldDefinition{
	"created_at": basemetadata.AuditTimeField("CreatedAt", "created_at", true),
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeMetadataFieldBuilderDuplicate)
}

func TestValidateModuleAllowsAnnotatedLocalMetadataFieldBuilderWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/productmeta/fields.go", `package productmeta

import "github.com/irovee/starter-base/basemetadata"

// base:allow-local-metadata-builder
func StringField(name, json, gorm string, required bool) basemetadata.FieldDefinition {
	return basemetadata.StringField(name, json, gorm, required, true, true, true, true)
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsAuthoredModuleLocalPostgresBootstrap(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/repository/postgres/db.go", `package postgres

import (
	"fmt"
	"log"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func NewDB(dsn string, debug bool) (*gorm.DB, error) {
	if dsn == "" {
		return nil, fmt.Errorf("APP_DB_DSN is required")
	}
	cfg := &gorm.Config{}
	if debug {
		cfg.Logger = logger.New(log.Default(), logger.Config{LogLevel: logger.Info})
	}
	return gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), cfg)
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeModuleLocalDBBootstrapDuplicate)
}

func TestValidateModuleAllowsThinModuleLocalPostgresWrapper(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/repository/postgres/db.go", `package postgres

import (
	basedb "github.com/irovee/starter-base/db"
	"gorm.io/gorm"
)

func NewDB(dsn string, debug bool) (*gorm.DB, error) {
	return basedb.OpenPostgres(dsn, debug, "APP_DB_DSN is required")
}
`)

	assertClean(t, dir)
}

func TestValidateModuleAllowsAnnotatedResourceDefinitionLocalFieldBuilderVar(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/order/resource_definition.go", `package order

import "github.com/irovee/starter-base/basemetadata"

// base:allow-local-metadata-builder
var idField = basemetadata.FieldDefinition{
	Name: "ID", JSONName: "id", DBColumn: "id", DataType: basemetadata.STRING, GoType: "string",
}
`)

	assertClean(t, dir)
}

func TestValidateModuleAllowsBaseWorkflowHTTPHelpers(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "httpx/workflow.go", `package httpx

import "github.com/gin-gonic/gin"

func BindWorkflowJSON(c *gin.Context, out any) bool {
	return true
}

func WriteWorkflowResult(c *gin.Context, status int, payload any, err error) {
}
`)

	assertClean(t, dir)
}

func TestValidateModuleAllowanceIsLineScoped(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "handler.go", `package app

import "github.com/gin-gonic/gin"

func allowed(c *gin.Context) {
	// base:allow-direct-json-success
	c.JSON(200, gin.H{"status": "ok"})
}

func rejected(c *gin.Context) {
	c.JSON(200, gin.H{"status": "ok"})
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	if len(report.Violations) != 1 {
		t.Fatalf("expected one violation, got %#v", report.Violations)
	}
	assertCode(t, report, "direct_json_success")
}

func TestValidateModuleRejectsResponseErrorJSON(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "handler.go", `package app

import "github.com/gin-gonic/gin"

func handler(c *gin.Context) {
	status, payload := responseError()
	c.JSON(status, payload)
}

func responseError() (int, any) {
	return 400, map[string]any{"error": "bad request"}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "direct_json_error")
}

func TestValidateModuleRejectsHTTPStatusConstantsInUsecase(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/action.go", `package usecase

import "net/http"

func execute() int {
	return http.StatusOK
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "usecase_http_import")
	assertCode(t, report, "usecase_http_status_constant")
}

func TestValidateModuleRejectsHTTPClientInUsecase(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/action.go", `package usecase

import "net/http"

func execute() *http.Client {
	return http.DefaultClient
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "usecase_http_import")
}

func TestValidateModuleAllowsHTTPProviderAdapter(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/provider/foo/client.go", `package foo

import "net/http"

func execute() *http.Client {
	return http.DefaultClient
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsRepositoryImportInHTTPAPI(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "github.com/yourorg/example/internal/repository/postgres"

func route() {
	_ = postgres.NewRepository
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "handler_repository_import")
}

func TestValidateModuleRejectsHTTPDTOImportInAuthoredDomainCode(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/comment/service.go", `package comment

import "github.com/yourorg/example/internal/api/httpapi/dto"

type Service interface {
	Create(dto.CommentCreateRequest) error
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/dto/comment.go", `package dto

type CommentCreateRequest struct{}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "domain_http_dto_import")
}

func TestValidateModuleAllowsGeneratedDomainDTOBridge(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/comment/mapper.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Code generated by swaggerparams; DO NOT EDIT.
// Generator: monkgen base.v1
package comment

import "github.com/yourorg/example/internal/api/httpapi/dto"

func ToResponse() dto.CommentResponse {
	return dto.CommentResponse{}
}
`)
	writeStaticCheckFile(t, dir, "internal/api/httpapi/dto/comment.go", `package dto

type CommentResponse struct{}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsAnnotatedRepositoryRouteRegistrationImport(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	// base:allow-repository-route-registration
	"github.com/yourorg/example/internal/repository/postgres"
)

func route() {
	_ = postgres.NewRepository
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "handler_repository_import")
}

func TestValidateModuleRejectsIncompleteServerAndProductionConfig(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "config.go", `package app

import "github.com/irovee/starter-base/httpx"

func config() {
	_ = httpx.ServerConfig{ReadTimeout: 1}
	_ = httpx.ProductionConfig{RequireReadiness: true}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "server_config_incomplete")
	assertCode(t, report, "production_config_incomplete")
}

func TestValidateModuleRejectsCRUDUseCaseWithoutAuthorizationMode(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "usecase.go", `package app

import baseusecase "github.com/irovee/starter-base/usecase"

func usecase() {
	_ = baseusecase.CRUDUseCaseConfig[Entity, string, string, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo: repo,
	}
}

type Entity struct{}
type CreateRequest struct{}
type UpdateRequest struct{}
type PatchRequest struct{}
type Response struct{}
var repo any
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "crud_authorization_missing")
}

func TestValidateModuleRejectsRawSQLUnlessAllowed(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "repo.go", `package app

func list(db DB) {
	db.Where("status = ? AND id IN (SELECT user_id FROM accounts)", "active")
}

type DB interface {
	Where(string, ...any) DB
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "raw_sql")

	allowed := t.TempDir()
	writeStaticCheckFile(t, filepath.Join(allowed, "repository"), "base.go", `package repository

func list(db DB) {
	db.Where("status = ? AND id IN (SELECT user_id FROM accounts)", "active")
}

type DB interface {
	Where(string, ...any) DB
}
`)
	assertClean(t, allowed)
}

func TestValidateModuleRejectsInvalidSourceAndStaleRepositoryConstructor(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "broken.go", `package`)
	writeStaticCheckFile(t, dir, "internal/repository/postgres/comment_repo.go", `package postgres

import "github.com/irovee/starter-base/repository"

func repo(db any, spec any) {
	base := repository.NewRepositoryFromSpec(db, spec)
	_ = base
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "invalid_go_file")
	assertCode(t, report, "stale_repository_constructor")
}

func TestValidateModuleRejectsMissingDTOType(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/dto/comment.go", `package dto

type CommentResponse struct{}
`)
	writeStaticCheckFile(t, dir, "internal/domain/comment/mapper.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Code generated by swaggerparams; DO NOT EDIT.
// Generator: monkgen base.v1
package comment

import "github.com/yourorg/example/internal/api/httpapi/dto"

func mapComment(req dto.CommentCreateRequest) dto.CommentResponse {
	return dto.CommentResponse{}
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "missing_dto_type")
}

func TestValidateModuleRejectsSwaggerContractViolations(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/routes.swagger.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Code generated by swaggerparams; DO NOT EDIT.
// Generator: monkgen base.v1
package handlers

// BrokenSwaggerDoc documents the endpoint.
// @Summary Broken
// @Param payload body MissingRequest true "Payload"
// @Success 200 {object} MissingResponse
// @Router v1/broken [get]
func BrokenSwaggerDoc() {}

// DuplicateSwaggerDoc documents the endpoint.
// @Summary Duplicate
// @Router v1/broken [get]
func DuplicateSwaggerDoc() {}

// SearchSwaggerDoc documents the endpoint.
// @Summary Search
// @Param search query string false "Search"
// @Router /v1/search [get]
func SearchSwaggerDoc() {}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "swagger_contract_missing_type")
	assertCode(t, report, "swagger_contract_invalid_router")
	assertCode(t, report, "swagger_contract_removed_search")
}

func TestValidateModuleRejectsRemovedSearchInSwaggerArtifacts(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "docs/swagger.json", `{"paths":{"/v1/items":{"get":{"parameters":[{"name":"search","in":"query"}]}}}}`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "swagger_contract_removed_search")
}

func TestValidateModuleAllowsPluralSearchFieldsMetadata(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "resource_definition.go", `package domain

type OptionSourceDefinition struct {
	SearchFields []string
}

var options = OptionSourceDefinition{SearchFields: []string{"name", "code"}}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsLegacySearchFieldIdentifier(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "filter.go", `package domain

type SearchField string
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, basevalidation.CodeLegacySearchField)
}

func TestValidateModuleRejectsGORMOutsidePersistenceBoundary(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/order.go", `package usecase

import (
	"context"

	"gorm.io/gorm"
)

type Service struct {
	db *gorm.DB
}

func (s Service) List(ctx context.Context) error {
	return s.db.WithContext(ctx).Where("status = ?", "pending").Find(&[]Order{}).Error
}

type Order struct{}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "gorm_boundary_import")
	assertCode(t, report, "gorm_boundary_call")
}

func TestValidateModuleAllowsGORMInsideRepositoryBoundary(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/repository/postgres/order_repo.go", `package postgres

import (
	"context"

	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func (r Repository) List(ctx context.Context) error {
	return r.db.WithContext(ctx).Where("status = ?", "pending").Find(&[]Order{}).Error
}

type Order struct{}
`)

	assertClean(t, dir)
}

func TestValidateBaseAllowsOnlyDeclaredInfrastructurePersistenceFiles(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "go.mod", "module github.com/irovee/starter-base\n")
	writeStaticCheckFile(t, dir, "moduleops/postgres/inbox.go", `package postgres

import "gorm.io/gorm"

func reserve(db *gorm.DB) error {
	return db.Exec("INSERT INTO event_inbox (event_id) VALUES (?)", "event-1").Error
}
`)
	assertClean(t, dir)
}

func TestValidateBaseRejectsUndeclaredInfrastructurePersistenceFile(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "go.mod", "module github.com/irovee/starter-base\n")
	writeStaticCheckFile(t, dir, "moduleops/postgres/ad_hoc.go", `package postgres

import "gorm.io/gorm"

func mutate(db *gorm.DB) error {
	return db.Exec("DELETE FROM event_inbox").Error
}
`)
	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "gorm_boundary_import")
	assertCode(t, report, "gorm_boundary_call")
	assertCode(t, report, "raw_sql")
}

func TestValidateModuleRejectsDatabaseSQLOutsidePersistenceBoundary(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/order.go", `package usecase

import "database/sql"

type Service struct {
	db *sql.DB
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "sql_boundary_import")
}

func TestValidateModuleAllowsDatabaseSQLInsideRepositoryBoundary(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/repository/postgres/order_repo.go", `package postgres

import "database/sql"

type Repository struct {
	db *sql.DB
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsGORMInHandwrittenHTTPRouteRegistration(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import "gorm.io/gorm"

func NewRouter(db *gorm.DB) {}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "gorm_boundary_import")
}

func TestValidateModuleRejectsAnnotatedGORMInHandwrittenHTTPRouteRegistration(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/router.go", `package httpapi

import (
	// base:allow-gorm-route-registration
	"gorm.io/gorm"
)

func NewRouter(db *gorm.DB) {}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "gorm_boundary_import")
}

func TestValidateModuleRejectsHandlerRepositoryImport(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/api/httpapi/handlers/order_handler.go", `package handlers

import repo "github.com/yourorg/example/internal/repository/postgres"

var _ = repo.NewOrderRepository
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "handler_repository_import")
}

func TestValidateModuleRejectsRuntimeToolingImports(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/order.go", `package usecase

import generatedcheck "github.com/irovee/starter-base/generated"

var _ = generatedcheck.ManifestFile
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "runtime_tooling_import")
}

func TestValidateModuleAllowsToolingImportsInGenerateShim(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/order/generate.go", `package order

import fieldgen "github.com/irovee/starter-base/cmd/fieldgen"

var _ = fieldgen.Main
`)

	assertClean(t, dir)
}

func TestValidateModuleAllowsToolingImportsInTests(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/order_test.go", `package usecase

import basevalidation "github.com/irovee/starter-base/validation"

var _ = basevalidation.CodeModuleContractMissing
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsRepositoryUsecaseImport(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/repository/postgres/order_repo.go", `package postgres

import uc "github.com/yourorg/example/internal/usecase"

var _ = uc.OrderStore(nil)
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "repository_usecase_import")
}

func TestValidateModuleRejectsRepositoryAPIImport(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/repository/postgres/order_repo.go", `package postgres

import dto "github.com/yourorg/example/internal/api/httpapi/dto"

var _ dto.OrderResponse
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "repository_api_import")
}

func TestValidateModuleRejectsUsecaseRepositoryImport(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/usecase/order_usecase.go", `package usecase

import repo "github.com/yourorg/example/internal/repository/postgres"

var _ = repo.NewOrderRepository
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "usecase_repository_import")
}

func TestValidateModuleRejectsServiceRepositoryImport(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/service/order_service.go", `package service

import repo "github.com/yourorg/example/internal/repository"

var _ = repo.NewOrderRepository
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "usecase_repository_import")
}

func TestValidateModuleRejectsTenantFieldAsRequestInput(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/order/resource_definition.go", `package order

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{
	Fields: map[string]basemetadata.FieldDefinition{
		"tenant_id": {
			JSONName:    "tenant_id",
			DBColumn:    "tenant_id",
			Requestable: true,
		},
	},
}
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "tenant_requestable_field")
}

func TestValidateModuleAllowsTenantFieldAsPersistenceMetadata(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/order/resource_definition.go", `package order

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{
	Fields: map[string]basemetadata.FieldDefinition{
		"tenant_id": {
			JSONName:    "tenant_id",
			DBColumn:    "tenant_id",
			Requestable: false,
			Creatable:   false,
			Updatable:   false,
			Patchable:   false,
		},
	},
}
`)

	assertClean(t, dir)
}

func TestValidateModuleRejectsMissingGeneratedHeader(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/order/order.gen.go", `package order
import "fmt"
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_artifact_header")
}

func TestValidateModuleRejectsMissingGeneratedSignature(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/order/order.gen.go", `// Code generated by monkgen. DO NOT EDIT.
package order
`)

	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	assertCode(t, report, "generated_artifact_header")
}

func TestValidateModuleAllowsGeneratedHeader(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "internal/domain/order/order.gen.go", `// Code generated by monkgen. DO NOT EDIT.
// Code generated by swaggerparams; DO NOT EDIT.
// Generator: monkgen base.v1
package order
`)

	assertClean(t, dir)
}

func assertClean(t *testing.T, dir string) {
	t.Helper()
	report, err := ValidateModule(dir, "migrations")
	if err != nil {
		t.Fatalf("validate module: %v", err)
	}
	if len(report.Violations) != 0 {
		t.Fatalf("expected no violations, got %#v", report.Violations)
	}
}

func assertNoCode(t *testing.T, report Report, code string) {
	t.Helper()
	for _, violation := range report.Violations {
		if violation.Code == code {
			t.Fatalf("unexpected violation code %q in %#v", code, report.Violations)
		}
	}
}

func TestValidateBootstrappedModuleServerHelperAllowsHostedRuntimePair(t *testing.T) {
	dir := t.TempDir()
	writeStaticCheckFile(t, dir, "cmd/server/main.go", `package main

import base "github.com/irovee/starter-base"

func main() { _ = base.RunHostedRuntime(nil) }
`)
	writeStaticCheckFile(t, dir, "internal/bootstrap/app.go", `package bootstrap

import basedb "github.com/irovee/starter-base/db"

func NewApp() { basedb.NewHostedPostgresRuntime() }
`)

	if violations := validateBootstrappedModuleServerHelper(dir); len(violations) != 0 {
		t.Fatalf("expected hosted runtime pair to pass, got %#v", violations)
	}
}
