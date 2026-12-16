package base

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/swaggerparams"
	baseusecase "github.com/irovee/starter-base/usecase"
)

type testRouteDeps struct{}

type noopJobHandler struct{}

func (noopJobHandler) HandleJob(context.Context, moduleops.JobLease) error { return nil }

func TestAppRejectsScheduledJobsWithoutConfiguredStore(t *testing.T) {
	app := &App{}
	if err := app.UseScheduledJobs("example", moduleops.JobRegistration{
		Definition: moduleops.JobDefinition{Key: "example.refresh", Timeout: time.Minute, Concurrency: moduleops.ConcurrencyForbid, Retry: moduleops.RetryPolicy{MaxAttempts: 1}},
		Handler:    noopJobHandler{},
	}); err != nil {
		t.Fatalf("register scheduled job: %v", err)
	}
	if err := app.finalizeBackgroundWork(); err == nil || !strings.Contains(err.Error(), "without a background-work store") {
		t.Fatalf("finalize error = %v", err)
	}
}

func TestAppRegisterValidatesModuleContract(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	if got := len(app.Modules()); got != 1 {
		t.Fatalf("modules length = %d, want 1", got)
	}
	if got := len(app.Resources()); got != 1 {
		t.Fatalf("resources length = %d, want 1", got)
	}
}

func TestAppRegisterValidatesAndPublishesOperationalDescriptors(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	for _, module := range []operationalTestModule{
		{
			testModule: testModule{name: "zeta", migrations: fstest.MapFS{"000001_zeta.up.sql": &fstest.MapFile{Data: []byte("-- migration")}}},
			descriptor: moduleops.Descriptor{Module: "zeta"},
		},
		{
			testModule: testModule{name: "alpha", migrations: fstest.MapFS{"000001_alpha.up.sql": &fstest.MapFile{Data: []byte("-- migration")}}},
			descriptor: moduleops.Descriptor{Module: "alpha"},
		},
	} {
		if err := app.Register(module); err != nil {
			t.Fatalf("register module: %v", err)
		}
	}

	descriptors := app.OperationalDescriptors()
	if len(descriptors) != 2 || descriptors[0].Module != "alpha" || descriptors[1].Module != "zeta" {
		t.Fatalf("operational descriptors = %#v", descriptors)
	}
	descriptor, ok := app.OperationalDescriptor("zeta")
	if !ok || descriptor.Module != "zeta" {
		t.Fatalf("zeta descriptor = %#v, %v", descriptor, ok)
	}
}

func TestAppRegisterRejectsInvalidOperationalDescriptorWithoutPublishingIt(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := operationalTestModule{
		testModule: testModule{name: "example", migrations: fstest.MapFS{"000001_example.up.sql": &fstest.MapFile{Data: []byte("-- migration")}}},
		descriptor: moduleops.Descriptor{Module: "different"},
	}
	if err := app.Register(module); err == nil {
		t.Fatal("expected invalid operational descriptor error")
	}
	if _, ok := app.OperationalDescriptor("example"); ok {
		t.Fatal("invalid operational descriptor was published")
	}
	if len(app.Modules()) != 0 {
		t.Fatal("invalid operational module was registered")
	}
}

func TestAppRegisterStoresModuleHookBindingsAndRouteSets(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			if err := app.RegisterHookBinding("product.before_create", struct{ Name string }{Name: "hook"}); err != nil {
				return err
			}
			return app.RegisterRouteSet("custom-endpoints", []string{"/v1/examples:ping"})
		},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	hooks := app.HookBindings("example")
	if got := len(hooks); got != 1 {
		t.Fatalf("hook bindings length = %d, want 1", got)
	}
	if hooks[0].Name != "product.before_create" {
		t.Fatalf("hook binding name = %q, want %q", hooks[0].Name, "product.before_create")
	}
	routeSets := app.RouteSets("example")
	if got := len(routeSets); got != 1 {
		t.Fatalf("route sets length = %d, want 1", got)
	}
	if routeSets[0].Name != "custom-endpoints" {
		t.Fatalf("route set name = %q, want %q", routeSets[0].Name, "custom-endpoints")
	}
}

func TestAppRegisterStoresDirectHTTPHandler(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterHTTPHandler("router", handler)
		},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	got := app.HTTPHandler()
	if got == nil {
		t.Fatal("expected registered HTTP handler")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/examples/ping", nil)
	got.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestAppRegisterAllowsMetadataOnlyRouteSetAlongsideDirectHTTPHandler(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			if err := app.RegisterRouteSet("route-metadata", []httpx.RouteDef[testRouteDeps]{
				{
					Name:   "ExamplePing",
					Method: http.MethodGet,
					Path:   "/v1/example:ping",
					Handler: func(testRouteDeps) gin.HandlerFunc {
						return func(c *gin.Context) { httpx.WriteOK(c, gin.H{"status": "ok"}) }
					},
					Doc: swaggerparams.RouteDoc{
						Tag:          "example",
						Summary:      "Ping example",
						ResponseType: "map[string]string",
					},
				},
			}); err != nil {
				return err
			}
			return app.RegisterHTTPHandler("router", handler)
		},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	if got := app.HTTPHandler(); got == nil {
		t.Fatal("expected registered HTTP handler")
	}
	if len(app.RouteSets("example")) != 1 {
		t.Fatalf("route sets length = %d, want 1", len(app.RouteSets("example")))
	}
}

func TestRegisterStandardRouteRuntimeStoresCanonicalConfig(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterStandardRouteRuntime("custom-endpoints", "example", func(context.Context) error { return nil }, []string{"/v1/examples:ping"})
		},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if got := len(routeSets); got != 1 {
		t.Fatalf("route sets length = %d, want 1", got)
	}
	cfg := routeSets[0].Config
	if cfg == nil {
		t.Fatal("expected stored route runtime config")
	}
	if !cfg.EnableSecurity || !cfg.AccessLogs || !cfg.Health {
		t.Fatalf("unexpected standard route runtime flags: %+v", *cfg)
	}
	if got := len(cfg.Readiness); got != 1 {
		t.Fatalf("readiness length = %d, want 1", got)
	}
	if _, ok := cfg.Readiness["example"]; !ok {
		t.Fatalf("expected readiness key %q", "example")
	}
}

func TestRegisterStandardRouteRuntimeWithDefaultReadinessUsesModuleName(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterStandardRouteRuntimeWithDefaultReadiness("custom-endpoints", []string{"/v1/examples:ping"})
		},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if got := len(routeSets); got != 1 {
		t.Fatalf("route sets length = %d, want 1", got)
	}
	cfg := routeSets[0].Config
	if cfg == nil {
		t.Fatal("expected stored route runtime config")
	}
	if got := len(cfg.Readiness); got != 1 {
		t.Fatalf("readiness length = %d, want 1", got)
	}
	if _, ok := cfg.Readiness["example"]; !ok {
		t.Fatalf("expected readiness key %q", "example")
	}
}

func TestRegisterStandardPublishedRouteRuntimeWithDefaultReadinessUsesModuleName(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterStandardPublishedRouteRuntimeWithDefaultReadiness([]string{"/v1/examples:ping"})
		},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if got := len(routeSets); got != 1 {
		t.Fatalf("route sets length = %d, want 1", got)
	}
	if routeSets[0].Name != "example" {
		t.Fatalf("route set name = %q, want %q", routeSets[0].Name, "example")
	}
	cfg := routeSets[0].Config
	if cfg == nil {
		t.Fatal("expected stored route runtime config")
	}
	if got := len(cfg.Readiness); got != 1 {
		t.Fatalf("readiness length = %d, want 1", got)
	}
	if _, ok := cfg.Readiness["example"]; !ok {
		t.Fatalf("expected readiness key %q", "example")
	}
}

