// Package basecontract provides reusable contract tests for modules that
// compose the base framework.
//
// Module tests should call these helpers instead of copying resource,
// tenant, HTTP, repository, or Swagger contract assertions into every module.
package basecontract

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/swaggercontract"
	"github.com/irovee/starter-base/swaggerparams"
)

// RepositorySpecValidator validates one repository contract.
//
// Generated repository spec tests can expose closures that call
// repository.ValidateSpecContract without forcing basecontract to know each
// module's entity, ID, or filter-field generic types.
type RepositorySpecValidator func() error

// ContractValidator runs one optional module contract check.
//
// Use this for route metadata, custom repository specs, or module-specific
// checks that still belong in the standard contract test entry point.
type ContractValidator func(testing.TB)

// StandardRouteContract bundles the standard route-set registration contract
// with the matching route metadata validators.
type StandardRouteContract struct {
	RouteSetNames   []string
	RouteValidators []ContractValidator
}

// RouteMetadataValidator adapts typed route metadata into the shared contract
// validator shape used by StandardModuleContract.
func RouteMetadataValidator[T any](routes []httpx.RouteDef[T]) ContractValidator {
	return func(tb testing.TB) {
		TestRouteMetadataContract(tb, routes)
	}
}

// SwaggerRouteMetadataValidator adapts Swagger route metadata into the shared
// contract validator shape used by StandardModuleContract.
func SwaggerRouteMetadataValidator(routes []swaggerparams.RouteConfig) ContractValidator {
	return func(tb testing.TB) {
		TestSwaggerRouteMetadataContract(tb, routes)
	}
}

// SwaggerRouteMetadataValidatorWithDocs adapts the canonical docs Swagger route
// metadata into the shared contract validator shape used by
// StandardModuleContract.
func SwaggerRouteMetadataValidatorWithDocs(swaggerRoutes func(string) []swaggerparams.RouteConfig) ContractValidator {
	return func(tb testing.TB) {
		if swaggerRoutes == nil {
			tb.Fatalf("swagger routes helper is nil")
		}
		TestSwaggerRouteMetadataContract(tb, swaggerRoutes("docs"))
	}
}

// RoutePermissionValidator adapts typed route permissions and a module
// permission catalog into the shared contract validator shape.
func RoutePermissionValidator[T any](routes []httpx.RouteDef[T], catalog []httpx.PermissionDefinition) ContractValidator {
	return func(tb testing.TB) {
		TestRoutePermissionContract(tb, routes, catalog)
	}
}

// PermissionCatalogValidator adapts a module permission catalog into the
// shared contract validator shape.
func PermissionCatalogValidator(moduleName string, catalog []httpx.PermissionDefinition) ContractValidator {
	return func(tb testing.TB) {
		TestPermissionCatalogContract(tb, moduleName, catalog)
	}
}

// ErrorCodeCatalogValidator adapts an error-code catalog into the shared
// contract validator shape.
func ErrorCodeCatalogValidator(catalog []baseerrors.CodeDefinition) ContractValidator {
	return func(tb testing.TB) {
		TestErrorCodeCatalogContract(tb, catalog)
	}
}

// StandardRouteSetNames returns the standard RouteSetNames contract for
// modules that publish route metadata through App.RegisterRouteMetadata.
func StandardRouteSetNames(hasSwagger bool) []string {
	if hasSwagger {
		return []string{"route-metadata", "swagger-route-metadata"}
	}
	return []string{"route-metadata"}
}

// StandardRouteMetadataSetNames returns the standard RouteSetNames contract
// for modules that publish route metadata through
// App.RegisterStandardRouteMetadata or App.RegisterRouteMetadata.
func StandardRouteMetadataSetNames(hasSwagger bool) []string {
	return StandardRouteSetNames(hasSwagger)
}

// SwaggerRouteSetNames returns the standard RouteSetNames contract for modules
// that publish Swagger-only route metadata through App.RegisterSwaggerRouteMetadata
// or the equivalent App.RegisterRouteSet("swagger-route-metadata", ...).
func SwaggerRouteSetNames() []string {
	return []string{"swagger-route-metadata"}
}

// StandardRouteRuntimeSetNames returns the standard RouteSetNames contract for
// modules that publish typed route runtime through App.RegisterStandardRouteRuntime
// or App.RegisterStandardRouteRuntimeWithSwagger.
func StandardRouteRuntimeSetNames(runtimeName string, hasSwagger bool) []string {
	names := make([]string, 0, 2)
	if name := strings.TrimSpace(runtimeName); name != "" {
		names = append(names, name)
	}
	if hasSwagger {
		names = append(names, "swagger-route-metadata")
	}
	return names
}

// StandardRouteValidators returns the standard RouteValidators contract for
// modules that publish typed route metadata and optional Swagger route metadata
// through App.RegisterRouteMetadata.
func StandardRouteValidators[T any](routes []httpx.RouteDef[T], swaggerRoutes ...[]swaggerparams.RouteConfig) []ContractValidator {
	validators := []ContractValidator{RouteMetadataValidator(routes)}
	if len(swaggerRoutes) > 0 && swaggerRoutes[0] != nil {
		validators = append(validators, SwaggerRouteMetadataValidator(swaggerRoutes[0]))
	}
	return validators
}

// StandardRouteMetadataValidators returns the standard RouteValidators
// contract for modules that publish typed route metadata through
// App.RegisterStandardRouteMetadata or App.RegisterRouteMetadata.
func StandardRouteMetadataValidators[T any](routes []httpx.RouteDef[T]) []ContractValidator {
	return StandardRouteValidators(routes)
}

// StandardRouteMetadataContract returns the standard RouteSetNames and
// RouteValidators contract for modules that publish typed route metadata
// through App.RegisterStandardRouteMetadata or App.RegisterRouteMetadata.
func StandardRouteMetadataContract[T any](routes []httpx.RouteDef[T]) StandardRouteContract {
	return StandardRouteContract{
		RouteSetNames:   StandardRouteMetadataSetNames(false),
		RouteValidators: StandardRouteMetadataValidators(routes),
	}
}

// StandardRouteValidatorsWithDocsSwagger returns the standard RouteValidators
// contract for modules that publish typed route metadata plus the canonical
// docs Swagger metadata through App.RegisterRouteMetadata.
func StandardRouteValidatorsWithDocsSwagger[T any](routes []httpx.RouteDef[T], swaggerRoutes func(string) []swaggerparams.RouteConfig) []ContractValidator {
	if swaggerRoutes == nil {
		return StandardRouteValidators(routes)
	}
	return StandardRouteValidators(routes, swaggerRoutes("docs"))
}

