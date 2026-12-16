package base

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"

	baseenv "github.com/irovee/starter-base/env"
	"github.com/irovee/starter-base/httpx"
	"github.com/swaggo/swag"
)

var deploymentSwaggerMu sync.Mutex
var loadDeploymentPackLocalEnv = baseenv.LoadLocalDotEnvForModules

const DeploymentLogicalHostHeader = "X-Pebblemonk-Logical-Host"

type deploymentSwaggerDocument string

func (d deploymentSwaggerDocument) ReadDoc() string { return string(d) }

func registerDeploymentSwagger(instanceName, document string) {
	deploymentSwaggerMu.Lock()
	defer deploymentSwaggerMu.Unlock()
	if swag.GetSwagger(instanceName) == nil {
		swag.Register(instanceName, deploymentSwaggerDocument(document))
	}
}

// LogicalRuntime is one independently assembled module hosted by a deployment
// pack. Its handler, registration, database, and authorization configuration
// remain owned by the logical module.
type LogicalRuntime struct {
	Cleanup     func()
	ServiceName string
	Module      Module
	Audience    string
	HostAliases []string
	Handler     http.Handler
	Background  []httpx.BackgroundService
	// Scheduled contains database-claiming runtimes, started in worker and combined modes.
	Scheduled []httpx.BackgroundService
	// SwaggerDocument is the module-scoped OpenAPI JSON captured by the
	// generated runtime adapter. Keeping the document on the logical runtime
	// avoids the process-global swag registry used by standalone binaries.
	SwaggerDocument string
}

// AdaptLogicalRuntime removes the module-specific config type from a built
// runtime so heterogeneous logical modules can share one process listener.
func AdaptLogicalRuntime[T any](module Module, audience string, aliases []string, runtime *httpx.Runtime[T], includeBackground bool) (LogicalRuntime, error) {
	adapted := false
	defer func() {
		if !adapted && runtime != nil {
			runtime.Close()
		}
	}()
	if module == nil {
		return LogicalRuntime{}, fmt.Errorf("logical runtime module is required")
	}
	if runtime == nil || runtime.Server == nil || runtime.Server.Handler == nil {
		return LogicalRuntime{}, fmt.Errorf("logical runtime %s handler is required", module.Name())
	}
	logical := LogicalRuntime{
		Cleanup:     runtime.Close,
		ServiceName: module.Name(),
		Module:      module,
		Audience:    strings.TrimSpace(audience),
		HostAliases: append([]string(nil), aliases...),
		Handler:     runtime.Server.Handler,
	}
	if app, ok := runtime.Registration.(*App); ok && app != nil {
		logical.Cleanup = runtime.Close
		mode, err := baseenv.LoadRuntimeMode()
		if err != nil {
			return LogicalRuntime{}, err
		}
		if mode.ServesHTTP() {
			handler, err := app.OperationsHTTPHandler(module.Name(), logical.Handler, runtime.Background...)
			if err != nil {
				return LogicalRuntime{}, err
			}
			logical.Handler = handler
		}
	}
	if includeBackground {
		if app, ok := runtime.Registration.(*App); ok && app != nil {
			services, err := app.ScheduledBackgroundServices()
			if err != nil {
				return LogicalRuntime{}, fmt.Errorf("logical runtime %s background work: %w", module.Name(), err)
			}
			logical.Scheduled = append(logical.Scheduled, services...)
			logical.Background = append(logical.Background, app.background...)
		}
		logical.Background = append(logical.Background, runtime.Background...)
	}
	adapted = true
	return logical, nil
}

// RunDeploymentPackBackgroundRuntime starts only the database-owned
// background services assembled for a deployment pack. It intentionally does
// not start an HTTP listener; API deployments use RunDeploymentPackRuntime
// with BACKGROUND_WORK_CLAIM_ENABLED=false.
func RunDeploymentPackBackgroundRuntime(name string, modules []LogicalRuntime) error {
	for _, logical := range modules {
		if logical.Cleanup != nil {
			defer logical.Cleanup()
		}
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("deployment pack background runtime name is required")
	}
	services := make([]httpx.BackgroundService, 0)
	for _, logical := range modules {
		services = append(services, logical.Background...)
		services = append(services, logical.Scheduled...)
	}
	if len(services) == 0 {
		return fmt.Errorf("deployment pack %s has no background services", name)
	}
	return httpx.RunBackgroundServicesWithSignals(name, services...)
}

