// Package base defines the public module contract for backend services that
// compose the base framework.
//
// Business modules should expose a single Module implementation and keep
// framework plumbing inside modules/base. The root package is intentionally
// small: specialized behavior still lives in subpackages such as metadata,
// repository, usecase, httpx, and migration.
package base

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/buildercapability"
	baseenv "github.com/irovee/starter-base/env"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/swaggerparams"
	baseusecase "github.com/irovee/starter-base/usecase"
)

// Config carries process-level base application configuration.
//
// The type is intentionally minimal until common bootstrap is fully moved into
// base. Modules must not use it as a dumping ground for product-specific
// settings; product settings belong in module config.
type Config struct {
	Name string
	HTTP httpx.ServerConfig
}

// HealthCheck aliases the base HTTP readiness contract on the root base
// package so module registration can stay declarative without importing httpx
// directly.
type HealthCheck = httpx.HealthCheck

// RouteRuntimeConfig aliases the base HTTP router configuration contract on the
// root base package.
//
// Module.Register should use this type when declaring zero-dependency custom
// route runtime behavior for the base fallback handler.
type RouteRuntimeConfig = httpx.RouterConfig

// App is the base-owned registration surface for backend modules.
//
// App records module metadata and will become the owner of common bootstrap,
// route registration, observability, and validation wiring as modules migrate
// away from custom bootstrap packages.
type App struct {
	config          Config
	modules         []Module
	server          *http.Server
	shutdownTimeout time.Duration
	registering     string
	hooks           map[string][]HookBinding
	routeSets       map[string][]RouteSet
	httpHandlers    map[string][]HTTPHandlerBinding
	background      []httpx.BackgroundService
	scheduled       []httpx.BackgroundService
	capabilities    *buildercapability.Registry
	operations      map[string]moduleops.Descriptor
	backgroundWork  map[string]*backgroundWorkPlan
	workFinalized   bool
	cleanup         []func()
	closeOnce       sync.Once
}

type backgroundWorkPlan struct {
	outboxConfigured bool
	config           moduleops.WorkerConfig
	store            moduleops.BackgroundStore
	flowHealth       moduleops.FlowHealthReporter
	bindings         []moduleops.ScheduleScopeBinding
	registrations    []moduleops.JobRegistration
}

// HookBinding records one module-specific business hook registered with the
// base application.
//
// The concrete hook type remains module-owned. Base owns only the registration
// surface so hook discovery and future runtime assembly do not require custom
// bootstrap side channels.
type HookBinding struct {
	Module string
	Name   string
	Hook   any
}

// NamedHook records one declarative hook contribution before module ownership
// is attached during registration.
type NamedHook struct {
	Name string
	Hook any
}

// RouteSet records one module-owned custom route metadata contribution.
//
// RouteSet keeps custom endpoints visible at the base application boundary
// without forcing App to understand each module's route generic type yet.
type RouteSet struct {
	Module string
	Name   string
	Config *RouteRuntimeConfig
	Routes any
}

// HTTPHandlerBinding records one zero-dependency HTTP handler contribution
// published through Module.Register.
type HTTPHandlerBinding struct {
	Module  string
	Name    string
	Handler http.Handler
}

// Module is the hard backend module contract.
//
// Architecture contract:
//   - Modules expose one registration entry point.
//   - Standard CRUD resources are declared through basemetadata.ResourceDefinition.
//   - Common repository, usecase, handler, query, response, tenant, and
//     validation plumbing belongs in modules/base.
//   - Custom module code is limited to business hooks, custom actions, config,
//     module registration, and migrations.
type Module interface {
	Name() string
	Resources() []basemetadata.ResourceDefinition
	Register(app *App) error
	Migrations() fs.FS
}

// RegisteredCRUDHookNames maps declarative hook binding names onto the base
// CRUD lifecycle.
type RegisteredCRUDHookNames struct {
	BeforeCreate string
	BeforeUpdate string
	BeforePatch  string
	BusinessRule string
	AfterCreate  string
	AfterUpdate  string
	AfterPatch   string
}

type CRUDHookPhase string

const (
	CRUDBeforeCreate CRUDHookPhase = "before_create"
	CRUDBeforeUpdate CRUDHookPhase = "before_update"
	CRUDBeforePatch  CRUDHookPhase = "before_patch"
	CRUDBusinessRule CRUDHookPhase = "business_rule"
	CRUDAfterCreate  CRUDHookPhase = "after_create"
	CRUDAfterUpdate  CRUDHookPhase = "after_update"
	CRUDAfterPatch   CRUDHookPhase = "after_patch"
)

// NewApp creates a base application registration surface.
func NewApp(cfg Config) *App {
	return &App{
		config:         cfg,
		capabilities:   buildercapability.NewRegistry(),
		operations:     map[string]moduleops.Descriptor{},
		backgroundWork: map[string]*backgroundWorkPlan{},
	}
}

// ConfigureBackgroundWork establishes the sole scheduled-work runtime for a
// logical module database. Job handlers may be registered before or after it.
func (a *App) ConfigureBackgroundWork(module string, config moduleops.WorkerConfig, store moduleops.BackgroundStore, bindings ...moduleops.ScheduleScopeBinding) error {
	if a == nil || strings.TrimSpace(module) == "" || store == nil {
		return fmt.Errorf("base app, background-work module, and store are required")
	}
	module = strings.TrimSpace(module)
	if a.workFinalized {
		return fmt.Errorf("background work is already finalized")
	}
	if a.backgroundWork == nil {
		a.backgroundWork = map[string]*backgroundWorkPlan{}
	}
	if existing := a.backgroundWork[module]; existing != nil && existing.store != nil {
		return fmt.Errorf("module %s background work is already configured", module)
	}
	plan := a.backgroundWork[module]
	if plan == nil {
		plan = &backgroundWorkPlan{}
		a.backgroundWork[module] = plan
	}
	config.Module = module
	plan.config, plan.store = config, store
	plan.bindings = append([]moduleops.ScheduleScopeBinding(nil), bindings...)
	return nil
}

// UseScheduledJobs contributes handlers to the module database's one worker.
func (a *App) UseScheduledJobs(module string, registrations ...moduleops.JobRegistration) error {
	if a == nil || strings.TrimSpace(module) == "" {
		return fmt.Errorf("base app and background-work module are required")
	}
	module = strings.TrimSpace(module)
	if a.workFinalized {
		return fmt.Errorf("background work is already finalized")
	}
	if a.backgroundWork == nil {
		a.backgroundWork = map[string]*backgroundWorkPlan{}
	}
	plan := a.backgroundWork[module]
	if plan == nil {
		plan = &backgroundWorkPlan{}
		a.backgroundWork[module] = plan
	}
	plan.registrations = append(plan.registrations, registrations...)
	return nil
}

// UseFlowHealthReporter attaches an owning module's bounded, data-minimized
// flow-health projection to that module's readiness response.
func (a *App) UseFlowHealthReporter(module string, reporter moduleops.FlowHealthReporter) error {
	if a == nil || strings.TrimSpace(module) == "" || reporter == nil {
		return fmt.Errorf("base app, flow-health module, and reporter are required")
	}
	module = strings.TrimSpace(module)
	if a.workFinalized {
		return fmt.Errorf("background work is already finalized")
	}
	if a.backgroundWork == nil {
		a.backgroundWork = map[string]*backgroundWorkPlan{}
	}
	plan := a.backgroundWork[module]
	if plan == nil {
		plan = &backgroundWorkPlan{}
		a.backgroundWork[module] = plan
	}
	if plan.flowHealth != nil {
		return fmt.Errorf("module %s flow-health reporter is already configured", module)
	}
	plan.flowHealth = reporter
	return nil
}