// StandardRouteMetadataValidatorsWithDocsSwagger returns the standard
// RouteValidators contract for modules that publish typed route metadata plus
// canonical docs Swagger metadata through
// App.RegisterStandardRouteMetadataWithSwagger or App.RegisterRouteMetadata.
func StandardRouteMetadataValidatorsWithDocsSwagger[T any](routes []httpx.RouteDef[T], swaggerRoutes func(string) []swaggerparams.RouteConfig) []ContractValidator {
	return StandardRouteValidatorsWithDocsSwagger(routes, swaggerRoutes)
}

// StandardRouteMetadataContractWithDocsSwagger returns the standard
// RouteSetNames and RouteValidators contract for modules that publish typed
// route metadata plus canonical docs Swagger metadata through
// App.RegisterStandardRouteMetadataWithSwagger,
// App.RegisterStandardRouteMetadataWithDocsSwagger, or
// App.RegisterRouteMetadata.
func StandardRouteMetadataContractWithDocsSwagger[T any](routes []httpx.RouteDef[T], swaggerRoutes func(string) []swaggerparams.RouteConfig) StandardRouteContract {
	return StandardRouteContract{
		RouteSetNames:   StandardRouteMetadataSetNames(true),
		RouteValidators: StandardRouteMetadataValidatorsWithDocsSwagger(routes, swaggerRoutes),
	}
}

// StandardRouteRuntimeValidators returns the standard RouteValidators contract
// for modules that publish typed route runtime through
// App.RegisterStandardRouteRuntime.
func StandardRouteRuntimeValidators[T any](routes []httpx.RouteDef[T]) []ContractValidator {
	return StandardRouteValidators(routes)
}

// StandardRouteRuntimeContract returns the standard RouteSetNames and
// RouteValidators contract for modules that publish typed route runtime
// through App.RegisterStandardRouteRuntime.
func StandardRouteRuntimeContract[T any](runtimeName string, routes []httpx.RouteDef[T]) StandardRouteContract {
	return StandardRouteContract{
		RouteSetNames:   StandardRouteRuntimeSetNames(runtimeName, false),
		RouteValidators: StandardRouteRuntimeValidators(routes),
	}
}

// StandardRouteRuntimeValidatorsWithDocsSwagger returns the standard
// RouteValidators contract for modules that publish typed route runtime plus
// canonical docs Swagger metadata through
// App.RegisterStandardRouteRuntimeWithSwagger.
func StandardRouteRuntimeValidatorsWithDocsSwagger[T any](routes []httpx.RouteDef[T], swaggerRoutes func(string) []swaggerparams.RouteConfig) []ContractValidator {
	return StandardRouteValidatorsWithDocsSwagger(routes, swaggerRoutes)
}

// StandardRouteRuntimeContractWithDocsSwagger returns the standard
// RouteSetNames and RouteValidators contract for modules that publish typed
// route runtime plus canonical docs Swagger metadata through
// App.RegisterStandardRouteRuntimeWithSwagger.
func StandardRouteRuntimeContractWithDocsSwagger[T any](runtimeName string, routes []httpx.RouteDef[T], swaggerRoutes func(string) []swaggerparams.RouteConfig) StandardRouteContract {
	return StandardRouteContract{
		RouteSetNames:   StandardRouteRuntimeSetNames(runtimeName, true),
		RouteValidators: StandardRouteRuntimeValidatorsWithDocsSwagger(routes, swaggerRoutes),
	}
}

func publishedRouteContract(tb testing.TB, module base.Module) StandardRouteContract {
	tb.Helper()
	if module == nil {
		tb.Fatalf("module is required")
	}
	app := base.NewApp(base.Config{Name: "contract-test"})
	if err := app.Register(module); err != nil {
		tb.Fatalf("module registration failed: %v", err)
	}
	routeSets := app.RouteSets(module.Name())
	if len(routeSets) == 0 {
		tb.Fatalf("module %s does not publish route sets", module.Name())
	}
	var (
		hasMetadata bool
		hasSwagger  bool
		runtimeName string
	)
	for _, routeSet := range routeSets {
		switch routeSet.Name {
		case "route-metadata":
			hasMetadata = true
		case "swagger-route-metadata":
			hasSwagger = true
		default:
			if runtimeName != "" && runtimeName != routeSet.Name {
				tb.Fatalf("module %s publishes multiple runtime route sets: %q and %q", module.Name(), runtimeName, routeSet.Name)
			}
			runtimeName = routeSet.Name
		}
	}
	if hasMetadata && runtimeName != "" {
		tb.Fatalf("module %s publishes both route-metadata and runtime route set %q; choose an explicit route contract helper", module.Name(), runtimeName)
	}
	switch {
	case hasMetadata && hasSwagger:
		return StandardRouteContract{RouteSetNames: StandardRouteMetadataSetNames(true)}
	case hasMetadata:
		return StandardRouteContract{RouteSetNames: StandardRouteMetadataSetNames(false)}
	case runtimeName != "" && hasSwagger:
		return StandardRouteContract{RouteSetNames: StandardRouteRuntimeSetNames(runtimeName, true)}
	case runtimeName != "":
		return StandardRouteContract{RouteSetNames: StandardRouteRuntimeSetNames(runtimeName, false)}
	default:
		tb.Fatalf("module %s does not publish a standard metadata or runtime route set", module.Name())
		return StandardRouteContract{}
	}
}

// StandardPublishedRouteContract returns the standard route-contract shape by
// inferring whether Module.Register publishes typed route metadata or typed
// route runtime.
func StandardPublishedRouteContract[Deps any](tb testing.TB, module base.Module, routes []httpx.RouteDef[Deps]) StandardRouteContract {
	tb.Helper()
	published := publishedRouteContract(tb, module)
	switch {
	case len(published.RouteSetNames) == 1 && strings.TrimSpace(published.RouteSetNames[0]) == "route-metadata":
		return StandardRouteMetadataContract(routes)
	case len(published.RouteSetNames) == 1 && strings.TrimSpace(published.RouteSetNames[0]) != "":
		return StandardRouteRuntimeContract(published.RouteSetNames[0], routes)
	default:
		tb.Fatalf("module %s does not publish a standard metadata or runtime route contract", module.Name())
		return StandardRouteContract{}
	}
}