func TestNewRegisteredHTTPRuntimeUsesRegisteredHandler(t *testing.T) {
	handler := http.NewServeMux()
	runtime, err := NewRegisteredHTTPRuntime(testModule{
		name:       "test",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterHTTPHandler("router", handler)
		},
	}, struct{}{}, httpx.ServerConfig{Addr: "127.0.0.1:0"}, nil)
	if err != nil {
		t.Fatalf("new registered HTTP runtime: %v", err)
	}
	if runtime == nil || runtime.Server == nil {
		t.Fatalf("runtime or server is nil")
	}
	if runtime.Server.Handler != handler {
		t.Fatalf("runtime handler = %p, want %p", runtime.Server.Handler, handler)
	}
	if _, ok := runtime.Registration.(*App); !ok {
		t.Fatalf("runtime registration type = %T, want *App", runtime.Registration)
	}
}

func TestNewRegisteredHTTPRuntimeUsesFallbackHandler(t *testing.T) {
	fallback := http.NewServeMux()
	runtime, err := NewRegisteredHTTPRuntime(testModule{
		name:       "test",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}, struct{}{}, httpx.ServerConfig{Addr: "127.0.0.1:0"}, fallback)
	if err != nil {
		t.Fatalf("new registered HTTP runtime with fallback: %v", err)
	}
	if runtime == nil || runtime.Server == nil {
		t.Fatalf("runtime or server is nil")
	}
	if runtime.Server.Handler != fallback {
		t.Fatalf("runtime handler = %p, want %p", runtime.Server.Handler, fallback)
	}
}