func (a *App) finalizeBackgroundWork() error {
	if mode, err := baseenv.LoadRuntimeMode(); err != nil {
		return err
	} else if mode.RunsBackground() {
		if err := a.ValidateCombinedRuntime(); err != nil {
			return err
		}
	}
	if a.workFinalized {
		return nil
	}
	modules := make([]string, 0, len(a.backgroundWork))
	for module := range a.backgroundWork {
		modules = append(modules, module)
	}
	sort.Strings(modules)
	for _, module := range modules {
		plan := a.backgroundWork[module]
		registered := map[string]bool{}
		for _, registration := range plan.registrations {
			registered[registration.Definition.Key] = true
		}
		for _, definition := range a.operations[module].Jobs {
			if !definition.Executable() && !registered[definition.Key] {
				plan.registrations = append(plan.registrations, moduleops.JobRegistration{Definition: definition})
			}
		}
		if len(plan.registrations) == 0 {
			continue
		}
		if plan.store == nil {
			return fmt.Errorf("module %s registered scheduled jobs without a background-work store", module)
		}
		runtime, err := moduleops.NewRuntime(plan.config, plan.store, plan.bindings, plan.registrations...)
		if err != nil {
			return fmt.Errorf("module %s background work: %w", module, err)
		}
		a.scheduled = append(a.scheduled, runtime)
	}
	a.workFinalized = true
	return nil
}

// BackgroundServices finalizes all scheduled registrations and returns the
// complete background-service set for the module database. The returned slice
// is a copy so deployment composition cannot mutate App ownership state.
func (a *App) BackgroundServices() ([]httpx.BackgroundService, error) {
	if a == nil {
		return nil, fmt.Errorf("base app is nil")
	}
	if err := a.finalizeBackgroundWork(); err != nil {
		return nil, err
	}
	services := append([]httpx.BackgroundService(nil), a.background...)
	return append(services, a.scheduled...), nil
}

// ScheduledBackgroundServices returns only database-claiming scheduler
// runtimes. Queue consumers and other continuously running services are not
// included, allowing aggregate worker packs to own database claims without
// duplicating event consumers from API deployments.
func (a *App) ScheduledBackgroundServices() ([]httpx.BackgroundService, error) {
	if a == nil {
		return nil, fmt.Errorf("base app is nil")
	}
	if err := a.finalizeBackgroundWork(); err != nil {
		return nil, err
	}
	return append([]httpx.BackgroundService(nil), a.scheduled...), nil
}

// Config returns the application configuration supplied to NewApp.
func (a *App) Config() Config {
	if a == nil {
		return Config{}
	}
	return a.config
}

// Register validates and registers a module with the base application.
func (a *App) Register(module Module) error {
	if a == nil {
		return fmt.Errorf("base app is nil")
	}
	if module == nil {
		return fmt.Errorf("module is nil")
	}
	name := strings.TrimSpace(module.Name())
	if name == "" {
		return fmt.Errorf("module name is required")
	}
	for _, existing := range a.modules {
		if existing.Name() == name {
			return fmt.Errorf("module %s already registered", name)
		}
	}
	seenResourceNames := map[string]string{}
	seenResourceTables := map[string]string{}
	for _, existing := range a.modules {
		existingName := existing.Name()
		for _, resource := range existing.Resources() {
			if resource.Name != "" {
				seenResourceNames[resource.Name] = existingName
			}
			if resource.TableName != "" {
				seenResourceTables[resource.TableName] = existingName
			}
		}
	}
	for _, resource := range module.Resources() {
		if err := basemetadata.ValidateResourceDefinition(resource); err != nil {
			return fmt.Errorf("module %s resource %s invalid: %w", name, resource.Name, err)
		}
		if err := basemetadata.ValidateTenantIsolation(resource); err != nil {
			return fmt.Errorf("module %s resource %s tenant contract invalid: %w", name, resource.Name, err)
		}
		if existingModule, exists := seenResourceNames[resource.Name]; exists {
			return fmt.Errorf("module %s resource %s conflicts with module %s resource name", name, resource.Name, existingModule)
		}
		if existingModule, exists := seenResourceTables[resource.TableName]; exists {
			return fmt.Errorf("module %s resource %s table %s conflicts with module %s", name, resource.Name, resource.TableName, existingModule)
		}
	}
	if module.Migrations() == nil {
		return fmt.Errorf("module %s migrations fs is required", name)
	}
	var operationalDescriptor *moduleops.Descriptor
	if provider, ok := module.(moduleops.Provider); ok {
		descriptor := moduleops.NormalizeDescriptor(provider.OperationalDescriptor())
		if err := moduleops.ValidateDescriptor(name, descriptor); err != nil {
			return fmt.Errorf("module %s operational descriptor invalid: %w", name, err)
		}
		operationalDescriptor = &descriptor
	}
	if a.registering != "" {
		return fmt.Errorf("module %s registration already in progress", a.registering)
	}
	a.registering = name
	defer func() {
		a.registering = ""
	}()
	if err := module.Register(a); err != nil {
		return fmt.Errorf("register module %s: %w", name, err)
	}
	if provider, ok := module.(buildercapability.Provider); ok {
		if a.capabilities == nil {
			a.capabilities = buildercapability.NewRegistry()
		}
		for _, capability := range provider.BuilderCapabilities() {
			if err := a.capabilities.Register(capability); err != nil {
				return fmt.Errorf("register module %s builder capability: %w", name, err)
			}
		}
	}
	if operationalDescriptor != nil {
		if a.operations == nil {
			a.operations = map[string]moduleops.Descriptor{}
		}
		a.operations[name] = *operationalDescriptor
	}
	a.modules = append(a.modules, module)
	return nil
}

// RegisterHookBinding records a module-owned business hook under the current
// module registration.
//
// Architecture contract:
//   - Module.Register should contribute custom hooks through this base-owned
//     registry rather than hiding them in custom bootstrap wiring.
//   - The concrete hook implementation stays module-owned.
func (a *App) RegisterHookBinding(name string, hook any) error {
	if a == nil {
		return fmt.Errorf("base app is nil")
	}
	moduleName, err := a.currentRegistrationModule()
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("hook binding name is required")
	}
	if hook == nil {
		return fmt.Errorf("hook binding %s for module %s is nil", name, moduleName)
	}
	if a.hooks == nil {
		a.hooks = map[string][]HookBinding{}
	}
	for _, existing := range a.hooks[moduleName] {
		if existing.Name == name {
			return fmt.Errorf("hook binding %s already registered for module %s", name, moduleName)
		}
	}
	a.hooks[moduleName] = append(a.hooks[moduleName], HookBinding{
		Module: moduleName,
		Name:   name,
		Hook:   hook,
	})
	return nil
}

// RegisterHookBindings records several module-owned business hooks under the
// current module registration.
//
// Architecture contract:
//   - Module.Register should use this helper when it is only faning out
//     several RegisterHookBinding(...) calls with immediate error handling.
//   - This keeps repeated hook-registration boilerplate base-owned while the
//     concrete hook implementations remain module-owned.
func (a *App) RegisterHookBindings(bindings ...NamedHook) error {
	for _, binding := range bindings {
		if err := a.RegisterHookBinding(binding.Name, binding.Hook); err != nil {
			return err
		}
	}
	return nil
}