// StandardPublishedRouteContractWithDocsSwagger returns the standard
// route-contract shape by inferring whether Module.Register publishes typed
// route metadata plus docs Swagger metadata or typed route runtime plus docs
// Swagger basemetadata.
func StandardPublishedRouteContractWithDocsSwagger[Deps any](tb testing.TB, module base.Module, routes []httpx.RouteDef[Deps], swaggerRoutes func(string) []swaggerparams.RouteConfig) StandardRouteContract {
	tb.Helper()
	if swaggerRoutes == nil {
		tb.Fatalf("swagger routes helper is nil")
	}
	published := publishedRouteContract(tb, module)
	switch {
	case len(published.RouteSetNames) == 2 && published.RouteSetNames[0] == "route-metadata" && published.RouteSetNames[1] == "swagger-route-metadata":
		return StandardRouteMetadataContractWithDocsSwagger(routes, swaggerRoutes)
	case len(published.RouteSetNames) == 2 && strings.TrimSpace(published.RouteSetNames[0]) != "" && published.RouteSetNames[1] == "swagger-route-metadata":
		return StandardRouteRuntimeContractWithDocsSwagger(published.RouteSetNames[0], routes, swaggerRoutes)
	default:
		tb.Fatalf("module %s does not publish a standard metadata+swagger or runtime+swagger route contract", module.Name())
		return StandardRouteContract{}
	}
}

// StandardModuleContract describes the reusable contract suite every backend
// module should run.
//
// The module is the only required field. SwaggerArtifact and HTTPHandler are
// optional because some modules are custom-service modules without generated
// Swagger docs, product routers, or repository specs. RouteValidators and
// RepositoryValidators keep extension checks explicit without duplicating the
// common module/resource/tenant/App checks.
type StandardModuleContract struct {
	Module                       base.Module
	SwaggerArtifactPath          string
	SwaggerArtifact              any
	HTTPHandler                  http.Handler
	RouteContract                StandardRouteContract
	RouteSetNames                []string
	RouteValidators              []ContractValidator
	PermissionCatalog            []httpx.PermissionDefinition
	ErrorCodeCatalog             []baseerrors.CodeDefinition
	RepositoryValidators         []RepositorySpecValidator
	RequireOperationalDescriptor bool
}

// StandardModuleOption updates one StandardModuleContract field in the
// base-owned standard module test constructors.
type StandardModuleOption func(*StandardModuleContract)

// WithRequiredOperationalDescriptor makes the moduleops.Provider contract
// mandatory for modules that have completed the operational-contract rollout.
func WithRequiredOperationalDescriptor() StandardModuleOption {
	return func(cfg *StandardModuleContract) {
		if cfg != nil {
			cfg.RequireOperationalDescriptor = true
		}
	}
}

// WithSwaggerArtifact records the canonical docs/swagger.json artifact on a
// StandardModuleContract.
func WithSwaggerArtifact(swaggerArtifact any) StandardModuleOption {
	return func(cfg *StandardModuleContract) {
		if cfg == nil {
			return
		}
		cfg.SwaggerArtifactPath = "docs/swagger.json"
		cfg.SwaggerArtifact = swaggerArtifact
	}
}

// WithGeneratedModuleContracts records generated Swagger and repository
// contract surfaces on a StandardModuleContract.
func WithGeneratedModuleContracts(swaggerArtifact any, validators ...RepositorySpecValidator) StandardModuleOption {
	return func(cfg *StandardModuleContract) {
		if cfg == nil {
			return
		}
		if swaggerArtifact != nil {
			WithSwaggerArtifact(swaggerArtifact)(cfg)
		}
		if len(validators) > 0 {
			WithRepositoryValidators(validators...)(cfg)
		}
	}
}

// WithGeneratedRegisteredHTTPModuleContracts records generated Swagger,
// repository, and zero-dependency registered HTTP contract surfaces on a
// StandardModuleContract.
func WithGeneratedRegisteredHTTPModuleContracts(tb testing.TB, module base.Module, swaggerArtifact any, validators ...RepositorySpecValidator) StandardModuleOption {
	return func(cfg *StandardModuleContract) {
		if cfg == nil {
			return
		}
		WithGeneratedModuleContracts(swaggerArtifact, validators...)(cfg)
		WithRegisteredHTTPHandler(tb, module)(cfg)
	}
}

// WithHTTPHandler records a direct HTTP contract surface on a
// StandardModuleContract.
func WithHTTPHandler(handler http.Handler) StandardModuleOption {
	return func(cfg *StandardModuleContract) {
		if cfg == nil {
			return
		}
		cfg.HTTPHandler = handler
	}
}

// WithRegisteredHTTPHandler records the base-owned registered module HTTP
// contract surface on a StandardModuleContract.
func WithRegisteredHTTPHandler(tb testing.TB, module base.Module) StandardModuleOption {
	return WithHTTPHandler(RegisteredHTTPHandler(tb, module))
}

// WithRepositoryValidators records repository validators on a
// StandardModuleContract.
func WithRepositoryValidators(validators ...RepositorySpecValidator) StandardModuleOption {
	return func(cfg *StandardModuleContract) {
		if cfg == nil || len(validators) == 0 {
			return
		}
		cfg.RepositoryValidators = append(cfg.RepositoryValidators, validators...)
	}
}

// WithPermissionCatalog records the module-owned permission enum catalog.
func WithPermissionCatalog(catalog []httpx.PermissionDefinition) StandardModuleOption {
	return func(cfg *StandardModuleContract) {
		if cfg == nil {
			return
		}
		cfg.PermissionCatalog = append(cfg.PermissionCatalog, catalog...)
	}
}

// WithErrorCodeCatalog records module-owned error-code enum definitions.
func WithErrorCodeCatalog(catalog []baseerrors.CodeDefinition) StandardModuleOption {
	return func(cfg *StandardModuleContract) {
		if cfg == nil {
			return
		}
		cfg.ErrorCodeCatalog = append(cfg.ErrorCodeCatalog, catalog...)
	}
}

// WithStandardResourcePermissionCatalog derives the standard CRUD permission
// enum catalog from module resource definitions and appends any extra custom
// permissions owned by the module.
func WithStandardResourcePermissionCatalog(module base.Module, extra ...httpx.PermissionDefinition) StandardModuleOption {
	catalog := StandardResourcePermissionCatalog(module, extra...)
	return WithPermissionCatalog(catalog)
}

// StandardResourcePermissionCatalog derives the standard CRUD permission enum
// catalog from module resource definitions and appends any extra custom
// permissions owned by the module.
func StandardResourcePermissionCatalog(module base.Module, extra ...httpx.PermissionDefinition) []httpx.PermissionDefinition {
	if module == nil {
		return append([]httpx.PermissionDefinition(nil), extra...)
	}
	catalog := crudResourcesPermissionCatalog(module.Name(), module.Resources())
	if len(extra) > 0 {
		catalog = append(catalog, extra...)
	}
	return catalog
}