// RunDeploymentPack applies the same mode contract as standalone modules.
func RunDeploymentPack(cfg DeploymentPackConfig, modules []LogicalRuntime) error {
	mode, err := baseenv.LoadRuntimeMode()
	if err != nil {
		for i := len(modules) - 1; i >= 0; i-- {
			if modules[i].Cleanup != nil {
				modules[i].Cleanup()
			}
		}
		return err
	}
	if mode == baseenv.RuntimeWorker {
		return RunDeploymentPackBackgroundRuntime(cfg.Name+"-jobs", modules)
	}
	runtime, err := NewDeploymentPackRuntime(cfg, modules)
	if err != nil {
		return err
	}
	return RunDeploymentPackRuntime(runtime)
}

// DeploymentPackConfig defines the process identity and operational host. The
// pack identity is never an OAuth audience or tenant-selectable module.
type DeploymentPackConfig struct {
	Name             string
	OperationalHosts []string
	HTTP             httpx.ServerConfig
}

// LogicalRuntimeFactory is the public adapter contract implemented by a
// logical module's generated runtimebinding package.
type LogicalRuntimeFactory func(audience string, aliases ...string) (LogicalRuntime, error)

// DeploymentPackModuleSpec declares one logical module available in a pack.
type DeploymentPackModuleSpec struct {
	Name        string
	Audience    string
	HostAliases []string
	Factory     LogicalRuntimeFactory
}

// DeploymentPackEnvironment is the validated process-level pack selection.
type DeploymentPackEnvironment struct {
	Config       DeploymentPackConfig
	Selected     []string
	HostSuffixes []string
}

// LoadDeploymentPackEnvironment loads process-level pack settings and, for
// local development, the selected modules' dotenv files. Each logical module
// still validates its own database and provider configuration through its
// generated runtime adapter. The pack HTTP configuration is loaded first so a
// module-local HTTP_ADDR cannot replace the aggregate listener address.
func LoadDeploymentPackEnvironment(name, selectorEnv, defaultAddr string, available []string) (DeploymentPackEnvironment, error) {
	httpConfig, err := httpx.LoadServerConfigStrictWithDefaultAddr(defaultAddr)
	if err != nil {
		return DeploymentPackEnvironment{}, err
	}
	selected, err := ParseDeploymentPackSelection(selectorEnv, os.Getenv(selectorEnv), available)
	if err != nil {
		return DeploymentPackEnvironment{}, err
	}
	if err := loadDeploymentPackLocalEnv(selected...); err != nil {
		return DeploymentPackEnvironment{}, fmt.Errorf("load local environment for deployment pack %s: %w", name, err)
	}
	suffixes := parseDeploymentCSV(os.Getenv("DEPLOYMENT_PACK_HOST_SUFFIXES"))
	if len(suffixes) == 0 {
		suffixes = []string{"local.com", "services.svc", "services.svc.cluster.local"}
	}
	return DeploymentPackEnvironment{
		Config: DeploymentPackConfig{
			Name:             name,
			OperationalHosts: DeploymentHostAliases(name, suffixes),
			HTTP:             httpConfig,
		},
		Selected:     selected,
		HostSuffixes: suffixes,
	}, nil
}

// ParseDeploymentPackSelection validates a comma-separated logical module
// selector. Empty input enables the complete pack.
func ParseDeploymentPackSelection(envName, value string, available []string) ([]string, error) {
	allowed := make(map[string]struct{}, len(available))
	for _, name := range available {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, fmt.Errorf("deployment pack contains an empty available module")
		}
		allowed[name] = struct{}{}
	}
	selected := parseDeploymentCSV(value)
	if len(selected) == 0 {
		selected = append([]string(nil), available...)
	}
	seen := map[string]struct{}{}
	for _, name := range selected {
		if _, ok := allowed[name]; !ok {
			return nil, fmt.Errorf("%s contains unsupported module %q", envName, name)
		}
		if _, duplicate := seen[name]; duplicate {
			return nil, fmt.Errorf("%s contains duplicate module %q", envName, name)
		}
		seen[name] = struct{}{}
	}
	if len(selected) < 2 {
		return nil, fmt.Errorf("%s must enable at least two modules; deploy a logical module standalone when extracting it", envName)
	}
	sort.Strings(selected)
	return selected, nil
}

// DeploymentHostAliases expands a logical service name across configured DNS
// suffixes while retaining the bare Kubernetes Service alias.
func DeploymentHostAliases(name string, suffixes []string) []string {
	aliases := []string{strings.TrimSpace(name)}
	for _, suffix := range suffixes {
		suffix = strings.Trim(strings.TrimSpace(suffix), ".")
		if suffix != "" {
			aliases = append(aliases, strings.TrimSpace(name)+"."+suffix)
		}
	}
	return aliases
}