// StandardCRUDHookNames returns the canonical registered hook-binding names for
// one resource. When phases are provided, only those fields are populated.
func StandardCRUDHookNames(resource string, phases ...CRUDHookPhase) RegisteredCRUDHookNames {
	resource = strings.TrimSpace(resource)
	if resource == "" {
		return RegisteredCRUDHookNames{}
	}
	if len(phases) == 0 {
		phases = []CRUDHookPhase{
			CRUDBeforeCreate,
			CRUDBeforeUpdate,
			CRUDBeforePatch,
			CRUDBusinessRule,
			CRUDAfterCreate,
			CRUDAfterUpdate,
			CRUDAfterPatch,
		}
	}
	var names RegisteredCRUDHookNames
	for _, phase := range phases {
		switch phase {
		case CRUDBeforeCreate:
			names.BeforeCreate = resource + ".before_create"
		case CRUDBeforeUpdate:
			names.BeforeUpdate = resource + ".before_update"
		case CRUDBeforePatch:
			names.BeforePatch = resource + ".before_patch"
		case CRUDBusinessRule:
			names.BusinessRule = resource + ".business_rule"
		case CRUDAfterCreate:
			names.AfterCreate = resource + ".after_create"
		case CRUDAfterUpdate:
			names.AfterUpdate = resource + ".after_update"
		case CRUDAfterPatch:
			names.AfterPatch = resource + ".after_patch"
		}
	}
	return names
}

// RegisterStandardCRUDHookBindings records one hook object under the canonical
// CRUD hook names for a resource. When phases are provided, only those phases
// are registered.
func (a *App) RegisterStandardCRUDHookBindings(resource string, hook any, phases ...CRUDHookPhase) error {
	names := StandardCRUDHookNames(resource, phases...)
	var bindings []NamedHook
	if names.BeforeCreate != "" {
		bindings = append(bindings, NamedHook{Name: names.BeforeCreate, Hook: hook})
	}
	if names.BeforeUpdate != "" {
		bindings = append(bindings, NamedHook{Name: names.BeforeUpdate, Hook: hook})
	}
	if names.BeforePatch != "" {
		bindings = append(bindings, NamedHook{Name: names.BeforePatch, Hook: hook})
	}
	if names.BusinessRule != "" {
		bindings = append(bindings, NamedHook{Name: names.BusinessRule, Hook: hook})
	}
	if names.AfterCreate != "" {
		bindings = append(bindings, NamedHook{Name: names.AfterCreate, Hook: hook})
	}
	if names.AfterUpdate != "" {
		bindings = append(bindings, NamedHook{Name: names.AfterUpdate, Hook: hook})
	}
	if names.AfterPatch != "" {
		bindings = append(bindings, NamedHook{Name: names.AfterPatch, Hook: hook})
	}
	if len(bindings) == 0 {
		return fmt.Errorf("standard CRUD hook bindings require a resource name and at least one phase")
	}
	return a.RegisterHookBindings(bindings...)
}

// RegisterRouteSet records one module-owned route metadata contribution under
// the current module registration.
//
// Architecture contract:
//   - Module.Register should contribute custom route metadata through this
//     registry instead of wiring route side channels outside base.
//   - The actual runtime router may still be constructed in module bootstrap
//     until App owns full dependency assembly.
func (a *App) RegisterRouteSet(name string, routes any) error {
	return a.registerRouteSet(name, nil, routes)
}

// RegisterRouteMetadata records the standard module route metadata publications
// owned by base.
//
// Architecture contract:
//   - Modules should publish normal runtime route metadata and Swagger-only
//     route metadata through this helper instead of repeating the
//     RegisterRouteSet("route-metadata", ...) /
//     RegisterRouteSet("swagger-route-metadata", ...) shape in every module.
//   - Pass nil for either argument when the module does not expose that
//     metadata surface.
func (a *App) RegisterRouteMetadata(routeMetadata any, swaggerRouteMetadata any) error {
	if routeMetadata == nil && swaggerRouteMetadata == nil {
		return fmt.Errorf("route metadata or swagger route metadata is required")
	}
	if routeMetadata != nil {
		if err := a.RegisterRouteSet("route-metadata", routeMetadata); err != nil {
			return err
		}
	}
	if swaggerRouteMetadata != nil {
		if err := a.RegisterRouteSet("swagger-route-metadata", swaggerRouteMetadata); err != nil {
			return err
		}
	}
	return nil
}

// RegisterStandardRouteMetadata records the canonical typed runtime route
// metadata publication for modules that do not expose Swagger route basemetadata.
func (a *App) RegisterStandardRouteMetadata(routeMetadata any) error {
	return a.RegisterRouteMetadata(routeMetadata, nil)
}

// RegisterStandardPublishedRouteMetadata records the canonical typed runtime
// route metadata publication for modules, optionally including Swagger route
// metadata under the standard "docs" output directory.
func (a *App) RegisterStandardPublishedRouteMetadata(routeMetadata any, swaggerRouteMetadata ...func(string) []swaggerparams.RouteConfig) error {
	switch len(swaggerRouteMetadata) {
	case 0:
		return a.RegisterStandardRouteMetadata(routeMetadata)
	case 1:
		return a.RegisterStandardRouteMetadataWithDocsSwagger(routeMetadata, swaggerRouteMetadata[0])
	default:
		return fmt.Errorf("standard published route metadata accepts at most one swagger route metadata factory")
	}
}

// RegisterStandardRouteMetadataWithSwagger records the canonical typed runtime
// plus Swagger-only route metadata publication for modules that expose both
// surfaces.
func (a *App) RegisterStandardRouteMetadataWithSwagger(routeMetadata any, swaggerRouteMetadata any) error {
	return a.RegisterRouteMetadata(routeMetadata, swaggerRouteMetadata)
}

// RegisterStandardRouteMetadataWithDocsSwagger records the canonical typed
// runtime plus Swagger-only route metadata publication for modules whose
// Swagger artifacts live under the standard "docs" output directory.
func (a *App) RegisterStandardRouteMetadataWithDocsSwagger(routeMetadata any, swaggerRouteMetadata func(string) []swaggerparams.RouteConfig) error {
	if swaggerRouteMetadata == nil {
		return fmt.Errorf("swagger route metadata factory is required")
	}
	return a.RegisterStandardRouteMetadataWithSwagger(routeMetadata, swaggerRouteMetadata("docs"))
}

// RegisterSwaggerRouteMetadata records the canonical Swagger-only route
// metadata publication for modules whose runtime routes are published through a
// separate zero-dependency RouteRuntime registration.
func (a *App) RegisterSwaggerRouteMetadata(swaggerRouteMetadata any) error {
	return a.RegisterRouteMetadata(nil, swaggerRouteMetadata)
}

// RegisterRouteRuntime records one module-owned route metadata contribution
// plus its base router configuration under the current module registration.
//
// This is the declarative registration surface for zero-dependency custom
// routes that the base fallback handler can assemble directly.
func (a *App) RegisterRouteRuntime(name string, cfg RouteRuntimeConfig, routes any) error {
	return a.registerRouteSet(name, &cfg, routes)
}

// RegisterStandardRouteRuntime records the canonical zero-dependency route
// runtime publication shape for modules that expose typed runtime routes
// directly from Module.Register.
//
// Architecture contract:
//   - Use this helper when the module needs the standard base-owned router
//     configuration: security enabled, access logs enabled, health enabled,
//     and exactly one readiness binding.
//   - This keeps zero-dependency Module.Register bodies declarative and
//     prevents repeated inline RouteRuntimeConfig literals across modules.
func (a *App) RegisterStandardRouteRuntime(name string, readinessName string, readiness HealthCheck, routes any) error {
	readinessName = strings.TrimSpace(readinessName)
	if readinessName == "" {
		return fmt.Errorf("standard route runtime readiness name is required")
	}
	if readiness == nil {
		return fmt.Errorf("standard route runtime readiness check %s is nil", readinessName)
	}
	return a.RegisterRouteRuntime(name, RouteRuntimeConfig{
		EnableSecurity: true,
		AccessLogs:     true,
		Health:         true,
		Readiness: map[string]HealthCheck{
			readinessName: readiness,
		},
	}, routes)
}