// crudResourcesPermissionCatalog returns the standard read/write/delete
// permission enum values for every metadata resource in a module. It is a
// local port of the permissions owner contract so basecontract does not
// import the dual-homed permissions package.
func crudResourcesPermissionCatalog(namespace string, resources []basemetadata.ResourceDefinition) []httpx.PermissionDefinition {
	out := make([]httpx.PermissionDefinition, 0, len(resources)*3)
	for _, resource := range resources {
		out = append(out, crudPermissionDefinitions(namespace, permissionResourceName(resource))...)
	}
	return uniquePermissionDefinitions(out)
}

// crudPermissionDefinitions returns the standard read/write/delete permission
// enum values for a generated CRUD resource.
func crudPermissionDefinitions(namespace string, resource string) []httpx.PermissionDefinition {
	return []httpx.PermissionDefinition{
		httpx.ResourceAction(namespace, resource, httpx.ActionRead, "read "+resource),
		httpx.ResourceAction(namespace, resource, httpx.ActionWrite, "write "+resource),
		httpx.ResourceAction(namespace, resource, httpx.ActionDelete, "delete "+resource),
	}
}

// permissionResourceName returns the canonical permission resource segment for
// a metadata resource. An explicit frontend permission resource remains the
// source of truth; generated resources otherwise derive it from the Go
// resource name and finally the table name.
func permissionResourceName(resource basemetadata.ResourceDefinition) string {
	name := strings.TrimSpace(resource.Frontend.PermissionResource)
	if name == "" {
		name = strings.TrimSpace(resource.Name)
	}
	if name == "" {
		name = strings.TrimSpace(resource.TableName)
	}
	return normalizePermissionResourceName(name)
}

// normalizePermissionResourceName converts Go-style resource names and common
// separators to the canonical lowercase snake-case permission segment.
func normalizePermissionResourceName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}

	runes := []rune(value)
	var out strings.Builder
	underscore := false
	for i, current := range runes {
		if current == '_' || current == '-' || current == ' ' || current == '.' {
			if out.Len() > 0 {
				underscore = true
			}
			continue
		}

		if i > 0 && current >= 'A' && current <= 'Z' {
			previous := runes[i-1]
			nextIsLower := i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z'
			previousIsLower := previous >= 'a' && previous <= 'z'
			previousIsDigit := previous >= '0' && previous <= '9'
			if previousIsLower || previousIsDigit || nextIsLower {
				underscore = true
			}
		}
		if underscore && out.Len() > 0 {
			out.WriteByte('_')
		}
		underscore = false
		out.WriteRune(current)
	}

	return strings.Trim(strings.ToLower(out.String()), "_")
}

// uniquePermissionDefinitions keeps the first definition for each permission
// code while preserving declaration order.
func uniquePermissionDefinitions(defs []httpx.PermissionDefinition) []httpx.PermissionDefinition {
	seen := make(map[httpx.Permission]struct{}, len(defs))
	out := make([]httpx.PermissionDefinition, 0, len(defs))
	for _, definition := range defs {
		if _, exists := seen[definition.Code]; exists {
			continue
		}
		seen[definition.Code] = struct{}{}
		out = append(out, definition)
	}
	return out
}

// GeneratedModuleContractArgs packages one or more standard-module options plus
// repository validators for the generated module-contract helper family.
func GeneratedModuleContractArgs(option StandardModuleOption, validators ...RepositorySpecValidator) []any {
	args := make([]any, 0, 1+len(validators))
	if option != nil {
		args = append(args, option)
	}
	for _, validator := range validators {
		args = append(args, validator)
	}
	return args
}

// WithStandardModuleOptions composes standard-module contract options in order.
func WithStandardModuleOptions(options ...StandardModuleOption) StandardModuleOption {
	return func(contract *StandardModuleContract) {
		for _, option := range options {
			if option != nil {
				option(contract)
			}
		}
	}
}