func TestNewLoadedRegisteredHTTPRuntimePropagatesLoadError(t *testing.T) {
	runtime, err := NewLoadedRegisteredHTTPRuntime(
		testModule{
			name:       "test",
			resources:  []basemetadata.ResourceDefinition{validTestResource()},
			migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		func() (struct{ HTTP httpx.ServerConfig }, error) {
			return struct{ HTTP httpx.ServerConfig }{}, http.ErrNoCookie
		},
		func(cfg struct{ HTTP httpx.ServerConfig }) httpx.ServerConfig { return cfg.HTTP },
		nil,
	)
	if err == nil || !errors.Is(err, http.ErrNoCookie) {
		t.Fatalf("expected load error, got runtime=%v err=%v", runtime, err)
	}
}

func TestNewLoadedStandardRegisteredHTTPRuntimePropagatesLoadError(t *testing.T) {
	runtime, err := NewLoadedStandardRegisteredHTTPRuntime(
		testModule{
			name:       "test",
			resources:  []basemetadata.ResourceDefinition{validTestResource()},
			migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		func() (StandardHTTPRuntimeSettings, error) {
			return StandardHTTPRuntimeSettings{}, http.ErrNoCookie
		},
		nil,
	)
	if err == nil || !errors.Is(err, http.ErrNoCookie) {
		t.Fatalf("expected load error, got runtime=%v err=%v", runtime, err)
	}
}

func TestRunLoadedRegisteredHTTPModulePropagatesLoadError(t *testing.T) {
	err := RunLoadedRegisteredHTTPModule(
		testModule{
			name:       "test",
			resources:  []basemetadata.ResourceDefinition{validTestResource()},
			migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		func() (struct{ HTTP httpx.ServerConfig }, error) {
			return struct{ HTTP httpx.ServerConfig }{}, http.ErrNoCookie
		},
		func(cfg struct{ HTTP httpx.ServerConfig }) httpx.ServerConfig { return cfg.HTTP },
		nil,
	)
	if err == nil || !errors.Is(err, http.ErrNoCookie) {
		t.Fatalf("expected load error, got err=%v", err)
	}
}

func TestRunLoadedStandardRegisteredHTTPModulePropagatesLoadError(t *testing.T) {
	err := RunLoadedStandardRegisteredHTTPModule(
		testModule{
			name:       "test",
			resources:  []basemetadata.ResourceDefinition{validTestResource()},
			migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		func() (StandardHTTPRuntimeSettings, error) {
			return StandardHTTPRuntimeSettings{}, http.ErrNoCookie
		},
		nil,
	)
	if err == nil || !errors.Is(err, http.ErrNoCookie) {
		t.Fatalf("expected load error, got err=%v", err)
	}
}

func TestRunBootstrappedModulePropagatesBootstrapError(t *testing.T) {
	err := RunBootstrappedModule(
		testModule{
			name:       "test",
			resources:  []basemetadata.ResourceDefinition{validTestResource()},
			migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		},
		func() (*httpx.Runtime[struct{}], error) {
			return nil, http.ErrNoCookie
		},
	)
	if err == nil || !errors.Is(err, http.ErrNoCookie) || !strings.Contains(err.Error(), "bootstrap:") {
		t.Fatalf("expected wrapped bootstrap error, got err=%v", err)
	}
}

func TestResolveHookReturnsTypedHook(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterHookBinding("product.before_create", testBeforeCreateHook{Name: "before_create"})
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	hook, err := ResolveHook[testBeforeCreateHook](app, "example", "product.before_create")
	if err != nil {
		t.Fatalf("resolve hook: %v", err)
	}
	if hook.Name != "before_create" {
		t.Fatalf("hook name = %q, want %q", hook.Name, "before_create")
	}
}

func TestResolveHookRejectsWrongType(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterHookBinding("product.before_create", testBeforeCreateHook{Name: "before_create"})
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	if _, err := ResolveHook[string](app, "example", "product.before_create"); err == nil {
		t.Fatalf("expected wrong-type hook resolution error")
	}
}

func TestResolveHookRejectsMissingHook(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	if _, err := ResolveHook[testBeforeCreateHook](app, "example", "missing"); err == nil {
		t.Fatalf("expected missing hook resolution error")
	}
}

func TestApplyRegisteredCRUDHooksRunsBeforeCreateHook(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterHookBinding("product.before_create", testCreateRequestHook{})
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}

	createCalled := false
	cfg := baseusecase.DomainCRUDConfig[testEntity, string, testCreateRequest, testUpdateRequest, testPatchRequest, testResponse]{
		Create: func(_ context.Context, req testCreateRequest) (*testEntity, error) {
			createCalled = true
			return &testEntity{Name: req.Name}, nil
		},
	}
	if err := ApplyRegisteredCRUDHooks(app, "example", &cfg, RegisteredCRUDHookNames{
		BeforeCreate: "product.before_create",
	}); err != nil {
		t.Fatalf("apply registered CRUD hooks: %v", err)
	}

	if _, err := cfg.Create(context.Background(), testCreateRequest{}); err == nil {
		t.Fatalf("expected before-create hook error for blank name")
	}
	if createCalled {
		t.Fatalf("expected create mapper not to run after before-create hook error")
	}

	entity, err := cfg.Create(context.Background(), testCreateRequest{Name: "valid"})
	if err != nil {
		t.Fatalf("create with valid request: %v", err)
	}
	if entity == nil || entity.Name != "valid" {
		t.Fatalf("unexpected entity: %#v", entity)
	}
}

func TestRegisterStandardRouteMetadataHelpersPublishCanonicalRouteSets(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			if err := app.RegisterStandardRouteMetadata([]string{"/v1/examples"}); err != nil {
				return err
			}
			if err := app.RegisterSwaggerRouteMetadata([]string{"/docs/examples"}); err != nil {
				return err
			}
			return nil
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if len(routeSets) != 2 {
		t.Fatalf("route set count = %d, want 2", len(routeSets))
	}
	if routeSets[0].Name != "route-metadata" {
		t.Fatalf("first route set name = %q, want route-metadata", routeSets[0].Name)
	}
	if routeSets[1].Name != "swagger-route-metadata" {
		t.Fatalf("second route set name = %q, want swagger-route-metadata", routeSets[1].Name)
	}
}

func TestRegisterStandardRouteMetadataWithDocsSwaggerPublishesCanonicalRouteSets(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterStandardRouteMetadataWithDocsSwagger([]string{"/v1/examples"}, func(outDir string) []swaggerparams.RouteConfig {
				if outDir != "docs" {
					t.Fatalf("swagger output dir = %q, want %q", outDir, "docs")
				}
				return []swaggerparams.RouteConfig{{
					Name:        "SwaggerDoc",
					Method:      http.MethodGet,
					Path:        "/swagger/doc.json",
					PackageName: "httpapi",
					OutputPath:  "docs/swagger_doc.gen.go",
					Doc: swaggerparams.RouteDoc{
						Tag:          "example",
						Summary:      "Swagger doc",
						ResponseType: "map[string]string",
					},
				}}
			})
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if len(routeSets) != 2 {
		t.Fatalf("route set count = %d, want 2", len(routeSets))
	}
	if routeSets[0].Name != "route-metadata" {
		t.Fatalf("first route set name = %q, want route-metadata", routeSets[0].Name)
	}
	if routeSets[1].Name != "swagger-route-metadata" {
		t.Fatalf("second route set name = %q, want swagger-route-metadata", routeSets[1].Name)
	}
}

func TestRegisterStandardPublishedRouteMetadataPublishesCanonicalRouteSets(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterStandardPublishedRouteMetadata([]string{"/v1/examples"})
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if len(routeSets) != 1 {
		t.Fatalf("route set count = %d, want 1", len(routeSets))
	}
	if routeSets[0].Name != "route-metadata" {
		t.Fatalf("first route set name = %q, want route-metadata", routeSets[0].Name)
	}
}

func TestRegisterStandardPublishedRouteMetadataWithDocsSwaggerPublishesCanonicalRouteSets(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterStandardPublishedRouteMetadata([]string{"/v1/examples"}, func(outDir string) []swaggerparams.RouteConfig {
				if outDir != "docs" {
					t.Fatalf("swagger output dir = %q, want %q", outDir, "docs")
				}
				return []swaggerparams.RouteConfig{{
					Name:        "SwaggerDoc",
					Method:      http.MethodGet,
					Path:        "/swagger/doc.json",
					PackageName: "httpapi",
					OutputPath:  "docs/swagger_doc.gen.go",
					Doc: swaggerparams.RouteDoc{
						Tag:          "example",
						Summary:      "Swagger doc",
						ResponseType: "map[string]string",
					},
				}}
			})
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if len(routeSets) != 2 {
		t.Fatalf("route set count = %d, want 2", len(routeSets))
	}
	if routeSets[0].Name != "route-metadata" {
		t.Fatalf("first route set name = %q, want route-metadata", routeSets[0].Name)
	}
	if routeSets[1].Name != "swagger-route-metadata" {
		t.Fatalf("second route set name = %q, want swagger-route-metadata", routeSets[1].Name)
	}
}

func TestRegisterStandardRouteRuntimeWithSwaggerPublishesCanonicalRouteSets(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterStandardRouteRuntimeWithSwagger(
				"custom-endpoints",
				"example",
				func(context.Context) error { return nil },
				[]string{"/v1/examples:ping"},
				[]string{"/swagger/"},
			)
		},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if got := len(routeSets); got != 2 {
		t.Fatalf("route sets length = %d, want 2", got)
	}
	if routeSets[0].Name != "custom-endpoints" {
		t.Fatalf("first route set name = %q, want %q", routeSets[0].Name, "custom-endpoints")
	}
	if routeSets[1].Name != "swagger-route-metadata" {
		t.Fatalf("second route set name = %q, want %q", routeSets[1].Name, "swagger-route-metadata")
	}
}

func TestRegisterHookBindingsPublishesAllHooks(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterHookBindings(
				NamedHook{Name: "product.before_create", Hook: testBeforeCreateHook{Name: "before_create"}},
				NamedHook{Name: "product.after_patch", Hook: testAfterPatchHook{}},
			)
		},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	bindings := app.HookBindings("example")
	if got := len(bindings); got != 2 {
		t.Fatalf("hook bindings length = %d, want 2", got)
	}
	if bindings[0].Name != "product.before_create" {
		t.Fatalf("first hook name = %q", bindings[0].Name)
	}
	if bindings[1].Name != "product.after_patch" {
		t.Fatalf("second hook name = %q", bindings[1].Name)
	}
}

func TestStandardCRUDHookNamesReturnsSelectedPhases(t *testing.T) {
	names := StandardCRUDHookNames("product", CRUDBeforeCreate, CRUDAfterPatch)
	if names.BeforeCreate != "product.before_create" {
		t.Fatalf("before create = %q", names.BeforeCreate)
	}
	if names.AfterPatch != "product.after_patch" {
		t.Fatalf("after patch = %q", names.AfterPatch)
	}
	if names.BeforeUpdate != "" || names.BusinessRule != "" {
		t.Fatalf("unexpected extra names: %+v", names)
	}
}

func TestRegisterStandardCRUDHookBindingsPublishesCanonicalNames(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterStandardCRUDHookBindings("product", testBeforeCreateHook{Name: "before_create"}, CRUDBeforeCreate, CRUDBeforeUpdate)
		},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	bindings := app.HookBindings("example")
	if got := len(bindings); got != 2 {
		t.Fatalf("hook bindings length = %d, want 2", got)
	}
	if bindings[0].Name != "product.before_create" || bindings[1].Name != "product.before_update" {
		t.Fatalf("hook bindings = %+v", bindings)
	}
}

func TestRegisterStandardRouteRuntimeWithSwaggerAndDefaultReadinessPublishesCanonicalRouteSets(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterStandardRouteRuntimeWithSwaggerAndDefaultReadiness(
				"custom-endpoints",
				[]string{"/v1/examples:ping"},
				[]string{"/swagger/"},
			)
		},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if got := len(routeSets); got != 2 {
		t.Fatalf("route sets length = %d, want 2", got)
	}
	if routeSets[0].Name != "custom-endpoints" {
		t.Fatalf("first route set name = %q, want %q", routeSets[0].Name, "custom-endpoints")
	}
	if routeSets[1].Name != "swagger-route-metadata" {
		t.Fatalf("second route set name = %q, want %q", routeSets[1].Name, "swagger-route-metadata")
	}
}

func TestRegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadinessPublishesCanonicalRouteSets(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterStandardRouteRuntimeWithDocsSwaggerAndDefaultReadiness(
				"custom-endpoints",
				[]string{"/v1/examples:ping"},
				func(outDir string) []swaggerparams.RouteConfig {
					if outDir != "docs" {
						t.Fatalf("swagger output dir = %q, want %q", outDir, "docs")
					}
					return []swaggerparams.RouteConfig{{
						Name:        "SwaggerDoc",
						Method:      http.MethodGet,
						Path:        "/swagger/doc.json",
						PackageName: "httpapi",
						OutputPath:  "docs/swagger_doc.gen.go",
						Doc: swaggerparams.RouteDoc{
							Tag:          "example",
							Summary:      "Swagger doc",
							ResponseType: "map[string]string",
						},
					}}
				},
			)
		},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if got := len(routeSets); got != 2 {
		t.Fatalf("route sets length = %d, want 2", got)
	}
	if routeSets[0].Name != "custom-endpoints" {
		t.Fatalf("first route set name = %q, want %q", routeSets[0].Name, "custom-endpoints")
	}
	if routeSets[1].Name != "swagger-route-metadata" {
		t.Fatalf("second route set name = %q, want %q", routeSets[1].Name, "swagger-route-metadata")
	}
}

func TestRegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadinessPublishesCanonicalRouteSets(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterStandardPublishedRouteRuntimeWithDocsSwaggerAndDefaultReadiness(
				[]string{"/v1/examples:ping"},
				func(outDir string) []swaggerparams.RouteConfig {
					if outDir != "docs" {
						t.Fatalf("swagger output dir = %q, want %q", outDir, "docs")
					}
					return []swaggerparams.RouteConfig{{
						Name:        "SwaggerDoc",
						Method:      http.MethodGet,
						Path:        "/swagger/doc.json",
						PackageName: "httpapi",
						OutputPath:  "docs/swagger_doc.gen.go",
						Doc: swaggerparams.RouteDoc{
							Tag:          "example",
							Summary:      "Swagger doc",
							ResponseType: "map[string]string",
						},
					}}
				},
			)
		},
	}

	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if got := len(routeSets); got != 2 {
		t.Fatalf("route sets length = %d, want 2", got)
	}
	if routeSets[0].Name != "example" {
		t.Fatalf("first route set name = %q, want %q", routeSets[0].Name, "example")
	}
	if routeSets[1].Name != "swagger-route-metadata" {
		t.Fatalf("second route set name = %q, want %q", routeSets[1].Name, "swagger-route-metadata")
	}
}

func TestApplyRegisteredCRUDHooksWrapsAfterPatchAndPreservesOriginal(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	calls := []string{}
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterHookBinding("product.after_patch", testAfterPatchHook{calls: &calls})
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}

	cfg := baseusecase.DomainCRUDConfig[testEntity, string, testCreateRequest, testUpdateRequest, testPatchRequest, testResponse]{
		AfterPatch: func(_ context.Context, entity *testEntity, fields []string) error {
			calls = append(calls, "original")
			entity.Name = entity.Name + "-original"
			return nil
		},
	}
	if err := ApplyRegisteredCRUDHooks(app, "example", &cfg, RegisteredCRUDHookNames{
		AfterPatch: "product.after_patch",
	}); err != nil {
		t.Fatalf("apply registered CRUD hooks: %v", err)
	}

	entity := &testEntity{Name: "patched"}
	if err := cfg.AfterPatch(context.Background(), entity, []string{"name"}); err != nil {
		t.Fatalf("after patch hook: %v", err)
	}
	if got, want := calls, []string{"original", "registered"}; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("call order = %#v, want %#v", got, want)
	}
	if entity.Name != "patched-original-registered" {
		t.Fatalf("entity name = %q, want %q", entity.Name, "patched-original-registered")
	}
}

func TestApplyRegisteredCRUDHooksRejectsMissingBinding(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	cfg := baseusecase.DomainCRUDConfig[testEntity, string, testCreateRequest, testUpdateRequest, testPatchRequest, testResponse]{}

	err := ApplyRegisteredCRUDHooks(app, "example", &cfg, RegisteredCRUDHookNames{
		BeforeCreate: "missing",
	})
	if err == nil {
		t.Fatalf("expected missing binding error")
	}
}

func TestNewRegisteredDomainCRUDUseCaseBuildsUseCaseWithRegisteredHooks(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterHookBinding("product.before_create", testCreateRequestHook{})
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}

	repo := newTestCRUDRepository()
	usecasePort, err := NewRegisteredDomainCRUDUseCase(app, "example", baseusecase.DomainCRUDConfig[testEntity, string, testCreateRequest, testUpdateRequest, testPatchRequest, testResponse]{
		Repo: repo,
		Create: func(_ context.Context, req testCreateRequest) (*testEntity, error) {
			return &testEntity{Name: req.Name}, nil
		},
		Update: func(_ context.Context, entity *testEntity, req testUpdateRequest) error {
			entity.Name = req.Name
			return nil
		},
		Patch: func(_ context.Context, entity *testEntity, req testPatchRequest) error {
			entity.Name = req.Name
			return nil
		},
		Response: func(_ context.Context, entity *testEntity) testResponse {
			return testResponse{Name: entity.Name}
		},
		BeforeAdd: func(entity *testEntity) error {
			entity.ID = "created"
			return nil
		},
		Public: true,
	}, RegisteredCRUDHookNames{
		BeforeCreate: "product.before_create",
	})
	if err != nil {
		t.Fatalf("new registered domain CRUD usecase: %v", err)
	}

	if _, err := usecasePort.Create(context.Background(), testCreateRequest{}); err == nil {
		t.Fatalf("expected registered hook to reject blank create request")
	}

	resp, err := usecasePort.Create(context.Background(), testCreateRequest{Name: "valid"})
	if err != nil {
		t.Fatalf("create with valid request: %v", err)
	}
	if resp == nil || resp.Name != "valid" {
		t.Fatalf("unexpected response: %#v", resp)
	}
}

func TestNewRegisteredPublicMappedStringIDAuditDomainCRUDUseCaseWithHooksBuildsUseCaseWithRegisteredHooks(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterHookBinding("product.before_create", testCreateRequestHook{})
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}

	repo := newTestCRUDRepository()
	usecasePort, err := NewRegisteredPublicMappedStringIDAuditDomainCRUDUseCaseWithHooks(app, "example", baseusecase.PublicMappedDomainCRUDConfig[testEntity, string, testCreateRequest, testUpdateRequest, testPatchRequest, testResponse]{
		Repo:         repo,
		CreateMapper: func(req testCreateRequest) *testEntity { return &testEntity{Name: req.Name} },
		UpdateMapper: func(entity *testEntity, req testUpdateRequest) { entity.Name = req.Name },
		PatchMapper:  func(entity *testEntity, req testPatchRequest) { entity.Name = req.Name },
		ToResponse:   func(entity *testEntity) testResponse { return testResponse{Name: entity.Name} },
		BeforeAdd: func(entity *testEntity) error {
			entity.ID = "created"
			return nil
		},
	}, RegisteredCRUDHookNames{
		BeforeCreate: "product.before_create",
	})
	if err != nil {
		t.Fatalf("new registered public mapped CRUD usecase: %v", err)
	}

	if _, err := usecasePort.Create(context.Background(), testCreateRequest{}); err == nil {
		t.Fatalf("expected registered hook to reject blank create request")
	}

	resp, err := usecasePort.Create(context.Background(), testCreateRequest{Name: "valid"})
	if err != nil {
		t.Fatalf("create with valid request: %v", err)
	}
	if resp == nil || resp.Name != "valid" {
		t.Fatalf("unexpected response: %#v", resp)
	}
}

func TestAppRegisterHookBindingRejectsOutOfBandRegistration(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	if err := app.RegisterHookBinding("product.before_create", struct{}{}); err == nil {
		t.Fatalf("expected out-of-band hook registration error")
	}
}