// BuildDeploymentPackModules assembles only selected logical modules and
// keeps their OAuth audiences stable across standalone and packed deployment.
func BuildDeploymentPackModules(selected []string, suffixes []string, specs []DeploymentPackModuleSpec) ([]LogicalRuntime, error) {
	byName := make(map[string]DeploymentPackModuleSpec, len(specs))
	for _, spec := range specs {
		if strings.TrimSpace(spec.Name) == "" || strings.TrimSpace(spec.Audience) == "" || spec.Factory == nil {
			return nil, fmt.Errorf("deployment pack module spec is incomplete")
		}
		if _, duplicate := byName[spec.Name]; duplicate {
			return nil, fmt.Errorf("duplicate deployment pack module spec %s", spec.Name)
		}
		byName[spec.Name] = spec
	}
	modules := make([]LogicalRuntime, 0, len(selected))
	for _, name := range selected {
		spec, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("selected logical module %s has no runtime factory", name)
		}
		aliases := DeploymentHostAliases(name, suffixes)
		for _, alias := range spec.HostAliases {
			aliases = append(aliases, DeploymentHostAliases(alias, suffixes)...)
		}
		logical, err := spec.Factory(spec.Audience, aliases...)
		if err != nil {
			return nil, fmt.Errorf("build logical module %s: %w", name, err)
		}
		logical.ServiceName = spec.Name
		modules = append(modules, logical)
	}
	return modules, nil
}

func parseDeploymentCSV(value string) []string {
	items := strings.Split(value, ",")
	result := make([]string, 0, len(items))
	for _, item := range items {
		if normalized := strings.ToLower(strings.TrimSpace(item)); normalized != "" {
			result = append(result, normalized)
		}
	}
	return result
}

// NewDeploymentPackRuntime creates one listener that dispatches requests to
// isolated logical module handlers by Host.
func NewDeploymentPackRuntime(cfg DeploymentPackConfig, modules []LogicalRuntime) (*httpx.Runtime[DeploymentPackConfig], error) {
	built := false
	defer func() {
		if !built {
			for i := len(modules) - 1; i >= 0; i-- {
				if modules[i].Cleanup != nil {
					modules[i].Cleanup()
				}
			}
		}
	}()
	dispatcher, background, err := newDeploymentPackDispatcher(cfg, modules)
	if err != nil {
		return nil, err
	}
	runtime := httpx.NewRuntime(cfg, cfg.HTTP, dispatcher)
	for _, logical := range modules {
		if logical.Cleanup != nil {
			runtime.Cleanup = append(runtime.Cleanup, logical.Cleanup)
		}
	}
	mode, err := baseenv.LoadRuntimeMode()
	if err != nil {
		return nil, err
	}
	if mode.RunsBackground() {
		runtime.AddBackground(background...)
	}
	built = true
	return runtime, nil
}

// RunDeploymentPackRuntime starts a validated deployment pack through Base's
// standard signal and graceful-shutdown lifecycle.
func RunDeploymentPackRuntime(runtime *httpx.Runtime[DeploymentPackConfig]) error {
	if runtime == nil {
		return fmt.Errorf("deployment pack runtime is nil")
	}
	defer runtime.Close()
	return httpx.RunServerWithSignalsAndBackground(runtime.Config.Name, runtime.Server, runtime.ShutdownTimeout, runtime.Background...)
}

type deploymentPackDispatcher struct {
	name             string
	operationalHosts map[string]struct{}
	byHost           map[string]LogicalRuntime
	byModule         map[string]LogicalRuntime
	swaggerByModule  map[string]http.Handler
}