func standardModuleContract(module base.Module, routeContract StandardRouteContract, opts ...StandardModuleOption) StandardModuleContract {
	cfg := StandardModuleContract{
		Module:        module,
		RouteContract: routeContract,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

// StandardResourceModuleContract returns the standard module-contract shape for
// modules that do not publish route metadata or route runtime from
// Module.Register.
func StandardResourceModuleContract(module base.Module, opts ...StandardModuleOption) StandardModuleContract {
	return standardModuleContract(module, StandardRouteContract{}, opts...)
}

// StandardMetadataModuleContract returns the standard module-contract shape
// for modules that publish typed route metadata through
// App.RegisterStandardRouteMetadata or App.RegisterRouteMetadata.
func StandardMetadataModuleContract[Deps any](module base.Module, routes []httpx.RouteDef[Deps], opts ...StandardModuleOption) StandardModuleContract {
	return standardModuleContract(module, StandardRouteMetadataContract(routes), opts...)
}

// StandardMetadataModuleContractWithDocsSwagger returns the standard
// module-contract shape for modules that publish typed route metadata plus
// canonical docs Swagger metadata through
// App.RegisterStandardRouteMetadataWithSwagger,
// App.RegisterStandardRouteMetadataWithDocsSwagger, or App.RegisterRouteMetadata.
func StandardMetadataModuleContractWithDocsSwagger[Deps any](module base.Module, routes []httpx.RouteDef[Deps], swaggerRoutes func(string) []swaggerparams.RouteConfig, opts ...StandardModuleOption) StandardModuleContract {
	return standardModuleContract(module, StandardRouteMetadataContractWithDocsSwagger(routes, swaggerRoutes), opts...)
}

// StandardRuntimeModuleContract returns the standard module-contract shape for
// modules that publish typed route runtime through App.RegisterStandardRouteRuntime.
func StandardRuntimeModuleContract[Deps any](module base.Module, runtimeName string, routes []httpx.RouteDef[Deps], opts ...StandardModuleOption) StandardModuleContract {
	return standardModuleContract(module, StandardRouteRuntimeContract(runtimeName, routes), opts...)
}

// StandardRuntimeModuleContractWithDocsSwagger returns the standard
// module-contract shape for modules that publish typed route runtime plus
// canonical docs Swagger metadata through
// App.RegisterStandardRouteRuntimeWithSwagger.
func StandardRuntimeModuleContractWithDocsSwagger[Deps any](module base.Module, runtimeName string, routes []httpx.RouteDef[Deps], swaggerRoutes func(string) []swaggerparams.RouteConfig, opts ...StandardModuleOption) StandardModuleContract {
	return standardModuleContract(module, StandardRouteRuntimeContractWithDocsSwagger(runtimeName, routes, swaggerRoutes), opts...)
}

// TestStandardResourceModuleContracts runs the standard module-contract suite
// for modules that do not publish route metadata or route runtime.
func TestStandardResourceModuleContracts(t testing.TB, module base.Module, opts ...StandardModuleOption) {
	t.Helper()
	TestStandardModuleContracts(t, StandardResourceModuleContract(module, opts...))
}

// TestGeneratedResourceModuleContracts runs the standard module-contract suite
// for resource-only modules plus generated Swagger, repository contract, and
// optional standard-module option surfaces.
func TestGeneratedResourceModuleContracts(t testing.TB, module base.Module, swaggerArtifact any, extras ...any) {
	t.Helper()
	opts, validators := splitGeneratedModuleContractArgs(extras...)
	generated := WithGeneratedModuleContracts(swaggerArtifact, validators...)
	opts = append([]StandardModuleOption{generated}, opts...)
	TestStandardResourceModuleContracts(t, module, opts...)
}

// TestStandardMetadataModuleContracts runs the standard module-contract suite
// for modules that publish typed route basemetadata.
func TestStandardMetadataModuleContracts[Deps any](t testing.TB, module base.Module, routes []httpx.RouteDef[Deps], opts ...StandardModuleOption) {
	t.Helper()
	TestStandardModuleContracts(t, StandardMetadataModuleContract(module, routes, opts...))
}

// TestStandardMetadataModuleContractsWithDocsSwagger runs the standard
// module-contract suite for modules that publish typed route metadata plus the
// canonical docs Swagger route basemetadata.
func TestStandardMetadataModuleContractsWithDocsSwagger[Deps any](t testing.TB, module base.Module, routes []httpx.RouteDef[Deps], swaggerRoutes func(string) []swaggerparams.RouteConfig, opts ...StandardModuleOption) {
	t.Helper()
	TestStandardModuleContracts(t, StandardMetadataModuleContractWithDocsSwagger(module, routes, swaggerRoutes, opts...))
}

// TestStandardRuntimeModuleContracts runs the standard module-contract suite
// for modules that publish typed route runtime.
func TestStandardRuntimeModuleContracts[Deps any](t testing.TB, module base.Module, runtimeName string, routes []httpx.RouteDef[Deps], opts ...StandardModuleOption) {
	t.Helper()
	TestStandardModuleContracts(t, StandardRuntimeModuleContract(module, runtimeName, routes, opts...))
}

// TestStandardRuntimeModuleContractsWithDocsSwagger runs the standard
// module-contract suite for modules that publish typed route runtime plus the
// canonical docs Swagger route basemetadata.
func TestStandardRuntimeModuleContractsWithDocsSwagger[Deps any](t testing.TB, module base.Module, runtimeName string, routes []httpx.RouteDef[Deps], swaggerRoutes func(string) []swaggerparams.RouteConfig, opts ...StandardModuleOption) {
	t.Helper()
	TestStandardModuleContracts(t, StandardRuntimeModuleContractWithDocsSwagger(module, runtimeName, routes, swaggerRoutes, opts...))
}

// TestStandardPublishedModuleContracts runs the standard module-contract suite
// after inferring whether Module.Register publishes typed route metadata or
// typed route runtime.
func TestStandardPublishedModuleContracts[Deps any](t testing.TB, module base.Module, routes []httpx.RouteDef[Deps], opts ...StandardModuleOption) {
	t.Helper()
	TestStandardModuleContracts(t, standardModuleContract(module, StandardPublishedRouteContract(t, module, routes), opts...))
}

// TestStandardPublishedModuleContractsWithDocsSwagger runs the standard
// module-contract suite after inferring whether Module.Register publishes
// typed route metadata plus docs Swagger metadata or typed route runtime plus
// docs Swagger basemetadata.
func TestStandardPublishedModuleContractsWithDocsSwagger[Deps any](t testing.TB, module base.Module, routes []httpx.RouteDef[Deps], swaggerRoutes func(string) []swaggerparams.RouteConfig, opts ...StandardModuleOption) {
	t.Helper()
	TestStandardModuleContracts(t, standardModuleContract(module, StandardPublishedRouteContractWithDocsSwagger(t, module, routes, swaggerRoutes), opts...))
}

// TestGeneratedPublishedModuleContracts runs the standard module-contract
// suite for one standard published route surface plus generated Swagger,
// repository contract, and optional standard-module option surfaces.
func TestGeneratedPublishedModuleContracts[Deps any](t testing.TB, module base.Module, routes []httpx.RouteDef[Deps], swaggerArtifact any, extras ...any) {
	t.Helper()
	opts, validators := splitGeneratedModuleContractArgs(extras...)
	generated := WithGeneratedModuleContracts(swaggerArtifact, validators...)
	opts = append([]StandardModuleOption{generated}, opts...)
	TestStandardPublishedModuleContracts(t, module, routes, opts...)
}

// TestGeneratedPublishedModuleContractsWithDocsSwagger runs the standard
// module-contract suite for one standard published route surface plus docs
// Swagger route metadata and generated Swagger/repository/option surfaces.
func TestGeneratedPublishedModuleContractsWithDocsSwagger[Deps any](t testing.TB, module base.Module, routes []httpx.RouteDef[Deps], swaggerRoutes func(string) []swaggerparams.RouteConfig, swaggerArtifact any, extras ...any) {
	t.Helper()
	opts, validators := splitGeneratedModuleContractArgs(extras...)
	generated := WithGeneratedModuleContracts(swaggerArtifact, validators...)
	opts = append([]StandardModuleOption{generated}, opts...)
	TestStandardPublishedModuleContractsWithDocsSwagger(t, module, routes, swaggerRoutes, opts...)
}

// TestGeneratedPublishedRegisteredHTTPModuleContracts runs the standard
// module-contract suite for one standard published route surface plus
// generated Swagger/repository/option surfaces and registered HTTP coverage.
func TestGeneratedPublishedRegisteredHTTPModuleContracts[Deps any](t testing.TB, module base.Module, routes []httpx.RouteDef[Deps], swaggerArtifact any, extras ...any) {
	t.Helper()
	opts, validators := splitGeneratedModuleContractArgs(extras...)
	generated := WithGeneratedRegisteredHTTPModuleContracts(t, module, swaggerArtifact, validators...)
	opts = append([]StandardModuleOption{generated}, opts...)
	TestStandardPublishedModuleContracts(t, module, routes, opts...)
}

// TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger runs the
// standard module-contract suite for one standard published route surface plus
// docs Swagger route metadata, generated Swagger/repository/option surfaces,
// and zero-dependency registered HTTP coverage.
func TestGeneratedPublishedRegisteredHTTPModuleContractsWithDocsSwagger[Deps any](t testing.TB, module base.Module, routes []httpx.RouteDef[Deps], swaggerRoutes func(string) []swaggerparams.RouteConfig, swaggerArtifact any, extras ...any) {
	t.Helper()
	opts, validators := splitGeneratedModuleContractArgs(extras...)
	generated := WithGeneratedRegisteredHTTPModuleContracts(t, module, swaggerArtifact, validators...)
	opts = append([]StandardModuleOption{generated}, opts...)
	TestStandardPublishedModuleContractsWithDocsSwagger(t, module, routes, swaggerRoutes, opts...)
}

// TestStandardModuleContracts runs the base-owned module contract suite.
//
// Architecture contract:
//   - Module tests should call this helper instead of hand-picking individual
//     module, resource, tenant, Swagger, route, and HTTP checks.
//   - Optional route checks pass through RouteValidators.
//   - Optional repository spec checks pass through RepositoryValidators.
//   - Generated per-resource repository tests may still call
//     TestRepositoryContract directly when generic types make central module
//     wiring impractical.
func TestStandardModuleContracts(t testing.TB, cfg StandardModuleContract) {
	t.Helper()
	if cfg.Module == nil {
		t.Fatalf("module is required")
	}
	resources := cfg.Module.Resources()

	TestModuleContract(t, cfg.Module)
	if cfg.RequireOperationalDescriptor {
		if err := ValidateRequiredOperationalDescriptorContract(cfg.Module); err != nil {
			t.Fatalf("required operational descriptor contract failed: %v", err)
		}
	}
	if len(resources) > 0 {
		TestResourceContracts(t, resources)
	}
	TestTenantContract(t, resources)
	if cfg.SwaggerArtifact != nil {
		path := strings.TrimSpace(cfg.SwaggerArtifactPath)
		if path == "" {
			path = "docs/swagger.json"
		}
		TestSwaggerContract(t, path, cfg.SwaggerArtifact)
	}
	if len(cfg.PermissionCatalog) > 0 {
		TestPermissionCatalogContract(t, cfg.Module.Name(), cfg.PermissionCatalog)
	}
	if len(cfg.ErrorCodeCatalog) > 0 {
		TestErrorCodeCatalogContract(t, cfg.ErrorCodeCatalog)
	}
	routeSetNames := cfg.RouteSetNames
	if len(cfg.RouteContract.RouteSetNames) > 0 {
		routeSetNames = append(append([]string{}, cfg.RouteContract.RouteSetNames...), routeSetNames...)
	}
	if len(routeSetNames) > 0 {
		TestRouteSetRegistration(t, cfg.Module, routeSetNames...)
	}
	routeValidators := cfg.RouteValidators
	if len(cfg.RouteContract.RouteValidators) > 0 {
		routeValidators = append(append([]ContractValidator{}, cfg.RouteContract.RouteValidators...), routeValidators...)
	}
	for i, validate := range routeValidators {
		if validate == nil {
			t.Fatalf("route validator %d is nil", i)
		}
		validate(t)
	}
	if len(cfg.RepositoryValidators) > 0 {
		TestRepositoryContract(t, cfg.RepositoryValidators...)
	}
	if cfg.HTTPHandler != nil {
		TestHTTPContract(t, cfg.HTTPHandler)
		return
	}
	TestAppHTTPContract(t, cfg.Module)
}

// TestModuleContract verifies the required base.Module surface.
func TestModuleContract(t testing.TB, module base.Module) {
	t.Helper()
	if err := ValidateModuleContract(module); err != nil {
		t.Fatalf("module contract failed: %v", err)
	}
}

// TestAppHTTPContract verifies the base-owned HTTP contract after module
// registration.
//
// Use this when a module's product router still needs concrete repositories or
// workflow services. The test keeps liveness owned by base.App without forcing
// every module to build fake persistence wiring.
func TestAppHTTPContract(t testing.TB, module base.Module) {
	t.Helper()
	TestHTTPContract(t, RegisteredHTTPHandler(t, module))
}

// RegisteredHTTPHandler returns the base-owned HTTP handler after module
// registration.
//
// Use this when module contract tests should exercise the HTTP surface exactly
// as Module.Register publishes it through base.App.
func RegisteredHTTPHandler(t testing.TB, module base.Module) http.Handler {
	t.Helper()
	app := base.NewApp(base.Config{Name: "contract-test"})
	if err := app.Register(module); err != nil {
		t.Fatalf("module registration failed: %v", err)
	}
	return app.HTTPHandler()
}

// TestRouteSetRegistration verifies that Module.Register publishes the
// expected route-set metadata through base.App.
func TestRouteSetRegistration(t testing.TB, module base.Module, names ...string) {
	t.Helper()
	if err := ValidateRouteSetRegistration(module, names...); err != nil {
		t.Fatalf("route-set registration contract failed: %v", err)
	}
}

// ValidateModuleContract validates the required base.Module surface.
func ValidateModuleContract(module base.Module) error {
	if module == nil {
		return fmt.Errorf("module is nil")
	}
	if strings.TrimSpace(module.Name()) == "" {
		return fmt.Errorf("module name is required")
	}
	if module.Migrations() == nil {
		return fmt.Errorf("module %s migrations fs is required", module.Name())
	}
	if resources := module.Resources(); len(resources) > 0 {
		if err := ValidateResourceContracts(resources); err != nil {
			return err
		}
	}
	if err := ValidateOperationalDescriptorContract(module); err != nil {
		return err
	}
	if provider, ok := module.(base.OnboardingManifestProvider); ok {
		seen := map[string]struct{}{}
		for _, manifest := range provider.OnboardingFlowManifests() {
			if manifest.OwnerModule != module.Name() {
				return fmt.Errorf("module %s onboarding flow %s has owner_module %s", module.Name(), manifest.FlowKey, manifest.OwnerModule)
			}
			if _, exists := seen[manifest.ID()]; exists {
				return fmt.Errorf("module %s publishes duplicate onboarding flow %s", module.Name(), manifest.ID())
			}
			seen[manifest.ID()] = struct{}{}
			if err := base.ValidateOnboardingManifest(manifest); err != nil {
				return fmt.Errorf("module %s onboarding flow %s is invalid: %w", module.Name(), manifest.ID(), err)
			}
		}
	}
	app := base.NewApp(base.Config{Name: "contract-test"})
	if err := app.Register(module); err != nil {
		return fmt.Errorf("module %s registration contract failed: %w", module.Name(), err)
	}
	return nil
}

// ValidateOperationalDescriptorContract validates the optional compatibility
// rollout surface. Once all production modules expose moduleops.Provider this
// check can become mandatory without changing descriptor semantics.
func ValidateOperationalDescriptorContract(module base.Module) error {
	provider, ok := module.(moduleops.Provider)
	if !ok {
		return nil
	}
	descriptor := moduleops.NormalizeDescriptor(provider.OperationalDescriptor())
	if err := moduleops.ValidateDescriptor(module.Name(), descriptor); err != nil {
		return fmt.Errorf("module %s operational descriptor contract failed: %w", module.Name(), err)
	}
	return nil
}

// ValidateRequiredOperationalDescriptorContract validates both presence and
// contents of the operational descriptor for strict rollout adopters.
func ValidateRequiredOperationalDescriptorContract(module base.Module) error {
	if module == nil {
		return fmt.Errorf("module is nil")
	}
	if _, ok := module.(moduleops.Provider); !ok {
		return fmt.Errorf("module %s must implement moduleops.Provider", module.Name())
	}
	return ValidateOperationalDescriptorContract(module)
}

// ValidateRouteSetRegistration validates that Module.Register publishes the
// expected route-set metadata through base.App.
func ValidateRouteSetRegistration(module base.Module, names ...string) error {
	if module == nil {
		return fmt.Errorf("module is nil")
	}
	app := base.NewApp(base.Config{Name: "contract-test"})
	if err := app.Register(module); err != nil {
		return fmt.Errorf("module %s registration contract failed: %w", module.Name(), err)
	}
	registered := app.RouteSets(module.Name())
	byName := make(map[string]base.RouteSet, len(registered))
	for _, routeSet := range registered {
		byName[routeSet.Name] = routeSet
	}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			return fmt.Errorf("route set name is required")
		}
		routeSet, ok := byName[name]
		if !ok {
			return fmt.Errorf("module %s route set %q not registered", module.Name(), name)
		}
		if routeSet.Routes == nil {
			return fmt.Errorf("module %s route set %q is nil", module.Name(), name)
		}
	}
	return nil
}