func TestAppRegisterRouteSetRejectsOutOfBandRegistration(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	if err := app.RegisterRouteSet("custom-endpoints", []string{"/v1/examples:ping"}); err == nil {
		t.Fatalf("expected out-of-band route set registration error")
	}
}

func TestAppRegisterRouteMetadataRejectsOutOfBandRegistration(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	if err := app.RegisterRouteMetadata([]string{"/v1/examples"}, nil); err == nil {
		t.Fatalf("expected out-of-band route metadata registration error")
	}
}

func TestAppRegisterRouteMetadataRequiresAtLeastOneSurface(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteMetadata(nil, nil)
		},
	}
	if err := app.Register(module); err == nil {
		t.Fatalf("expected empty route metadata registration error")
	}
}

func TestAppRegisterStoresRouteMetadataSurfaces(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteMetadata(
				[]string{"/v1/examples"},
				[]swaggerparams.RouteConfig{{
					Name:        "ExamplesList",
					Method:      http.MethodGet,
					Path:        "/v1/examples",
					PackageName: "httpapi",
					OutputPath:  "internal/api/httpapi/examples.swagger.gen.go",
					Doc: swaggerparams.RouteDoc{
						Tag:          "example",
						Summary:      "List examples",
						ResponseType: "map[string]any",
					},
				}},
			)
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if got := len(routeSets); got != 2 {
		t.Fatalf("route sets length = %d, want 2", got)
	}
	if routeSets[0].Name != "route-metadata" {
		t.Fatalf("first route set name = %q, want %q", routeSets[0].Name, "route-metadata")
	}
	if routeSets[1].Name != "swagger-route-metadata" {
		t.Fatalf("second route set name = %q, want %q", routeSets[1].Name, "swagger-route-metadata")
	}
}

func TestAppRegisterAllowsMatchingRouteAndSwaggerMetadataSurfaces(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteMetadata(
				[]httpx.RouteDef[struct{}]{
					{
						Name:   "ExamplePing",
						Method: http.MethodPost,
						Path:   "/v1/example:ping",
						Handler: func(struct{}) gin.HandlerFunc {
							return func(c *gin.Context) { httpx.WriteOK(c, gin.H{"status": "ok"}) }
						},
						Doc: swaggerparams.RouteDoc{
							Tag:          "example",
							Summary:      "Ping example",
							ResponseType: "map[string]string",
						},
					},
				},
				[]swaggerparams.RouteConfig{{
					Name:        "ExamplePing",
					Method:      http.MethodPost,
					Path:        "/v1/example:ping",
					PackageName: "httpapi",
					OutputPath:  "internal/api/httpapi/example.swagger.gen.go",
					Doc: swaggerparams.RouteDoc{
						Tag:          "example",
						Summary:      "Ping example",
						ResponseType: "map[string]string",
					},
				}},
			)
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	routeSets := app.RouteSets("example")
	if got := len(routeSets); got != 2 {
		t.Fatalf("route sets length = %d, want 2", got)
	}
}

func TestAppRegisterHTTPHandlerRejectsOutOfBandRegistration(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	if err := app.RegisterHTTPHandler("router", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})); err == nil {
		t.Fatalf("expected out-of-band HTTP handler registration error")
	}
}

func TestAppRegisterRejectsDuplicateHookBindingNames(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	err := app.Register(testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			if err := app.RegisterHookBinding("product.before_create", struct{}{}); err != nil {
				return err
			}
			return app.RegisterHookBinding("product.before_create", struct{}{})
		},
	})
	if err == nil {
		t.Fatalf("expected duplicate hook binding error")
	}
}

func TestAppRegisterRejectsDuplicateRouteSetNames(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	err := app.Register(testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			if err := app.RegisterRouteSet("custom-endpoints", []string{"/v1/examples:ping"}); err != nil {
				return err
			}
			return app.RegisterRouteSet("custom-endpoints", []string{"/v1/examples:status"})
		},
	})
	if err == nil {
		t.Fatalf("expected duplicate route set error")
	}
}

func TestAppRegisterRejectsInvalidTypedRouteSet(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	err := app.Register(testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteSet("custom-endpoints", []httpx.RouteDef[struct{}]{
				{
					Name:   "BrokenPing",
					Method: http.MethodGet,
					Path:   "/v1/example:ping",
					Handler: func(struct{}) gin.HandlerFunc {
						return func(*gin.Context) {}
					},
				},
			})
		},
	})
	if err == nil {
		t.Fatalf("expected invalid typed route set error")
	}
}

func TestAppRegisterRejectsCrossModuleTypedRouteCollision(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	first := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteSet("custom-endpoints", []httpx.RouteDef[struct{}]{
				validPingRoute("ExamplePing", "/v1/example:ping"),
			})
		},
	}
	if err := app.Register(first); err != nil {
		t.Fatalf("register first module: %v", err)
	}
	secondResource := validTestResource(func(resource *basemetadata.ResourceDefinition) {
		resource.Name = "other_example"
		resource.TableName = "other_examples"
	})
	err := app.Register(testModule{
		name:       "inventory",
		resources:  []basemetadata.ResourceDefinition{secondResource},
		migrations: fstest.MapFS{"000001_inventory.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteSet("custom-endpoints", []httpx.RouteDef[struct{}]{
				validPingRoute("InventoryPing", "/v1/example:ping"),
			})
		},
	})
	if err == nil {
		t.Fatalf("expected cross-module route collision error")
	}
}

func TestAppRegisterAllowsCrossModuleBaseHealthRouteMetadata(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	first := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteSet("swagger-route-metadata", []httpx.RouteDef[struct{}]{
				httpx.HealthRoute[struct{}](),
			})
		},
	}
	if err := app.Register(first); err != nil {
		t.Fatalf("register first module: %v", err)
	}

	secondResource := validTestResource(func(resource *basemetadata.ResourceDefinition) {
		resource.Name = "other_example"
		resource.TableName = "other_examples"
	})
	err := app.Register(testModule{
		name:       "inventory",
		resources:  []basemetadata.ResourceDefinition{secondResource},
		migrations: fstest.MapFS{"000001_inventory.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteSet("swagger-route-metadata", []httpx.RouteDef[struct{}]{
				httpx.HealthRoute[struct{}](),
			})
		},
	})
	if err != nil {
		t.Fatalf("register co-hosted module health metadata: %v", err)
	}
}

func TestAppRegisterRejectsHTTPHandlerWhenRouteSetsExist(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	first := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteSet("custom-endpoints", []httpx.RouteDef[struct{}]{
				validPingRoute("ExamplePing", "/v1/example:ping"),
			})
		},
	}
	if err := app.Register(first); err != nil {
		t.Fatalf("register first module: %v", err)
	}
	err := app.Register(testModule{
		name: "payment",
		resources: []basemetadata.ResourceDefinition{validTestResource(func(resource *basemetadata.ResourceDefinition) {
			resource.Name, resource.TableName = "payments", "payments"
		})},
		migrations: fstest.MapFS{"000001_payment.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterHTTPHandler("router", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		},
	})
	if err == nil {
		t.Fatalf("expected HTTP handler conflict with route metadata")
	}
}