func newDeploymentPackDispatcher(cfg DeploymentPackConfig, modules []LogicalRuntime) (http.Handler, []httpx.BackgroundService, error) {
	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		return nil, nil, fmt.Errorf("deployment pack name is required")
	}
	if len(modules) < 2 {
		return nil, nil, fmt.Errorf("deployment pack %s requires at least two logical modules", name)
	}
	dispatcher := &deploymentPackDispatcher{
		name:             name,
		operationalHosts: map[string]struct{}{},
		byHost:           map[string]LogicalRuntime{},
		byModule:         map[string]LogicalRuntime{},
		swaggerByModule:  map[string]http.Handler{},
	}
	for _, host := range append([]string{name}, cfg.OperationalHosts...) {
		normalized := normalizeDeploymentHost(host)
		if normalized == "" {
			return nil, nil, fmt.Errorf("deployment pack %s has an empty operational host", name)
		}
		dispatcher.operationalHosts[normalized] = struct{}{}
	}
	background := make([]httpx.BackgroundService, 0)
	for _, logical := range modules {
		if logical.Module == nil {
			return nil, nil, fmt.Errorf("deployment pack %s contains a nil module", name)
		}
		moduleName := strings.TrimSpace(logical.ServiceName)
		if moduleName == "" {
			moduleName = strings.TrimSpace(logical.Module.Name())
		}
		if moduleName == "" {
			return nil, nil, fmt.Errorf("deployment pack %s contains an unnamed module", name)
		}
		if _, exists := dispatcher.byModule[moduleName]; exists {
			return nil, nil, fmt.Errorf("deployment pack %s contains duplicate module %s", name, moduleName)
		}
		if strings.TrimSpace(logical.Audience) == "" {
			return nil, nil, fmt.Errorf("logical module %s audience is required", moduleName)
		}
		if logical.Handler == nil {
			return nil, nil, fmt.Errorf("logical module %s handler is required", moduleName)
		}
		aliases := append([]string{moduleName}, logical.HostAliases...)
		for _, alias := range aliases {
			host := normalizeDeploymentHost(alias)
			if host == "" {
				return nil, nil, fmt.Errorf("logical module %s has an empty host alias", moduleName)
			}
			if _, operational := dispatcher.operationalHosts[host]; operational {
				return nil, nil, fmt.Errorf("logical module %s host %s conflicts with the pack operational host", moduleName, host)
			}
			if existing, exists := dispatcher.byHost[host]; exists {
				if logicalRuntimeName(existing) == moduleName {
					continue
				}
				return nil, nil, fmt.Errorf("logical host %s is shared by %s and %s", host, logicalRuntimeName(existing), moduleName)
			}
			dispatcher.byHost[host] = logical
		}
		dispatcher.byModule[moduleName] = logical
		if strings.TrimSpace(logical.SwaggerDocument) != "" {
			dispatcher.swaggerByModule[moduleName] = newDeploymentSwaggerHandler(name, moduleName, logical.SwaggerDocument)
		}
		background = append(background, logical.Background...)
		background = append(background, logical.Scheduled...)
	}
	return dispatcher, background, nil
}

func (d *deploymentPackDispatcher) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := normalizeDeploymentHost(r.Host)
	if isDeploymentLoopbackHost(host) {
		if logicalHost := normalizeDeploymentHost(r.Header.Get(DeploymentLogicalHostHeader)); logicalHost != "" {
			host = logicalHost
		}
	}
	if logical, ok := d.byHost[host]; ok {
		if swagger := d.swaggerByModule[logicalRuntimeName(logical)]; swagger != nil && isDeploymentSwaggerPath(r.URL.Path) {
			swagger.ServeHTTP(w, r)
			return
		}
		logical.Handler.ServeHTTP(w, r)
		return
	}
	if _, ok := d.operationalHosts[host]; !ok {
		http.Error(w, "unknown logical module host", http.StatusMisdirectedRequest)
		return
	}
	d.serveOperational(w, r)
}