// TestResourceContracts verifies metadata contracts shared by all generated
// CRUD resources.
func TestResourceContracts(t testing.TB, resources []basemetadata.ResourceDefinition) {
	t.Helper()
	if err := ValidateResourceContracts(resources); err != nil {
		t.Fatalf("resource contract failed: %v", err)
	}
}

// ValidateResourceContracts verifies metadata contracts shared by all
// generated CRUD resources.
func ValidateResourceContracts(resources []basemetadata.ResourceDefinition) error {
	if len(resources) == 0 {
		return fmt.Errorf("module must expose at least one resource definition")
	}
	seenNames := map[string]struct{}{}
	seenTables := map[string]struct{}{}
	for _, resource := range resources {
		if _, exists := seenNames[resource.Name]; exists {
			return fmt.Errorf("duplicate resource name %q", resource.Name)
		}
		seenNames[resource.Name] = struct{}{}
		if _, exists := seenTables[resource.TableName]; exists {
			return fmt.Errorf("duplicate resource table %q", resource.TableName)
		}
		seenTables[resource.TableName] = struct{}{}
		if err := basemetadata.ValidateResourceDefinition(resource); err != nil {
			return fmt.Errorf("resource %s definition contract failed: %w", resource.Name, err)
		}
		if err := basemetadata.ValidateTenantIsolation(resource); err != nil {
			return fmt.Errorf("resource %s tenant contract failed: %w", resource.Name, err)
		}
		if err := validateTenantFieldProtected(resource); err != nil {
			return err
		}
	}
	return nil
}