// RegisterStandardRouteRuntimeWithDefaultReadiness records the canonical
// zero-dependency route runtime publication shape for modules that do not have
// a module-specific readiness probe and only need the standard always-ready
// binding owned by base.
func (a *App) RegisterStandardRouteRuntimeWithDefaultReadiness(name string, routes any) error {
	moduleName, err := a.currentRegistrationModule()
	if err != nil {
		return err
	}
	return a.RegisterStandardRouteRuntime(name, moduleName, func(context.Context) error { return nil }, routes)
}

// RegisterStandardPublishedRouteRuntimeWithDefaultReadiness records the
// canonical zero-dependency route runtime publication shape for modules that
// do not need a custom runtime name or module-specific readiness probe.
//
// It uses the current module name as the route-runtime registration name.
func (a *App) RegisterStandardPublishedRouteRuntimeWithDefaultReadiness(routes any) error {
	moduleName, err := a.currentRegistrationModule()
	if err != nil {
		return err
	}
	return a.RegisterStandardRouteRuntimeWithDefaultReadiness(moduleName, routes)
}

// RegisterStandardRouteRuntimeWithSwagger records the canonical
// zero-dependency typed route runtime plus Swagger metadata publication shape.
func (a *App) RegisterStandardRouteRuntimeWithSwagger(name string, readinessName string, readiness HealthCheck, routes any, swaggerRouteMetadata any) error {
	if err := a.RegisterStandardRouteRuntime(name, readinessName, readiness, routes); err != nil {
		return err
	}
	return a.RegisterSwaggerRouteMetadata(swaggerRouteMetadata)
}

// RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness records the
// canonical zero-dependency typed route runtime plus Swagger metadata
// publication shape for modules that only need the standard base-owned
// always-ready binding.
func (a *App) RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(name string, routes any, swaggerRouteMetadata any) error {
	if err := a.RegisterStandardRouteRuntimeWithDefaultReadiness(name, routes); err != nil {
		return err
	}
	return a.RegisterSwaggerRouteMetadata(swaggerRouteMetadata)
}

// RegisterStandardPublishedRouteRuntimeWithSwaggerAndDefaultReadiness records
// the canonical zero-dependency typed route runtime plus Swagger metadata
// publication shape for modules that do not need a custom runtime name.
//
// It uses the current module name as the route-runtime registration name.
func (a *App) RegisterStandardPublishedRouteRuntimeWithSwaggerAndDefaultReadiness(routes any, swaggerRouteMetadata any) error {
	moduleName, err := a.currentRegistrationModule()
	if err != nil {
		return err
	}
	return a.RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(moduleName, routes, swaggerRouteMetadata)
}

// RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness records the
// canonical zero-dependency typed route runtime plus Swagger metadata
// publication shape for modules that only need the standard base-owned
// always-ready binding and publish Swagger artifacts under the standard "docs"
// output directory.
func (a *App) RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(name string, routes any, swaggerRouteMetadata func(string) []swaggerparams.RouteConfig) error {
	if swaggerRouteMetadata == nil {
		return fmt.Errorf("swagger route metadata factory is required")
	}
	return a.RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(name, routes, swaggerRouteMetadata("docs"))
}

// RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness
// records the canonical zero-dependency typed route runtime plus Swagger
// metadata publication shape for modules that only need the standard
// base-owned always-ready binding and the default docs Swagger path.
//
// It uses the current module name as the route-runtime registration name.
func (a *App) RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(routes any, swaggerRouteMetadata func(string) []swaggerparams.RouteConfig) error {
	if swaggerRouteMetadata == nil {
		return fmt.Errorf("swagger route metadata factory is required")
	}
	moduleName, err := a.currentRegistrationModule()
	if err != nil {
		return err
	}
	return a.RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(moduleName, routes, swaggerRouteMetadata)
}

// RegisterHTTPHandler records one zero-dependency module HTTP handler under
// the current module registration.
//
// Architecture contract:
//   - Module.Register may use this when its HTTP surface can be constructed
//     without bootstrap-owned runtime dependencies.
//   - This is the base-owned bridge for simple modules that can already
//     express their router at registration time.
func (a *App) RegisterHTTPHandler(name string, handler http.Handler) error {
	if a == nil {
		return fmt.Errorf("base app is nil")
	}
	moduleName, err := a.currentRegistrationModule()
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("http handler name is required")
	}
	if handler == nil {
		return fmt.Errorf("http handler %s for module %s is nil", name, moduleName)
	}
	if a.hasRuntimeRouteSets() {
		return fmt.Errorf("http handler %s for module %s conflicts with registered route metadata", name, moduleName)
	}
	if len(a.httpHandlers) != 0 {
		return fmt.Errorf("http handler %s for module %s conflicts with existing registered HTTP handler", name, moduleName)
	}
	if a.httpHandlers == nil {
		a.httpHandlers = map[string][]HTTPHandlerBinding{}
	}
	a.httpHandlers[moduleName] = append(a.httpHandlers[moduleName], HTTPHandlerBinding{
		Module:  moduleName,
		Name:    name,
		Handler: handler,
	})
	return nil
}

func (a *App) registerRouteSet(name string, cfg *RouteRuntimeConfig, routes any) error {
	if a == nil {
		return fmt.Errorf("base app is nil")
	}
	moduleName, err := a.currentRegistrationModule()
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("route set name is required")
	}
	if routes == nil {
		return fmt.Errorf("route set %s for module %s is nil", name, moduleName)
	}
	if len(a.httpHandlers) != 0 && routeSetBuildsRegisteredRuntime(routes) {
		return fmt.Errorf("route set %s for module %s conflicts with registered HTTP handler", name, moduleName)
	}
	if a.routeSets == nil {
		a.routeSets = map[string][]RouteSet{}
	}
	if err := a.validateRegisteredRouteSet(moduleName, name, cfg, routes); err != nil {
		return err
	}
	for _, existing := range a.routeSets[moduleName] {
		if existing.Name == name {
			return fmt.Errorf("route set %s already registered for module %s", name, moduleName)
		}
	}
	a.routeSets[moduleName] = append(a.routeSets[moduleName], RouteSet{
		Module: moduleName,
		Name:   name,
		Config: cfg,
		Routes: routes,
	})
	return nil
}

// UseHTTPServer attaches the base-owned HTTP runtime that App.Run starts.
//
// Architecture contract:
//   - Module bootstraps may construct handlers while migration is in progress.
//   - Server lifecycle still belongs to base.App, not module cmd/server
//     packages.
//   - A later base.App bootstrap can call this internally after it owns full
//     dependency wiring.
func (a *App) UseHTTPServer(server *http.Server, shutdownTimeout time.Duration) error {
	if a == nil {
		return fmt.Errorf("base app is nil")
	}
	if server == nil {
		return fmt.Errorf("http server is required")
	}
	a.server = server
	a.shutdownTimeout = shutdownTimeout
	return nil
}

// UseBackgroundService attaches long-running workers to the base-owned module
// lifecycle. Services start only when App.Run starts.
func (a *App) UseBackgroundService(services ...httpx.BackgroundService) error {
	if a == nil {
		return fmt.Errorf("base app is nil")
	}
	for _, service := range services {
		if service == nil || strings.TrimSpace(service.Name()) == "" {
			return fmt.Errorf("background service name is required")
		}
	}
	a.background = append(a.background, services...)
	return nil
}