func TestAppRegisterRejectsConflictingRouteRuntimeConfigs(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	first := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteRuntime("custom-endpoints", RouteRuntimeConfig{
				Health:     true,
				AccessLogs: true,
			}, []httpx.RouteDef[struct{}]{
				validPingRoute("ExamplePing", "/v1/example:ping"),
			})
		},
	}
	if err := app.Register(first); err != nil {
		t.Fatalf("register first module: %v", err)
	}
	secondResource := validTestResource(func(resource *basemetadata.ResourceDefinition) {
		resource.Name = "other_example"
		resource.TableName = "other_examples"
	})
	err := app.Register(testModule{
		name:       "inventory",
		resources:  []basemetadata.ResourceDefinition{secondResource},
		migrations: fstest.MapFS{"000001_inventory.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteRuntime("custom-endpoints", RouteRuntimeConfig{
				Health:     true,
				AccessLogs: false,
			}, []httpx.RouteDef[struct{}]{
				validPingRoute("InventoryPing", "/v1/inventory:ping"),
			})
		},
	})
	if err == nil {
		t.Fatalf("expected conflicting route runtime config error")
	}
}

func TestAppRegisterAllowsMatchingRouteRuntimeConfigs(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	cfg := RouteRuntimeConfig{
		Health:     true,
		AccessLogs: true,
	}
	first := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteRuntime("custom-endpoints", cfg, []httpx.RouteDef[struct{}]{
				validPingRoute("ExamplePing", "/v1/example:ping"),
			})
		},
	}
	if err := app.Register(first); err != nil {
		t.Fatalf("register first module: %v", err)
	}
	secondResource := validTestResource(func(resource *basemetadata.ResourceDefinition) {
		resource.Name = "other_example"
		resource.TableName = "other_examples"
	})
	if err := app.Register(testModule{
		name:       "inventory",
		resources:  []basemetadata.ResourceDefinition{secondResource},
		migrations: fstest.MapFS{"000001_inventory.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteRuntime("custom-endpoints", cfg, []httpx.RouteDef[struct{}]{
				validPingRoute("InventoryPing", "/v1/inventory:ping"),
			})
		},
	}); err != nil {
		t.Fatalf("register second module with matching route runtime: %v", err)
	}
}

func TestAppRegisterAllowsComplementaryRouteRuntimeReadinessChecks(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	firstCfg := RouteRuntimeConfig{
		Health: true,
		Readiness: map[string]HealthCheck{
			"example": func(context.Context) error { return nil },
		},
	}
	first := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteRuntime("custom-endpoints", firstCfg, []httpx.RouteDef[struct{}]{
				validPingRoute("ExamplePing", "/v1/example:ping"),
			})
		},
	}
	if err := app.Register(first); err != nil {
		t.Fatalf("register first module: %v", err)
	}
	secondResource := validTestResource(func(resource *basemetadata.ResourceDefinition) {
		resource.Name = "inventory_example"
		resource.TableName = "inventory_examples"
	})
	secondCfg := RouteRuntimeConfig{
		Health: true,
		Readiness: map[string]HealthCheck{
			"inventory": func(context.Context) error { return nil },
		},
	}
	if err := app.Register(testModule{
		name:       "inventory",
		resources:  []basemetadata.ResourceDefinition{secondResource},
		migrations: fstest.MapFS{"000001_inventory.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteRuntime("custom-endpoints", secondCfg, []httpx.RouteDef[struct{}]{
				validPingRoute("InventoryPing", "/v1/inventory:ping"),
			})
		},
	}); err != nil {
		t.Fatalf("register second module with complementary readiness: %v", err)
	}
	merged, ok := app.registeredRouteRuntimeConfig()
	if !ok {
		t.Fatal("expected merged route runtime config")
	}
	if len(merged.Readiness) != 2 {
		t.Fatalf("merged readiness checks = %d, want 2", len(merged.Readiness))
	}
	if _, ok := merged.Readiness["example"]; !ok {
		t.Fatal("merged readiness missing example check")
	}
	if _, ok := merged.Readiness["inventory"]; !ok {
		t.Fatal("merged readiness missing inventory check")
	}
}

func TestAppRegisterRejectsDuplicateRouteRuntimeReadinessCheckNames(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	cfg := RouteRuntimeConfig{
		Health: true,
		Readiness: map[string]HealthCheck{
			"shared": func(context.Context) error { return nil },
		},
	}
	first := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteRuntime("custom-endpoints", cfg, []httpx.RouteDef[struct{}]{
				validPingRoute("ExamplePing", "/v1/example:ping"),
			})
		},
	}
	if err := app.Register(first); err != nil {
		t.Fatalf("register first module: %v", err)
	}
	secondResource := validTestResource(func(resource *basemetadata.ResourceDefinition) {
		resource.Name = "inventory_example"
		resource.TableName = "inventory_examples"
	})
	err := app.Register(testModule{
		name:       "inventory",
		resources:  []basemetadata.ResourceDefinition{secondResource},
		migrations: fstest.MapFS{"000001_inventory.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteRuntime("custom-endpoints", cfg, []httpx.RouteDef[struct{}]{
				validPingRoute("InventoryPing", "/v1/inventory:ping"),
			})
		},
	})
	if err == nil {
		t.Fatalf("expected duplicate readiness check conflict")
	}
}

func TestAppRegisterRejectsInvalidModule(t *testing.T) {
	app := NewApp(Config{})
	if err := app.Register(testModule{}); err == nil {
		t.Fatalf("expected missing module name error")
	}
	if err := app.Register(testModule{name: "invalid", resources: []basemetadata.ResourceDefinition{}}); err == nil {
		t.Fatalf("expected missing migrations error")
	}
	if err := app.Register(testModule{name: "invalid", resources: []basemetadata.ResourceDefinition{{Name: "broken"}}, migrations: fstest.MapFS{}}); err == nil {
		t.Fatalf("expected invalid resource error")
	}
}