// TestTenantContract verifies tenant isolation metadata for resources.
func TestTenantContract(t testing.TB, resources []basemetadata.ResourceDefinition) {
	t.Helper()
	for _, resource := range resources {
		if err := basemetadata.ValidateTenantIsolation(resource); err != nil {
			t.Fatalf("resource %s tenant contract failed: %v", resource.Name, err)
		}
		if err := validateTenantFieldProtected(resource); err != nil {
			t.Fatalf("resource %s tenant field contract failed: %v", resource.Name, err)
		}
	}
}

// TestHTTPContract verifies that a module exposes a base-compatible HTTP
// handler.
//
// The contract intentionally stays small because route sets differ by module.
// It still verifies the common base liveness route so modules cannot bypass the
// shared router bootstrap entirely.
func TestHTTPContract(t testing.TB, router http.Handler) {
	t.Helper()
	if router == nil {
		t.Fatalf("HTTP router is nil")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want %d", rec.Code, http.StatusOK)
	}
}

// TestRouteMetadataContract verifies typed httpx.RouteDef basemetadata.
//
// Modules with custom HTTP route metadata should call this instead of copying
// method/path/doc validation locally.
func TestRouteMetadataContract[Deps any](t testing.TB, routes []httpx.RouteDef[Deps]) {
	t.Helper()
	if err := httpx.ValidateRoutes(routes); err != nil {
		t.Fatalf("route metadata contract failed: %v", err)
	}
}

// TestPermissionCatalogContract verifies a module-owned permission enum
// catalog.
func TestPermissionCatalogContract(t testing.TB, moduleName string, catalog []httpx.PermissionDefinition) {
	t.Helper()
	if err := validatePermissionDefinitions(moduleName, catalog); err != nil {
		t.Fatalf("permission catalog contract failed: %v", err)
	}
}

// TestRoutePermissionContract verifies that route permission metadata only
// references enum values declared by the module permission catalog.
func TestRoutePermissionContract[Deps any](t testing.TB, routes []httpx.RouteDef[Deps], catalog []httpx.PermissionDefinition) {
	t.Helper()
	if err := validatePermissionDefinitions(moduleNameFromCatalog(catalog), catalog); err != nil {
		t.Fatalf("permission catalog contract failed: %v", err)
	}
	if err := httpx.ValidateRoutePermissions(routes, catalog); err != nil {
		t.Fatalf("route permission contract failed: %v", err)
	}
}

// permissionCodePattern requires the canonical <namespace>.<resource>.<action>
// permission code shape.
var permissionCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)