// UseRegisteredHTTPServer assembles an HTTP server from registered zero-
// dependency route runtime basemetadata.
//
// Architecture contract:
//   - This is the base-owned bridge toward app.Register(...); app.Run() for
//     modules that can describe their route runtime declaratively.
//   - Modules should prefer this over hand-building a server when their custom
//     routes do not require injected runtime dependencies.
func (a *App) UseRegisteredHTTPServer(cfg httpx.ServerConfig) error {
	if a == nil {
		return fmt.Errorf("base app is nil")
	}
	handler := a.registeredHTTPHandler()
	if handler == nil {
		return fmt.Errorf("base app has no registered route runtime handler")
	}
	if err := httpx.ValidateServerConfig(cfg); err != nil {
		return err
	}
	return a.UseHTTPServer(httpx.NewServer(cfg, handler), cfg.ShutdownTimeout)
}

// HTTPHandler returns the base-owned HTTP handler for contract tests and
// lightweight module composition.
//
// If a runtime server has already been attached, HTTPHandler returns that
// server's handler. Otherwise it exposes the minimal base liveness handler so
// registered modules can satisfy the base HTTP contract before their full router
// wiring is moved behind App.
func (a *App) HTTPHandler() http.Handler {
	if a == nil {
		return nil
	}
	if a.server != nil && a.server.Handler != nil {
		return a.server.Handler
	}
	if handler := a.registeredHTTPHandler(); handler != nil {
		return handler
	}
	mux, err := httpx.NewHTTPMux(httpx.RouterConfig{Health: true})
	if err != nil {
		return nil
	}
	return mux
}

// Run starts the configured base application runtime.
//
// Run is the target module composition entry point:
//
//	app := base.NewApp(cfg)
//	app.Register(auth.Module{})
//	app.Register(algotrade.Module{})
//	app.Run()
//
// Until module bootstraps are fully owned by base.App, callers attach the
// already-built HTTP server with UseHTTPServer.
func (a *App) Run() error {
	if a == nil {
		return fmt.Errorf("base app is nil")
	}
	defer a.Close()
	mode, err := baseenv.LoadRuntimeMode()
	if err != nil {
		return err
	}
	name := strings.TrimSpace(a.config.Name)
	if name == "" {
		name = "app"
	}
	var services []httpx.BackgroundService
	if mode.RunsBackground() {
		if err := a.finalizeBackgroundWork(); err != nil {
			return err
		}
		services = append(services, a.background...)
		services = append(services, a.scheduled...)
	}
	if !mode.ServesHTTP() {
		return httpx.RunBackgroundServicesWithSignals(name+"-jobs", services...)
	}
	if a.server == nil && hasUsableServerConfig(a.config.HTTP) {
		if err := a.UseRegisteredHTTPServer(a.config.HTTP); err != nil {
			return err
		}
	}
	if a.server == nil {
		return fmt.Errorf("base app HTTP server is not configured")
	}
	return httpx.RunServerWithSignalsAndBackground(name, a.server, a.shutdownTimeout, services...)
}

// RunRegisteredRuntime starts an HTTP runtime that already carries a
// registered base.App.
//
// Architecture contract:
//   - This is the thinnest lifecycle handoff for module cmd/server packages
//     once bootstrap has already registered the module through a base-owned
//     runtime helper.
//   - Module entrypoints should prefer this helper over passing Module{} back
//     into base at the last step.
func RunRegisteredRuntime[T any](runtime *httpx.Runtime[T]) error {
	if runtime == nil {
		return fmt.Errorf("runtime is nil")
	}
	defer runtime.Close()
	app, ok := runtime.Registration.(*App)
	if !ok || app == nil {
		return fmt.Errorf("runtime is not registered with base app")
	}
	mode, err := baseenv.LoadRuntimeMode()
	if err != nil {
		return err
	}
	if mode.ServesHTTP() && runtime.Server != nil && len(app.Modules()) == 1 {
		handler, err := app.OperationsHTTPHandler(app.Modules()[0].Name(), runtime.Server.Handler, runtime.Background...)
		if err != nil {
			return err
		}
		runtime.Server.Handler = handler
	}
	if err := app.UseHTTPServer(runtime.Server, runtime.ShutdownTimeout); err != nil {
		return err
	}
	if err := app.UseBackgroundService(runtime.Background...); err != nil {
		return err
	}
	return app.Run()
}

// RunHostedRuntime starts a registered runtime that contains multiple logical
// modules. Shared deployment topology does not weaken module ownership: each
// module must already be registered independently on the attached App.
func RunHostedRuntime[T any](runtime *httpx.Runtime[T]) error {
	if runtime == nil {
		return fmt.Errorf("runtime is nil")
	}
	app, ok := runtime.Registration.(*App)
	if !ok || app == nil {
		return fmt.Errorf("runtime is not registered with base app")
	}
	if len(app.Modules()) < 2 {
		return fmt.Errorf("hosted runtime requires at least two registered modules")
	}
	return RunRegisteredRuntime(runtime)
}

// RunModuleRuntime registers one module and starts its HTTP runtime.
//
// This is the migration bridge for module cmd/server packages while full
// dependency construction still lives in module bootstrap packages.
//
// Architecture contract:
//   - Server lifecycle stays in base.App.
//   - Module binaries may bootstrap dependencies, then call this helper.
//   - Module binaries must not duplicate Register, UseHTTPServer, or Run
//     wiring.
func RunModuleRuntime[T any](module Module, runtime *httpx.Runtime[T]) error {
	if runtime == nil {
		return fmt.Errorf("runtime is nil")
	}
	defer runtime.Close()
	app, ok := runtime.Registration.(*App)
	if ok && app != nil {
		return RunRegisteredRuntime(runtime)
	}
	if module == nil {
		return fmt.Errorf("module is nil")
	}
	if !ok || app == nil {
		app = NewApp(Config{Name: module.Name()})
		if err := app.Register(module); err != nil {
			return err
		}
	}
	if err := app.UseHTTPServer(runtime.Server, runtime.ShutdownTimeout); err != nil {
		return err
	}
	if err := app.UseBackgroundService(runtime.Background...); err != nil {
		return err
	}
	return app.Run()
}

// RunBootstrappedModule removes the repeated cmd/server shape
// `runtimeApp, err := bootstrap.NewApp(); ... RunModuleRuntime(module, runtimeApp)`
// for modules that still own dependency wiring in internal/bootstrap.
func RunBootstrappedModule[T any](
	module Module,
	build func() (*httpx.Runtime[T], error),
) error {
	runtime, err := build()
	if err != nil {
		return fmt.Errorf("bootstrap: %w", err)
	}
	return RunModuleRuntime(module, runtime)
}

// NewRegisteredHTTPRuntime registers one module into a base.App, resolves the
// registered zero-dependency HTTP handler if present, optionally falls back to
// a caller-supplied handler, and preserves the registration on the returned
// runtime.
//
// Architecture contract:
//   - This is the base-owned bootstrap bridge for modules that can publish
//     their router through Module.Register.
//   - It keeps NewApp/Register/handler selection/NewRuntimeWithRegistration
//     out of module bootstrap packages.
func NewRegisteredHTTPRuntime[T any](
	module Module,
	cfg T,
	serverConfig httpx.ServerConfig,
	fallbackHandler http.Handler,
) (*httpx.Runtime[T], error) {
	if module == nil {
		return nil, fmt.Errorf("module is nil")
	}
	app := NewApp(Config{Name: module.Name(), HTTP: serverConfig})
	if err := app.Register(module); err != nil {
		return nil, err
	}
	handler := app.registeredHTTPHandler()
	if handler == nil {
		handler = fallbackHandler
	}
	if handler == nil {
		return nil, fmt.Errorf("module %s did not register an HTTP handler", module.Name())
	}
	return httpx.NewRuntimeWithRegistration(cfg, serverConfig, handler, app), nil
}