func (d *deploymentPackDispatcher) serveOperational(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/healthz":
		writeDeploymentJSON(w, http.StatusOK, map[string]any{"status": "ok", "runtime": d.name})
	case r.Method == http.MethodGet && r.URL.Path == "/readyz":
		d.writeAggregateReadiness(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/readyz/modules/"):
		d.writeModuleReadiness(w, r, strings.TrimPrefix(r.URL.Path, "/readyz/modules/"))
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/swagger/"):
		d.serveModuleSwagger(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (d *deploymentPackDispatcher) writeAggregateReadiness(w http.ResponseWriter, r *http.Request) {
	names := make([]string, 0, len(d.byModule))
	for name := range d.byModule {
		names = append(names, name)
	}
	sort.Strings(names)
	statuses := make(map[string]string, len(names))
	ready := true
	jobs := make([]any, 0)
	workers := make([]any, 0)
	flowHealth := make([]any, 0)
	flowHealthErrors := make([]any, 0)
	for _, name := range names {
		status, body := d.moduleReadinessBody(r.Context(), d.byModule[name])
		statuses[name] = status
		ready = ready && status == "ready"
		if items, ok := body["jobs"].([]any); ok {
			jobs = append(jobs, items...)
		}
		if owners, ok := body["workers"].([]any); ok {
			workers = append(workers, owners...)
		}
		if flows, ok := body["flow_health"].([]any); ok {
			flowHealth = append(flowHealth, flows...)
		}
		if flowErr, ok := body["flow_health_error"].(string); ok && flowErr != "" {
			flowHealthErrors = append(flowHealthErrors, map[string]string{"module": logicalRuntimeName(d.byModule[name]), "error": flowErr})
		}
	}
	code := http.StatusOK
	state := "ready"
	if !ready {
		code = http.StatusServiceUnavailable
		state = "not_ready"
	}
	pid, uptime := httpx.ProcessIdentity()
	writeDeploymentJSON(w, code, map[string]any{"status": state, "runtime": d.name, "modules": statuses, "pid": pid, "uptime_seconds": uptime, "jobs": jobs, "workers": workers, "flow_health": flowHealth, "flow_health_errors": flowHealthErrors})
}

func (d *deploymentPackDispatcher) writeModuleReadiness(w http.ResponseWriter, r *http.Request, moduleName string) {
	logical, ok := d.byModule[strings.TrimSpace(moduleName)]
	if !ok {
		http.NotFound(w, r)
		return
	}
	status, body := d.moduleReadinessBody(r.Context(), logical)
	code := http.StatusOK
	if status != "ready" {
		code = http.StatusServiceUnavailable
	}
	out := map[string]any{"status": status, "module": logicalRuntimeName(logical)}
	for _, key := range []string{"pid", "uptime_seconds", "jobs", "workers", "jobs_error", "flow_health", "flow_health_error", "checks"} {
		if value, present := body[key]; present {
			out[key] = value
		}
	}
	writeDeploymentJSON(w, code, out)
}

func (d *deploymentPackDispatcher) moduleReadiness(ctx context.Context, logical LogicalRuntime) string {
	status, _ := d.moduleReadinessBody(ctx, logical)
	return status
}

// moduleReadinessBody replays a module's own readiness handler and returns
// its status plus decoded body, so the aggregate can merge per-module job
// health without extra HTTP hops.
func (d *deploymentPackDispatcher) moduleReadinessBody(ctx context.Context, logical LogicalRuntime) (string, map[string]any) {
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil).WithContext(ctx)
	recorder := httptest.NewRecorder()
	logical.Handler.ServeHTTP(recorder, req)
	status := "not_ready"
	if recorder.Code >= http.StatusOK && recorder.Code < http.StatusMultipleChoices {
		status = "ready"
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil || body == nil {
		return status, map[string]any{}
	}
	return status, body
}

func (d *deploymentPackDispatcher) serveModuleSwagger(w http.ResponseWriter, r *http.Request) {
	remainder := strings.TrimPrefix(r.URL.Path, "/swagger/")
	parts := strings.SplitN(remainder, "/", 2)
	logical, ok := d.byModule[parts[0]]
	if !ok {
		http.NotFound(w, r)
		return
	}
	path := "/swagger/"
	if len(parts) == 2 && parts[1] != "" {
		path += parts[1]
	}
	clone := r.Clone(r.Context())
	clone.URL.Path = path
	if swagger := d.swaggerByModule[parts[0]]; swagger != nil {
		swagger.ServeHTTP(w, clone)
		return
	}
	logical.Handler.ServeHTTP(w, clone)
}

func isDeploymentSwaggerPath(path string) bool {
	return path == "/swagger" || strings.HasPrefix(path, "/swagger/")
}

func newDeploymentSwaggerHandler(packName, moduleName, document string) http.Handler {
	instanceName := "deployment-pack-" + packName + "-" + moduleName
	registerDeploymentSwagger(instanceName, document)
	router, err := httpx.NewGinRouter(httpx.RouterConfig{
		EnableSecurity: true,
		AccessLogs:     true,
		Readiness: map[string]httpx.HealthCheck{
			"swagger": func(context.Context) error { return nil },
		},
	})
	if err != nil {
		panic(fmt.Sprintf("construct deployment swagger router: %v", err))
	}
	httpx.RegisterNamedSwaggerUI(router, "/swagger", instanceName)
	return router
}

func normalizeDeploymentHost(value string) string {
	host := strings.TrimSpace(strings.ToLower(value))
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	} else if strings.Count(host, ":") == 1 {
		host = strings.SplitN(host, ":", 2)[0]
	}
	return strings.TrimSuffix(host, ".")
}

func isDeploymentLoopbackHost(host string) bool {
	switch normalizeDeploymentHost(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return false
	}
}

func logicalRuntimeName(logical LogicalRuntime) string {
	if name := strings.TrimSpace(logical.ServiceName); name != "" {
		return name
	}
	if logical.Module == nil {
		return ""
	}
	return strings.TrimSpace(logical.Module.Name())
}

func writeDeploymentJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