// validatePermissionDefinitions verifies that a module permission catalog is
// complete, unique, and uses only the standard action enum. It is a local port
// of the permissions owner contract so basecontract does not import the
// dual-homed permissions package.
func validatePermissionDefinitions(namespace string, defs []httpx.PermissionDefinition) error {
	namespace = normalizePermissionSegment(namespace)
	if namespace == "" {
		return fmt.Errorf("permission namespace is required")
	}
	seen := map[httpx.Permission]struct{}{}
	for i, def := range defs {
		code := httpx.Permission(strings.TrimSpace(string(def.Code)))
		if code == "" {
			return fmt.Errorf("permission %d code is required", i)
		}
		if _, exists := seen[code]; exists {
			return fmt.Errorf("duplicate permission code %q", code)
		}
		seen[code] = struct{}{}
		if !permissionCodePattern.MatchString(string(code)) {
			return fmt.Errorf("permission %q must follow <namespace>.<resource>.<action>", code)
		}
		if normalizePermissionSegment(def.Namespace) != namespace {
			return fmt.Errorf("permission %q namespace %q does not match %q", code, def.Namespace, namespace)
		}
		if normalizePermissionSegment(def.Resource) == "" {
			return fmt.Errorf("permission %q resource is required", code)
		}
		action := httpx.PermissionAction(normalizePermissionSegment(string(def.Action)))
		if !isStandardPermissionAction(action) {
			return fmt.Errorf("permission %q action %q is not a standard action enum", code, def.Action)
		}
		wantSuffix := "." + string(action)
		if !strings.HasSuffix(string(code), wantSuffix) {
			return fmt.Errorf("permission %q must end with action %q", code, action)
		}
		if !strings.HasPrefix(string(code), namespace+".") {
			return fmt.Errorf("permission %q must start with namespace prefix %q", code, namespace+".")
		}
		if strings.TrimSpace(def.Description) == "" {
			return fmt.Errorf("permission %q description is required", code)
		}
	}
	return nil
}

// isStandardPermissionAction reports whether action belongs to the base
// permission action enum.
func isStandardPermissionAction(action httpx.PermissionAction) bool {
	switch action {
	case httpx.ActionRead, httpx.ActionWrite, httpx.ActionDelete,
		"create", "update", "patch", "execute", "approve", "accept", "export",
		"admin", "publish", "manage", "query", "refresh", "claim", "complete",
		"apply", "edit", "preview", "install", "review", "purge", "audit",
		"restore", "place", "verify", "generate", "view", "run", "paper",
		"stop", "debug", "propose", "kill_switch", "activate", "admin_upload",
		"archive", "assign", "block", "browse", "cancel", "capture", "authorize",
		"start", "confirm", "refund", "consume", "commit", "configure",
		"create_draft", "deactivate", "draft", "extend", "finalise", "finalize",
		"onboard", "resolve", "register", "release", "retire", "revoke",
		"reverse", "redeem", "submit", "search", "schedule", "update_draft",
		"validate", "upload", "upload_for_employee", "waive", "withdraw":
		return true
	default:
		return false
	}
}

// normalizePermissionSegment normalizes a permission namespace, resource, or
// action segment.
func normalizePermissionSegment(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	return strings.ReplaceAll(value, "-", "_")
}

// TestErrorCodeCatalogContract verifies standard namespaced error-code enum
// definitions.
func TestErrorCodeCatalogContract(t testing.TB, catalog []baseerrors.CodeDefinition) {
	t.Helper()
	if err := baseerrors.ValidateCodeDefinitions(catalog); err != nil {
		t.Fatalf("error-code catalog contract failed: %v", err)
	}
}

// TestSwaggerRouteMetadataContract verifies Swagger-only route configs.
//
// Use this for modules that expose custom SwaggerRoutes without typed
// httpx.RouteDef basemetadata.
func TestSwaggerRouteMetadataContract(t testing.TB, routes []swaggerparams.RouteConfig) {
	t.Helper()
	if err := httpx.ValidateSwaggerRouteConfigs(routes); err != nil {
		t.Fatalf("swagger route metadata contract failed: %v", err)
	}
}

// TestRepositoryContract runs generated repository spec validators.
func TestRepositoryContract(t testing.TB, validators ...RepositorySpecValidator) {
	t.Helper()
	if len(validators) == 0 {
		t.Fatalf("at least one repository spec validator is required")
	}
	for i, validator := range validators {
		if validator == nil {
			t.Fatalf("repository spec validator %d is nil", i)
		}
		if err := validator(); err != nil {
			t.Fatalf("repository spec validator %d failed: %v", i, err)
		}
	}
}

// TestSwaggerContract verifies one generated Swagger/OpenAPI artifact.
func TestSwaggerContract(t testing.TB, artifactPath string, artifact any) {
	t.Helper()
	data, err := swaggerArtifactBytes(artifact)
	if err != nil {
		t.Fatalf("read swagger artifact %s: %v", artifactPath, err)
	}
	for _, violation := range swaggercontract.ValidateArtifact(artifactPath, data) {
		t.Fatalf("swagger artifact %s contract failed: %s", artifactPath, violation.Message)
	}
}

func validateTenantFieldProtected(resource basemetadata.ResourceDefinition) error {
	return validateScopeFieldProtected(resource)
}

// validateScopeFieldProtected verifies that the owning-scope column is
// persistence metadata only. The enforced column defaults to tenant_id and
// follows the resource scope definition; canonical tenant typing is enforced
// by the enterprise tenant contract.
func validateScopeFieldProtected(resource basemetadata.ResourceDefinition) error {
	column := "tenant_id"
	jsonName := "tenant_id"
	fieldName := "tenant_id"
	if resource.Tenant != nil && strings.TrimSpace(resource.Tenant.Column) != "" {
		column = strings.TrimSpace(resource.Tenant.Column)
		jsonName = column
	}
	if resource.Tenant != nil && strings.TrimSpace(resource.Tenant.FieldName) != "" {
		fieldName = strings.TrimSpace(resource.Tenant.FieldName)
	}
	for _, field := range resource.Fields {
		if field.DBColumn != column && field.JSONName != jsonName && field.Name != fieldName {
			continue
		}
		if field.Requestable || field.Creatable || field.Updatable || field.Patchable {
			return fmt.Errorf("resource %s scope field %s must not be requestable, creatable, updatable, or patchable", resource.Name, field.JSONName)
		}
	}
	return nil
}

func swaggerArtifactBytes(artifact any) ([]byte, error) {
	switch value := artifact.(type) {
	case []byte:
		return value, nil
	case string:
		return []byte(value), nil
	case io.Reader:
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, value); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	default:
		return nil, fmt.Errorf("unsupported swagger artifact type %T", artifact)
	}
}

func moduleNameFromCatalog(catalog []httpx.PermissionDefinition) string {
	for _, def := range catalog {
		if strings.TrimSpace(def.Namespace) != "" {
			return def.Namespace
		}
	}
	return ""
}

func splitGeneratedModuleContractArgs(args ...any) ([]StandardModuleOption, []RepositorySpecValidator) {
	opts := make([]StandardModuleOption, 0, len(args))
	validators := make([]RepositorySpecValidator, 0, len(args))
	for i, arg := range args {
		switch value := arg.(type) {
		case nil:
			continue
		case StandardModuleOption:
			opts = append(opts, value)
		case RepositorySpecValidator:
			validators = append(validators, value)
		case func() error:
			validators = append(validators, RepositorySpecValidator(value))
		default:
			panic(fmt.Sprintf("unsupported generated module contract argument %d of type %T", i, arg))
		}
	}
	return opts, validators
}