// NewLoadedRegisteredHTTPRuntime loads module config, registers one module
// into a base.App, resolves the registered zero-dependency HTTP handler if
// present, optionally falls back to a caller-supplied handler, and preserves
// the registration on the returned runtime.
//
// Architecture contract:
//   - Removes the repeated bootstrap shape
//     `cfg, err := config.Load(); ... NewRegisteredHTTPRuntime(...)`.
//   - Keeps zero-dependency module bootstraps declarative at the base-owned
//     runtime handoff boundary.
func NewLoadedRegisteredHTTPRuntime[T any](
	module Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	fallbackHandler http.Handler,
) (*httpx.Runtime[T], error) {
	cfg, err := load()
	if err != nil {
		return nil, err
	}
	return NewRegisteredHTTPRuntime(module, cfg, serverConfig(cfg), fallbackHandler)
}

// RunLoadedRegisteredHTTPModule loads config, registers one zero-dependency
// HTTP module into a base.App, resolves the registered handler or optional
// fallback handler, and runs the resulting runtime through the standard base
// lifecycle.
//
// Architecture contract:
//   - Zero-dependency modules should use this directly from cmd/server instead
//     of keeping an internal/bootstrap passthrough that only forwards into
//     NewLoadedRegisteredHTTPRuntime(...).
//   - This keeps the full "load config -> register module -> select handler ->
//     run lifecycle" path base-owned.
func RunLoadedRegisteredHTTPModule[T any](
	module Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	fallbackHandler http.Handler,
) error {
	runtime, err := NewLoadedRegisteredHTTPRuntime(module, load, serverConfig, fallbackHandler)
	if err != nil {
		return err
	}
	return RunRegisteredRuntime(runtime)
}

// Modules returns the registered modules in registration order.
func (a *App) Modules() []Module {
	if a == nil || len(a.modules) == 0 {
		return nil
	}
	out := make([]Module, len(a.modules))
	copy(out, a.modules)
	return out
}

// OperationalDescriptor returns the validated operational declaration for a
// registered logical module. Modules without a descriptor are supported only
// during the compatibility rollout.
func (a *App) OperationalDescriptor(moduleName string) (moduleops.Descriptor, bool) {
	if a == nil {
		return moduleops.Descriptor{}, false
	}
	descriptor, ok := a.operations[strings.TrimSpace(moduleName)]
	if !ok {
		return moduleops.Descriptor{}, false
	}
	return moduleops.NormalizeDescriptor(descriptor), true
}

// OperationalDescriptors returns all registered operational declarations in
// stable module-name order.
func (a *App) OperationalDescriptors() []moduleops.Descriptor {
	if a == nil || len(a.operations) == 0 {
		return nil
	}
	descriptors := make([]moduleops.Descriptor, 0, len(a.operations))
	for _, descriptor := range a.operations {
		descriptors = append(descriptors, moduleops.NormalizeDescriptor(descriptor))
	}
	sort.Slice(descriptors, func(i, j int) bool {
		return descriptors[i].Module < descriptors[j].Module
	})
	return descriptors
}

// Resources returns all registered module resources in module registration
// order.
func (a *App) Resources() []basemetadata.ResourceDefinition {
	if a == nil {
		return nil
	}
	var out []basemetadata.ResourceDefinition
	for _, module := range a.modules {
		out = append(out, module.Resources()...)
	}
	return out
}

// HookBindings returns registered hook bindings for one module.
func (a *App) HookBindings(moduleName string) []HookBinding {
	if a == nil || len(a.hooks) == 0 {
		return nil
	}
	moduleName = strings.TrimSpace(moduleName)
	if moduleName == "" {
		return nil
	}
	bindings := a.hooks[moduleName]
	if len(bindings) == 0 {
		return nil
	}
	out := make([]HookBinding, len(bindings))
	copy(out, bindings)
	return out
}

// ResolveHook resolves one registered module hook by name and expected type.
//
// Architecture contract:
//   - Registered hooks must be consumable through base.App so future generated
//     CRUD assembly can use the same registration surface.
//   - Modules must not create parallel private hook registries to make custom
//     hooks reachable at runtime.
func ResolveHook[T any](app *App, moduleName string, name string) (T, error) {
	var zero T
	if app == nil {
		return zero, fmt.Errorf("base app is nil")
	}
	moduleName = strings.TrimSpace(moduleName)
	if moduleName == "" {
		return zero, fmt.Errorf("module name is required")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return zero, fmt.Errorf("hook binding name is required")
	}
	for _, binding := range app.HookBindings(moduleName) {
		if binding.Name != name {
			continue
		}
		hook, ok := binding.Hook.(T)
		if !ok {
			return zero, fmt.Errorf("hook binding %s for module %s does not match requested type", name, moduleName)
		}
		return hook, nil
	}
	return zero, fmt.Errorf("hook binding %s for module %s was not registered", name, moduleName)
}

// ApplyRegisteredCRUDHooks resolves registered hook bindings and wires them into
// a DomainCRUDConfig.
//
// Architecture contract:
//   - This is the base-owned bridge from Module.Register hook registration into
//     actual CRUD assembly.
//   - Pre-hooks run before existing callbacks. Post-hooks run after existing
//     callbacks.
func ApplyRegisteredCRUDHooks[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	app *App,
	moduleName string,
	cfg *baseusecase.DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
	names RegisteredCRUDHookNames,
) error {
	if cfg == nil {
		return fmt.Errorf("domain CRUD config is required")
	}
	if names.BeforeCreate != "" {
		hook, err := ResolveHook[baseusecase.BeforeCreateHook[CreateRequest]](app, moduleName, names.BeforeCreate)
		if err != nil {
			return err
		}
		original := cfg.Create
		cfg.Create = func(ctx context.Context, req CreateRequest) (*T, error) {
			if err := hook.BeforeCreate(ctx, req); err != nil {
				return nil, err
			}
			return original(ctx, req)
		}
	}
	if names.BeforeUpdate != "" {
		hook, err := ResolveHook[baseusecase.BeforeUpdateHook[UpdateRequest]](app, moduleName, names.BeforeUpdate)
		if err != nil {
			return err
		}
		original := cfg.Update
		cfg.Update = func(ctx context.Context, entity *T, req UpdateRequest) error {
			if err := hook.BeforeUpdate(ctx, req); err != nil {
				return err
			}
			return original(ctx, entity, req)
		}
	}
	if names.BeforePatch != "" {
		hook, err := ResolveHook[baseusecase.BeforePatchHook[PatchRequest, K]](app, moduleName, names.BeforePatch)
		if err != nil {
			return err
		}
		original := cfg.PrePatchCheck
		cfg.PrePatchCheck = func(ctx context.Context, entity *T, req PatchRequest, fields []K) error {
			if err := hook.BeforePatch(ctx, req, fields); err != nil {
				return err
			}
			if original != nil {
				return original(ctx, entity, req, fields)
			}
			return nil
		}
	}
	if names.BusinessRule != "" {
		hook, err := ResolveHook[baseusecase.BusinessRuleValidator[T]](app, moduleName, names.BusinessRule)
		if err != nil {
			return err
		}
		original := cfg.BusinessRule
		cfg.BusinessRule = func(ctx context.Context, entity *T) error {
			if original != nil {
				if err := original(ctx, entity); err != nil {
					return err
				}
			}
			return hook.ValidateBusinessRule(ctx, entity)
		}
	}
	if names.AfterCreate != "" {
		hook, err := ResolveHook[baseusecase.AfterCreateHook[T]](app, moduleName, names.AfterCreate)
		if err != nil {
			return err
		}
		original := cfg.AfterAdd
		cfg.AfterAdd = func(ctx context.Context, entity *T) error {
			if original != nil {
				if err := original(ctx, entity); err != nil {
					return err
				}
			}
			return hook.AfterCreate(ctx, entity)
		}
	}
	if names.AfterUpdate != "" {
		hook, err := ResolveHook[baseusecase.AfterUpdateHook[T]](app, moduleName, names.AfterUpdate)
		if err != nil {
			return err
		}
		original := cfg.AfterWrite
		cfg.AfterWrite = func(ctx context.Context, entity *T) error {
			if original != nil {
				if err := original(ctx, entity); err != nil {
					return err
				}
			}
			return hook.AfterUpdate(ctx, entity)
		}
	}
	if names.AfterPatch != "" {
		hook, err := ResolveHook[baseusecase.AfterPatchHook[T, K]](app, moduleName, names.AfterPatch)
		if err != nil {
			return err
		}
		original := cfg.AfterPatch
		cfg.AfterPatch = func(ctx context.Context, entity *T, fields []K) error {
			if original != nil {
				if err := original(ctx, entity, fields); err != nil {
					return err
				}
			}
			return hook.AfterPatch(ctx, entity, fields)
		}
	}
	return nil
}