func TestAppRegisterRejectsCrossModuleResourceNameCollision(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	if err := app.Register(testModule{
		name:       "catalog",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_catalog.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}); err != nil {
		t.Fatalf("register first module: %v", err)
	}
	conflict := validTestResource(func(resource *basemetadata.ResourceDefinition) {
		resource.TableName = "other_examples"
	})
	err := app.Register(testModule{
		name:       "inventory",
		resources:  []basemetadata.ResourceDefinition{conflict},
		migrations: fstest.MapFS{"000001_inventory.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	})
	if err == nil {
		t.Fatalf("expected duplicate resource name error")
	}
}

func TestAppRegisterRejectsCrossModuleResourceTableCollision(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	if err := app.Register(testModule{
		name:       "catalog",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_catalog.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	}); err != nil {
		t.Fatalf("register first module: %v", err)
	}
	conflict := validTestResource(func(resource *basemetadata.ResourceDefinition) {
		resource.Name = "other_example"
	})
	err := app.Register(testModule{
		name:       "inventory",
		resources:  []basemetadata.ResourceDefinition{conflict},
		migrations: fstest.MapFS{"000001_inventory.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
	})
	if err == nil {
		t.Fatalf("expected duplicate resource table error")
	}
}

func TestAppRunRequiresConfiguredHTTPServer(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	if err := app.Run(); err == nil {
		t.Fatalf("expected missing HTTP server error")
	}
}

func TestAppUseHTTPServerRejectsNilServer(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	if err := app.UseHTTPServer(nil, time.Second); err == nil {
		t.Fatalf("expected nil HTTP server error")
	}
}

func TestAppUseHTTPServerStoresRuntime(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	server := &http.Server{Addr: "127.0.0.1:0", Handler: http.NewServeMux()}
	if err := app.UseHTTPServer(server, time.Second); err != nil {
		t.Fatalf("use HTTP server: %v", err)
	}
	if app.server != server {
		t.Fatalf("server was not stored on app")
	}
	if app.shutdownTimeout != time.Second {
		t.Fatalf("shutdown timeout = %s, want %s", app.shutdownTimeout, time.Second)
	}
}

func TestAppUseRegisteredHTTPServerBuildsServerFromRegisteredRoutes(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteRuntime("custom-endpoints", RouteRuntimeConfig{
				Health:         true,
				EnableSecurity: true,
				AccessLogs:     true,
				Readiness: map[string]HealthCheck{
					"example": func(context.Context) error { return nil },
				},
			}, []httpx.RouteDef[struct{}]{
				{
					Name:   "ExamplePing",
					Method: http.MethodGet,
					Path:   "/v1/example:ping",
					Handler: func(struct{}) gin.HandlerFunc {
						return func(c *gin.Context) {
							httpx.WriteOK(c, gin.H{"status": "ok"})
						}
					},
					Doc: swaggerparams.RouteDoc{
						Tag:          "example",
						Summary:      "Ping example",
						ResponseType: "map[string]string",
					},
				},
			})
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	cfg := httpx.ServerConfig{
		Addr:            "127.0.0.1:0",
		ReadTimeout:     time.Second,
		WriteTimeout:    time.Second,
		IdleTimeout:     time.Second,
		ShutdownTimeout: time.Second,
		MaxBodyBytes:    1024,
		MaxHeaderBytes:  1024,
	}
	if err := app.UseRegisteredHTTPServer(cfg); err != nil {
		t.Fatalf("use registered HTTP server: %v", err)
	}
	if app.server == nil {
		t.Fatalf("expected server to be assembled")
	}
	if app.server.Handler == nil {
		t.Fatalf("expected assembled server handler")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	app.server.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestAppUseRegisteredHTTPServerBuildsServerFromMultipleModuleReadinessChecks(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	first := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteRuntime("custom-endpoints", RouteRuntimeConfig{
				Health:         true,
				EnableSecurity: true,
				AccessLogs:     true,
				Readiness: map[string]HealthCheck{
					"example": func(context.Context) error { return nil },
				},
			}, []httpx.RouteDef[struct{}]{
				validPingRoute("ExamplePing", "/v1/example:ping"),
			})
		},
	}
	if err := app.Register(first); err != nil {
		t.Fatalf("register first module: %v", err)
	}
	secondResource := validTestResource(func(resource *basemetadata.ResourceDefinition) {
		resource.Name = "inventory_example"
		resource.TableName = "inventory_examples"
	})
	if err := app.Register(testModule{
		name:       "inventory",
		resources:  []basemetadata.ResourceDefinition{secondResource},
		migrations: fstest.MapFS{"000001_inventory.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteRuntime("custom-endpoints", RouteRuntimeConfig{
				Health:         true,
				EnableSecurity: true,
				AccessLogs:     true,
				Readiness: map[string]HealthCheck{
					"inventory": func(context.Context) error { return nil },
				},
			}, []httpx.RouteDef[struct{}]{
				validPingRoute("InventoryPing", "/v1/inventory:ping"),
			})
		},
	}); err != nil {
		t.Fatalf("register second module: %v", err)
	}
	cfg := httpx.ServerConfig{
		Addr:            "127.0.0.1:0",
		ReadTimeout:     time.Second,
		WriteTimeout:    time.Second,
		IdleTimeout:     time.Second,
		ShutdownTimeout: time.Second,
		MaxBodyBytes:    1024,
		MaxHeaderBytes:  1024,
	}
	if err := app.UseRegisteredHTTPServer(cfg); err != nil {
		t.Fatalf("use registered HTTP server: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	app.server.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "example") || !strings.Contains(body, "inventory") {
		t.Fatalf("readyz body missing merged checks: %s", body)
	}
}

func TestAppUseRegisteredHTTPServerRejectsMissingRoutes(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	cfg := httpx.ServerConfig{
		Addr:            "127.0.0.1:0",
		ReadTimeout:     time.Second,
		WriteTimeout:    time.Second,
		IdleTimeout:     time.Second,
		ShutdownTimeout: time.Second,
		MaxBodyBytes:    1024,
		MaxHeaderBytes:  1024,
	}
	if err := app.UseRegisteredHTTPServer(cfg); err == nil {
		t.Fatalf("expected missing registered route runtime error")
	}
}

func TestAppHTTPHandlerUsesBaseHealthFallback(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	if app.HTTPHandler() == nil {
		t.Fatalf("HTTP handler is nil")
	}
}

func TestAppHTTPHandlerBuildsRegisteredZeroDependencyRoutes(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	module := testModule{
		name:       "example",
		resources:  []basemetadata.ResourceDefinition{validTestResource()},
		migrations: fstest.MapFS{"000001_create_examples.up.sql": &fstest.MapFile{Data: []byte("-- migration")}},
		register: func(app *App) error {
			return app.RegisterRouteSet("custom-endpoints", []httpx.RouteDef[struct{}]{
				{
					Name:   "ExamplePing",
					Method: http.MethodGet,
					Path:   "/v1/example:ping",
					Handler: func(struct{}) gin.HandlerFunc {
						return func(c *gin.Context) {
							httpx.WriteOK(c, gin.H{"status": "ok"})
						}
					},
					Doc: swaggerparams.RouteDoc{
						Tag:          "example",
						Summary:      "Ping example",
						ResponseType: "map[string]string",
					},
				},
			})
		},
	}
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	handler := app.HTTPHandler()
	if handler == nil {
		t.Fatalf("HTTP handler is nil")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/example:ping", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestAppHTTPHandlerUsesAttachedServerHandler(t *testing.T) {
	app := NewApp(Config{Name: "test"})
	handler := http.NewServeMux()
	server := &http.Server{Addr: "127.0.0.1:0", Handler: handler}
	if err := app.UseHTTPServer(server, time.Second); err != nil {
		t.Fatalf("use HTTP server: %v", err)
	}
	if app.HTTPHandler() != handler {
		t.Fatalf("HTTP handler did not return attached server handler")
	}
}

func TestRunModuleRuntimeRejectsNilModule(t *testing.T) {
	if err := RunModuleRuntime[struct{}](nil, &httpx.Runtime[struct{}]{}); err == nil {
		t.Fatalf("expected nil module error")
	}
}

func TestRunModuleRuntimeRejectsNilRuntime(t *testing.T) {
	module := testModule{
		name:       "test",
		migrations: fstest.MapFS{"000001_test.up.sql": &fstest.MapFile{Data: []byte("-- test")}},
	}
	if err := RunModuleRuntime[struct{}](module, nil); err == nil {
		t.Fatalf("expected nil runtime error")
	}
}

func TestRunModuleRuntimeRejectsRuntimeWithoutServer(t *testing.T) {
	module := testModule{
		name:       "test",
		migrations: fstest.MapFS{"000001_test.up.sql": &fstest.MapFile{Data: []byte("-- test")}},
	}
	if err := RunModuleRuntime(module, &httpx.Runtime[struct{}]{}); err == nil {
		t.Fatalf("expected missing server error")
	}
}

func TestRunModuleRuntimeUsesRegisteredAppFromRuntime(t *testing.T) {
	registerCalls := 0
	module := testModule{
		name:       "test",
		migrations: fstest.MapFS{"000001_test.up.sql": &fstest.MapFile{Data: []byte("-- test")}},
		register: func(*App) error {
			registerCalls++
			if registerCalls > 1 {
				t.Fatalf("module register called %d times, want 1", registerCalls)
			}
			return nil
		},
	}
	app := NewApp(Config{Name: "test"})
	if err := app.Register(module); err != nil {
		t.Fatalf("register module: %v", err)
	}
	err := RunModuleRuntime(module, &httpx.Runtime[struct{}]{
		Registration: app,
	})
	if err == nil {
		t.Fatalf("expected missing server error")
	}
	if err.Error() != "http server is required" {
		t.Fatalf("error = %q, want %q", err.Error(), "http server is required")
	}
	if registerCalls != 1 {
		t.Fatalf("register calls = %d, want 1", registerCalls)
	}
}

type testModule struct {
	name       string
	resources  []basemetadata.ResourceDefinition
	migrations fs.FS
	register   func(*App) error
}

type operationalTestModule struct {
	testModule
	descriptor moduleops.Descriptor
}

func (m operationalTestModule) OperationalDescriptor() moduleops.Descriptor {
	return m.descriptor
}

func (m testModule) Name() string {
	return m.name
}

func (m testModule) Resources() []basemetadata.ResourceDefinition {
	return m.resources
}

func (m testModule) Register(app *App) error {
	if m.register != nil {
		return m.register(app)
	}
	return nil
}

func (m testModule) Migrations() fs.FS {
	return m.migrations
}

func validTestResource(opts ...func(*basemetadata.ResourceDefinition)) basemetadata.ResourceDefinition {
	resource := basemetadata.ResourceDefinition{
		Name:       "example",
		TableName:  "examples",
		PrimaryKey: "id",
		Fields: map[string]basemetadata.FieldDefinition{
			"id": {
				Name:         "id",
				JSONName:     "id",
				DBColumn:     "id",
				DataType:     basemetadata.STRING,
				Responseable: true,
				Selectable:   true,
			},
			"name": {
				Name:         "name",
				JSONName:     "name",
				DBColumn:     "name",
				DataType:     basemetadata.STRING,
				Requestable:  true,
				Responseable: true,
				Creatable:    true,
				Updatable:    true,
				Patchable:    true,
				Filterable:   true,
				Sortable:     true,
				Selectable:   true,
				Required:     true,
			},
		},
	}
	for _, opt := range opts {
		opt(&resource)
	}
	return resource
}

type testBeforeCreateHook struct {
	Name string
}

type testCreateRequest struct {
	Name string
}

type testUpdateRequest struct {
	Name string
}

type testPatchRequest struct {
	Name string
}

type testEntity struct {
	ID        string
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type testResponse struct {
	Name string
}

type testCreateRequestHook struct{}

func (testCreateRequestHook) BeforeCreate(_ context.Context, req testCreateRequest) error {
	if req.Name == "" {
		return errors.New("name is required")
	}
	return nil
}

type testAfterPatchHook struct {
	calls *[]string
}

func (h testAfterPatchHook) AfterPatch(_ context.Context, entity *testEntity, _ []string) error {
	if h.calls != nil {
		*h.calls = append(*h.calls, "registered")
	}
	entity.Name = entity.Name + "-registered"
	return nil
}

type testCRUDRepository struct {
	items map[string]testEntity
}

func newTestCRUDRepository() *testCRUDRepository {
	return &testCRUDRepository{items: map[string]testEntity{}}
}

func (r *testCRUDRepository) Create(_ context.Context, entity *testEntity) error {
	r.items[entity.ID] = *entity
	return nil
}

func (r *testCRUDRepository) GetByID(_ context.Context, id string) (*testEntity, error) {
	entity, ok := r.items[id]
	if !ok {
		return nil, nil
	}
	copy := entity
	return &copy, nil
}

func (r *testCRUDRepository) GetOne(context.Context, query.Query[string]) (*testEntity, error) {
	return nil, nil
}

func (r *testCRUDRepository) List(context.Context, query.Query[string]) ([]testEntity, error) {
	return nil, nil
}

func (r *testCRUDRepository) Count(context.Context, query.Query[string]) (int64, error) {
	return 0, nil
}

func (r *testCRUDRepository) Update(_ context.Context, entity *testEntity) error {
	r.items[entity.ID] = *entity
	return nil
}

func (r *testCRUDRepository) Patch(_ context.Context, entity *testEntity, _ []string) error {
	r.items[entity.ID] = *entity
	return nil
}

func (r *testCRUDRepository) Delete(_ context.Context, id string) error {
	delete(r.items, id)
	return nil
}

func validPingRoute(name string, path string) httpx.RouteDef[struct{}] {
	return httpx.RouteDef[struct{}]{
		Name:   name,
		Method: http.MethodGet,
		Path:   path,
		Handler: func(struct{}) gin.HandlerFunc {
			return func(c *gin.Context) {
				httpx.WriteOK(c, gin.H{"status": "ok"})
			}
		},
		Doc: swaggerparams.RouteDoc{
			Tag:          "example",
			Summary:      "Ping example",
			ResponseType: "map[string]string",
		},
	}
}

func TestAppCleanupIsOnceAndReverseOrder(t *testing.T) {
	app := NewApp(Config{Name: "cleanup"})
	var order []int
	app.DeferCleanup(func() { order = append(order, 1) })
	app.DeferCleanup(nil)
	app.DeferCleanup(func() { order = append(order, 2) })
	app.Close()
	app.Close()
	if len(order) != 2 || order[0] != 2 || order[1] != 1 {
		t.Fatalf("cleanup order = %v", order)
	}
}

func TestRuntimeCleanupOnRejectedHandoff(t *testing.T) {
	app := NewApp(Config{Name: "cleanup"})
	calls := 0
	app.DeferCleanup(func() { calls++ })
	runtime := httpx.NewRuntimeWithRegistration(struct{}{}, httpx.ServerConfig{}, http.NotFoundHandler(), app)
	runtime.Server = nil
	if err := RunModuleRuntime[struct{}](nil, runtime); err == nil {
		t.Fatal("expected missing server error")
	}
	runtime.Close()
	if calls != 1 {
		t.Fatalf("cleanup calls = %d", calls)
	}
}

func TestRejectedLogicalRuntimeClosesResources(t *testing.T) {
	app := NewApp(Config{Name: "cleanup"})
	calls := 0
	app.DeferCleanup(func() { calls++ })
	runtime := httpx.NewRuntimeWithRegistration(struct{}{}, httpx.ServerConfig{}, http.NotFoundHandler(), app)
	if _, err := AdaptLogicalRuntime[struct{}](nil, "", nil, runtime, true); err == nil {
		t.Fatal("expected missing module error")
	}
	runtime.Close()
	if calls != 1 {
		t.Fatalf("cleanup calls = %d", calls)
	}
}

func TestRejectedDeploymentPackClosesModulesInReverseOrder(t *testing.T) {
	var order []int
	modules := []LogicalRuntime{
		{Cleanup: func() { order = append(order, 1) }},
		{Cleanup: func() { order = append(order, 2) }},
	}
	if _, err := NewDeploymentPackRuntime(DeploymentPackConfig{}, modules); err == nil {
		t.Fatal("expected invalid deployment configuration")
	}
	if len(order) != 2 || order[0] != 2 || order[1] != 1 {
		t.Fatalf("cleanup order = %v", order)
	}
}