// NewRegisteredDomainCRUDUseCase resolves registered hook bindings, applies
// them to a DomainCRUDConfig, and constructs the base CRUD usecase.
//
// Architecture contract:
//   - Modules that have access to base.App during runtime assembly should use
//     this helper instead of manually resolving hooks and then calling
//     NewDomainCRUDUseCase in separate steps.
//   - This keeps registered module hooks on the same base-owned path as CRUD
//     usecase construction.
func NewRegisteredDomainCRUDUseCase[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	app *App,
	moduleName string,
	cfg baseusecase.DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
	names RegisteredCRUDHookNames,
) (baseusecase.CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	if err := ApplyRegisteredCRUDHooks(app, moduleName, &cfg, names); err != nil {
		return nil, err
	}
	return baseusecase.NewDomainCRUDUseCase(cfg)
}

// NewRegisteredStringIDAuditDomainCRUDUseCase resolves registered hook
// bindings, applies them to a standard string-ID audit CRUD config, and
// constructs the base CRUD usecase.
func NewRegisteredStringIDAuditDomainCRUDUseCase[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	app *App,
	moduleName string,
	cfg baseusecase.DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
	names RegisteredCRUDHookNames,
) (baseusecase.CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	return NewRegisteredDomainCRUDUseCase(app, moduleName, baseusecase.WithStringIDAuditLifecycle(cfg), names)
}

// NewRegisteredMappedStringIDAuditDomainCRUDUseCase resolves registered hook
// bindings, applies them to a mapped CRUD config that uses the standard string
// ID / created_at / updated_at lifecycle, and constructs the base CRUD usecase.
func NewRegisteredMappedStringIDAuditDomainCRUDUseCase[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	app *App,
	moduleName string,
	cfg baseusecase.MappedDomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
	names RegisteredCRUDHookNames,
) (baseusecase.CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	return NewRegisteredStringIDAuditDomainCRUDUseCase(app, moduleName, baseusecase.DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo: cfg.Repo,
		Create: func(_ context.Context, req CreateRequest) (*T, error) {
			return cfg.CreateMapper(req), nil
		},
		Update: func(_ context.Context, entity *T, req UpdateRequest) error {
			cfg.UpdateMapper(entity, req)
			return nil
		},
		Patch: func(_ context.Context, entity *T, req PatchRequest) error {
			cfg.PatchMapper(entity, req)
			return nil
		},
		Response: func(_ context.Context, entity *T) Response {
			return cfg.ToResponse(entity)
		},
		Validate:      cfg.Validate,
		BusinessRule:  cfg.BusinessRule,
		PrePatchCheck: cfg.PrePatchCheck,
		PatchCheck:    cfg.PatchCheck,
		BeforeAdd:     cfg.BeforeAdd,
		BeforeWrite:   cfg.BeforeWrite,
		AfterAdd:      cfg.AfterAdd,
		AfterWrite:    cfg.AfterWrite,
		AfterPatch:    cfg.AfterPatch,
		Policy:        cfg.Policy,
		Public:        cfg.Public,
	}, names)
}

// NewRegisteredPublicMappedStringIDAuditDomainCRUDUseCaseWithHooks resolves
// registered hook bindings, applies them to the standard public mapped string
// ID audit CRUD workflow, and preserves module-owned lifecycle hooks such as
// BeforeAdd and BeforeWrite.
func NewRegisteredPublicMappedStringIDAuditDomainCRUDUseCaseWithHooks[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	app *App,
	moduleName string,
	cfg baseusecase.PublicMappedDomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
	names RegisteredCRUDHookNames,
) (baseusecase.CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	return NewRegisteredStringIDAuditDomainCRUDUseCase(app, moduleName, baseusecase.DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo: cfg.Repo,
		Create: func(_ context.Context, req CreateRequest) (*T, error) {
			return cfg.CreateMapper(req), nil
		},
		Update: func(_ context.Context, entity *T, req UpdateRequest) error {
			cfg.UpdateMapper(entity, req)
			return nil
		},
		Patch: func(_ context.Context, entity *T, req PatchRequest) error {
			cfg.PatchMapper(entity, req)
			return nil
		},
		Response: func(_ context.Context, entity *T) Response {
			return cfg.ToResponse(entity)
		},
		Validate:      cfg.Validate,
		BusinessRule:  cfg.BusinessRule,
		PrePatchCheck: cfg.PrePatchCheck,
		PatchCheck:    cfg.PatchCheck,
		BeforeAdd:     cfg.BeforeAdd,
		BeforeWrite:   cfg.BeforeWrite,
		AfterAdd:      cfg.AfterAdd,
		AfterWrite:    cfg.AfterWrite,
		AfterPatch:    cfg.AfterPatch,
		Public:        true,
	}, names)
}

// RouteSets returns registered custom route metadata sets for one module.
func (a *App) RouteSets(moduleName string) []RouteSet {
	if a == nil || len(a.routeSets) == 0 {
		return nil
	}
	moduleName = strings.TrimSpace(moduleName)
	if moduleName == "" {
		return nil
	}
	sets := a.routeSets[moduleName]
	if len(sets) == 0 {
		return nil
	}
	out := make([]RouteSet, len(sets))
	copy(out, sets)
	return out
}

func (a *App) currentRegistrationModule() (string, error) {
	if a == nil {
		return "", fmt.Errorf("base app is nil")
	}
	moduleName := strings.TrimSpace(a.registering)
	if moduleName == "" {
		return "", fmt.Errorf("module extension registration is only allowed during Module.Register")
	}
	return moduleName, nil
}

func (a *App) registeredHTTPHandler() http.Handler {
	if a == nil {
		return nil
	}
	if handler := a.registeredDirectHTTPHandler(); handler != nil {
		return handler
	}
	if len(a.routeSets) == 0 {
		return nil
	}
	cfg, ok := a.registeredRouteRuntimeConfig()
	if !ok {
		cfg = httpx.RouterConfig{
			EnableSecurity: true,
			AccessLogs:     true,
			Health:         true,
			Readiness: map[string]httpx.HealthCheck{
				"base": func(context.Context) error { return nil },
			},
		}
	}
	var routeSets []httpx.RouteDef[struct{}]
	for _, moduleRouteSets := range a.routeSets {
		for _, set := range moduleRouteSets {
			routes, ok := set.Routes.([]httpx.RouteDef[struct{}])
			if !ok || len(routes) == 0 {
				continue
			}
			routeSets = append(routeSets, routes...)
		}
	}
	if len(routeSets) == 0 {
		return nil
	}
	router, err := httpx.NewRouteHandler(cfg, struct{}{}, routeSets)
	if err != nil {
		return nil
	}
	return router
}

func (a *App) registeredDirectHTTPHandler() http.Handler {
	if a == nil || len(a.httpHandlers) == 0 {
		return nil
	}
	for _, handlers := range a.httpHandlers {
		for _, binding := range handlers {
			if binding.Handler != nil {
				return binding.Handler
			}
		}
	}
	return nil
}

func hasUsableServerConfig(cfg httpx.ServerConfig) bool {
	return strings.TrimSpace(cfg.Addr) != ""
}

func (a *App) registeredRouteRuntimeConfig() (httpx.RouterConfig, bool) {
	if a == nil || len(a.routeSets) == 0 {
		return httpx.RouterConfig{}, false
	}
	var merged httpx.RouterConfig
	var ok bool
	for _, moduleRouteSets := range a.routeSets {
		for _, set := range moduleRouteSets {
			if set.Config != nil {
				if !ok {
					merged = *set.Config
					if len(set.Config.Readiness) > 0 {
						merged.Readiness = copyReadinessChecks(set.Config.Readiness)
					}
					ok = true
					continue
				}
				if len(set.Config.Readiness) == 0 {
					continue
				}
				if merged.Readiness == nil {
					merged.Readiness = map[string]httpx.HealthCheck{}
				}
				for name, check := range set.Config.Readiness {
					merged.Readiness[name] = check
				}
			}
		}
	}
	return merged, ok
}

func (a *App) validateRegisteredRouteSet(moduleName string, name string, cfg *RouteRuntimeConfig, routes any) error {
	if cfg != nil {
		if err := httpx.ValidateReadinessChecks(cfg.Readiness); err != nil {
			return fmt.Errorf("route runtime %s for module %s readiness is invalid: %w", name, moduleName, err)
		}
		if existingModule, existingName, conflict := a.routeRuntimeConfigConflict(cfg); conflict {
			return fmt.Errorf("route runtime %s for module %s conflicts with existing route runtime %s from %s", name, moduleName, existingName, existingModule)
		}
		if existingModule, existingName, readinessName, conflict := a.routeRuntimeReadinessConflict(cfg); conflict {
			return fmt.Errorf("route runtime %s for module %s reuses readiness check %s from existing route runtime %s in %s", name, moduleName, readinessName, existingName, existingModule)
		}
	}
	typedRoutes, ok := routes.([]httpx.RouteDef[struct{}])
	if ok {
		if err := httpx.ValidateRoutes(typedRoutes); err != nil {
			return fmt.Errorf("route set %s for module %s is invalid: %w", name, moduleName, err)
		}
	} else if swaggerRoutes, ok := routes.([]swaggerparams.RouteConfig); ok {
		if err := httpx.ValidateSwaggerRouteConfigs(swaggerRoutes); err != nil {
			return fmt.Errorf("route set %s for module %s is invalid: %w", name, moduleName, err)
		}
	} else {
		if err := httpx.ValidateRouteMetadataSet(routes); err != nil {
			return fmt.Errorf("route set %s for module %s is invalid: %w", name, moduleName, err)
		}
	}
	seen := map[string]string{}
	for _, moduleRouteSets := range a.routeSets {
		for _, set := range moduleRouteSets {
			keys, ok, err := httpx.RouteMetadataKeys(set.Routes)
			if err != nil {
				return fmt.Errorf("route set %s for module %s is invalid: %w", set.Name, set.Module, err)
			}
			if !ok {
				continue
			}
			for _, key := range keys {
				if routeSetConflictAllowed(moduleName, name, set.Module, set.Name) {
					continue
				}
				seen[key] = set.Module + ":" + set.Name
			}
		}
	}
	keys, ok, err := httpx.RouteMetadataKeys(routes)
	if err != nil {
		return fmt.Errorf("route set %s for module %s is invalid: %w", name, moduleName, err)
	}
	if !ok {
		return nil
	}
	for _, key := range keys {
		if existing, exists := seen[key]; exists {
			// Standalone modules each document base-owned liveness. A hosted app
			// composes those projections into its single runtime endpoint.
			if isBaseHealthRouteKey(key) {
				continue
			}
			return fmt.Errorf("route set %s for module %s conflicts with existing route %s from %s", name, moduleName, key, existing)
		}
	}
	return nil
}

func isBaseHealthRouteKey(key string) bool {
	return strings.EqualFold(strings.TrimSpace(key), http.MethodGet+" /healthz")
}

func routeSetConflictAllowed(moduleName string, name string, existingModule string, existingName string) bool {
	if moduleName != existingModule {
		return false
	}
	if (name == "route-metadata" && existingName == "swagger-route-metadata") ||
		(name == "swagger-route-metadata" && existingName == "route-metadata") {
		return true
	}
	return false
}

func routeSetBuildsRegisteredRuntime(routes any) bool {
	_, ok := routes.([]httpx.RouteDef[struct{}])
	return ok
}

func (a *App) hasRuntimeRouteSets() bool {
	if a == nil {
		return false
	}
	for _, moduleRouteSets := range a.routeSets {
		for _, set := range moduleRouteSets {
			if routeSetBuildsRegisteredRuntime(set.Routes) {
				return true
			}
		}
	}
	return false
}

func routeKey(method string, path string) string {
	return strings.ToUpper(strings.TrimSpace(method)) + " " + strings.TrimSpace(path)
}

func (a *App) routeRuntimeConfigConflict(cfg *RouteRuntimeConfig) (string, string, bool) {
	if a == nil || cfg == nil {
		return "", "", false
	}
	for _, moduleRouteSets := range a.routeSets {
		for _, set := range moduleRouteSets {
			if set.Config != nil && !routeRuntimeConfigsCompatible(set.Config, cfg) {
				return set.Module, set.Name, true
			}
		}
	}
	return "", "", false
}

func routeRuntimeConfigsCompatible(aCfg *RouteRuntimeConfig, bCfg *RouteRuntimeConfig) bool {
	if aCfg == nil || bCfg == nil {
		return aCfg == nil && bCfg == nil
	}
	if aCfg.EnableSecurity != bCfg.EnableSecurity ||
		aCfg.CORSCredentials != bCfg.CORSCredentials ||
		aCfg.Health != bCfg.Health ||
		aCfg.AccessLogs != bCfg.AccessLogs {
		return false
	}
	if !stringSlicesEqual(aCfg.CORSOrigins, bCfg.CORSOrigins) {
		return false
	}
	return true
}

func copyReadinessChecks(in map[string]httpx.HealthCheck) map[string]httpx.HealthCheck {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]httpx.HealthCheck, len(in))
	for name, check := range in {
		out[name] = check
	}
	return out
}

func (a *App) routeRuntimeReadinessConflict(cfg *RouteRuntimeConfig) (string, string, string, bool) {
	if a == nil || cfg == nil || len(cfg.Readiness) == 0 {
		return "", "", "", false
	}
	for _, moduleRouteSets := range a.routeSets {
		for _, set := range moduleRouteSets {
			if set.Config == nil || len(set.Config.Readiness) == 0 {
				continue
			}
			for key := range cfg.Readiness {
				if _, ok := set.Config.Readiness[key]; ok {
					return set.Module, set.Name, key, true
				}
			}
		}
	}
	return "", "", "", false
}

func stringSlicesEqual(a []string, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// DeferCleanup registers an owned resource for release after services stop.
func (a *App) DeferCleanup(cleanup func()) {
	if a != nil && cleanup != nil {
		a.cleanup = append(a.cleanup, cleanup)
	}
}
func (a *App) Close() {
	if a != nil {
		a.closeOnce.Do(func() {
			for i := len(a.cleanup) - 1; i >= 0; i-- {
				a.cleanup[i]()
			}
		})
	}
}

// BackgroundStore returns the canonical store already configured by Base bootstrap.
func (a *App) BackgroundStore(module string) (moduleops.BackgroundStore, error) {
	if a == nil || a.backgroundWork[module] == nil || a.backgroundWork[module].store == nil {
		return nil, fmt.Errorf("module %s background store is not configured", module)
	}
	return a.backgroundWork[module].store, nil
}
