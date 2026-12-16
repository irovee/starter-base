package base

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/httpx"
)

type deploymentPackTestModule string

func (m deploymentPackTestModule) Name() string                           { return string(m) }
func (deploymentPackTestModule) Resources() []basemetadata.ResourceDefinition { return nil }
func (deploymentPackTestModule) Register(*App) error                      { return nil }
func (deploymentPackTestModule) Migrations() fs.FS                        { return fstest.MapFS{} }

func TestAdaptLogicalRuntimePreservesRegisteredAndRuntimeBackgroundServices(t *testing.T) {
	module := deploymentPackTestModule("alpha")
	app := NewApp(Config{Name: module.Name()})
	registered := httpx.BackgroundServiceFunc{ServiceName: "registered"}
	local := httpx.BackgroundServiceFunc{ServiceName: "runtime"}
	if err := app.UseBackgroundService(registered); err != nil {
		t.Fatal(err)
	}
	runtime := &httpx.Runtime[struct{}]{
		Server:       &http.Server{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})},
		Registration: app,
		Background:   []httpx.BackgroundService{local},
	}

	logical, err := AdaptLogicalRuntime(module, "alpha-api", nil, runtime, true)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(logical.Background), 2; got != want {
		t.Fatalf("background count = %d, want %d", got, want)
	}
	if logical.Background[0].Name() != "registered" || logical.Background[1].Name() != "runtime" {
		t.Fatalf("background order = %q, %q", logical.Background[0].Name(), logical.Background[1].Name())
	}
}

func TestDeploymentPackDispatchesSamePathByLogicalHost(t *testing.T) {
	pack := newTestPack(t, true)
	for host, want := range map[string]string{"alpha.local.com:8090": "alpha", "beta.local.com:8090": "beta"} {
		req := httptest.NewRequest(http.MethodGet, "http://"+host+"/v1/items", nil)
		req.Host = host
		res := httptest.NewRecorder()
		pack.Server.Handler.ServeHTTP(res, req)
		if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != want {
			t.Fatalf("host %s: status=%d body=%q", host, res.Code, res.Body.String())
		}
	}
}

func TestDeploymentPackReadinessFailsWhenOneModuleFails(t *testing.T) {
	pack := newTestPack(t, false)
	req := httptest.NewRequest(http.MethodGet, "http://erp-services/readyz", nil)
	req.Host = "erp-services"
	res := httptest.NewRecorder()
	pack.Server.Handler.ServeHTTP(res, req)
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), `"beta":"not_ready"`) {
		t.Fatalf("missing failed module: %s", res.Body.String())
	}
}

func TestDeploymentPackRejectsUnknownHost(t *testing.T) {
	pack := newTestPack(t, true)
	req := httptest.NewRequest(http.MethodGet, "http://unknown/v1/items", nil)
	req.Host = "unknown"
	res := httptest.NewRecorder()
	pack.Server.Handler.ServeHTTP(res, req)
	if res.Code != http.StatusMisdirectedRequest {
		t.Fatalf("status=%d", res.Code)
	}
}

func TestDeploymentPackAcceptsLogicalHostHintFromLoopback(t *testing.T) {
	pack := newTestPack(t, true)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8090/v1/items", nil)
	req.Host = "127.0.0.1:8090"
	req.Header.Set(DeploymentLogicalHostHeader, "alpha.local.com")
	res := httptest.NewRecorder()

	pack.Server.Handler.ServeHTTP(res, req)

	if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != "alpha" {
		t.Fatalf("status=%d body=%q", res.Code, res.Body.String())
	}
}

func TestDeploymentPackIgnoresLogicalHostHintFromNonLoopback(t *testing.T) {
	pack := newTestPack(t, true)
	req := httptest.NewRequest(http.MethodGet, "http://untrusted.example/v1/items", nil)
	req.Host = "untrusted.example"
	req.Header.Set(DeploymentLogicalHostHeader, "alpha.local.com")
	res := httptest.NewRecorder()

	pack.Server.Handler.ServeHTTP(res, req)

	if res.Code != http.StatusMisdirectedRequest {
		t.Fatalf("status=%d body=%q", res.Code, res.Body.String())
	}
}

func TestDeploymentPackAllowsCanonicalHostRepeatedBySameModule(t *testing.T) {
	serverConfig := httpx.ServerConfig{Addr: ":8090", ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second, MaxBodyBytes: 1024, MaxHeaderBytes: 1024}
	logical := func(name string) LogicalRuntime {
		return LogicalRuntime{
			ServiceName: name,
			Module:      deploymentPackTestModule(name),
			Audience:    name + "-api",
			HostAliases: []string{name, name + ".local.com"},
			Handler:     http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
		}
	}
	if _, err := NewDeploymentPackRuntime(DeploymentPackConfig{Name: "erp-services", HTTP: serverConfig}, []LogicalRuntime{logical("alpha"), logical("beta")}); err != nil {
		t.Fatalf("NewDeploymentPackRuntime() error = %v", err)
	}
}

func TestDeploymentPackRejectsHostSharedAcrossModules(t *testing.T) {
	serverConfig := httpx.ServerConfig{Addr: ":8090", ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second, MaxBodyBytes: 1024, MaxHeaderBytes: 1024}
	logical := func(name string) LogicalRuntime {
		return LogicalRuntime{
			ServiceName: name,
			Module:      deploymentPackTestModule(name),
			Audience:    name + "-api",
			HostAliases: []string{"shared.local.com"},
			Handler:     http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
		}
	}
	if _, err := NewDeploymentPackRuntime(DeploymentPackConfig{Name: "erp-services", HTTP: serverConfig}, []LogicalRuntime{logical("alpha"), logical("beta")}); err == nil {
		t.Fatal("expected cross-module host collision")
	}
}

func TestDeploymentPackServesModuleScopedSwaggerDocuments(t *testing.T) {
	pack := newTestPack(t, true)
	tests := []struct {
		host string
		path string
		want string
	}{
		{host: "alpha.local.com:8090", path: "/swagger/doc.json", want: `"title":"alpha"`},
		{host: "beta.local.com:8090", path: "/swagger/doc.json", want: `"title":"beta"`},
		{host: "erp-services", path: "/swagger/alpha/doc.json", want: `"title":"alpha"`},
		{host: "erp-services", path: "/swagger/beta/doc.json", want: `"title":"beta"`},
	}
	for _, test := range tests {
		req := httptest.NewRequest(http.MethodGet, "http://"+test.host+test.path, nil)
		req.Host = test.host
		res := httptest.NewRecorder()
		pack.Server.Handler.ServeHTTP(res, req)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), test.want) {
			t.Fatalf("host=%s path=%s status=%d body=%q", test.host, test.path, res.Code, res.Body.String())
		}
	}
}

func TestParseDeploymentPackSelection(t *testing.T) {
	selected, err := ParseDeploymentPackSelection("ERP_MODULES", "crm,accounting", []string{"accounting", "crm", "sales"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(selected, ","), "accounting,crm"; got != want {
		t.Fatalf("selection = %q, want %q", got, want)
	}
	if _, err := ParseDeploymentPackSelection("ERP_MODULES", "crm,unknown", []string{"accounting", "crm"}); err == nil {
		t.Fatal("expected unsupported module error")
	}
}

func TestLoadDeploymentPackEnvironmentLoadsSelectedModuleEnvironment(t *testing.T) {
	original := loadDeploymentPackLocalEnv
	t.Cleanup(func() { loadDeploymentPackLocalEnv = original })
	t.Setenv("HTTP_ADDR", ":8128")
	t.Setenv("ERP_MODULES", "erpvendor,crm")

	var loaded []string
	loadDeploymentPackLocalEnv = func(modules ...string) error {
		loaded = append([]string(nil), modules...)
		return nil
	}

	environment, err := LoadDeploymentPackEnvironment(
		"erp-services",
		"ERP_MODULES",
		":8090",
		[]string{"accounting", "crm", "erpvendor"},
	)
	if err != nil {
		t.Fatalf("LoadDeploymentPackEnvironment() error = %v", err)
	}
	if got, want := strings.Join(loaded, ","), "crm,erpvendor"; got != want {
		t.Fatalf("loaded modules = %q, want %q", got, want)
	}
	if got, want := environment.Config.HTTP.Addr, ":8128"; got != want {
		t.Fatalf("HTTP address = %q, want %q", got, want)
	}
}

func TestLoadDeploymentPackEnvironmentReportsLocalEnvironmentFailure(t *testing.T) {
	original := loadDeploymentPackLocalEnv
	t.Cleanup(func() { loadDeploymentPackLocalEnv = original })
	t.Setenv("HTTP_ADDR", ":8094")
	t.Setenv("PLATFORM_MODULES", "analytics,workflow")

	loadDeploymentPackLocalEnv = func(...string) error { return errors.New("read dotenv") }

	_, err := LoadDeploymentPackEnvironment(
		"platform-services",
		"PLATFORM_MODULES",
		":8094",
		[]string{"analytics", "workflow"},
	)
	if err == nil || !strings.Contains(err.Error(), "load local environment for deployment pack platform-services: read dotenv") {
		t.Fatalf("LoadDeploymentPackEnvironment() error = %v", err)
	}
}

func TestBuildDeploymentPackModulesUsesLogicalServiceName(t *testing.T) {
	factory := func(_ string, aliases ...string) (LogicalRuntime, error) {
		return LogicalRuntime{
			Module:      deploymentPackTestModule("education"),
			HostAliases: aliases,
			Handler:     http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
		}, nil
	}
	modules, err := BuildDeploymentPackModules(
		[]string{"codekriti", "other"},
		[]string{"local.com"},
		[]DeploymentPackModuleSpec{
			{Name: "codekriti", Audience: "codekriti-api", Factory: factory},
			{Name: "other", Audience: "other-api", Factory: factory},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := modules[0].ServiceName; got != "codekriti" {
		t.Fatalf("service name = %q, want codekriti", got)
	}
}

func TestBuildDeploymentPackModulesIncludesCompatibilityAliases(t *testing.T) {
	modules, err := BuildDeploymentPackModules(
		[]string{"erpvendor"},
		[]string{"services.svc"},
		[]DeploymentPackModuleSpec{{
			Name:        "erpvendor",
			Audience:    "erpvendor-api",
			HostAliases: []string{"vendor"},
			Factory: func(audience string, aliases ...string) (LogicalRuntime, error) {
				return LogicalRuntime{Audience: audience, HostAliases: aliases}, nil
			},
		}},
	)
	if err != nil {
		t.Fatalf("BuildDeploymentPackModules() error = %v", err)
	}
	if len(modules) != 1 {
		t.Fatalf("BuildDeploymentPackModules() count = %d, want 1", len(modules))
	}
	want := map[string]bool{
		"erpvendor":              true,
		"erpvendor.services.svc": true,
		"vendor":                 true,
		"vendor.services.svc":    true,
	}
	for _, alias := range modules[0].HostAliases {
		delete(want, alias)
	}
	if len(want) != 0 {
		t.Fatalf("missing compatibility aliases: %v", want)
	}
}

func newTestPack(t *testing.T, betaReady bool) *httpx.Runtime[DeploymentPackConfig] {
	t.Helper()
	serverConfig := httpx.ServerConfig{Addr: ":8090", ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second, MaxBodyBytes: 1024, MaxHeaderBytes: 1024}
	logical := func(name string, ready bool) LogicalRuntime {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/readyz" {
				if !ready {
					http.Error(w, "not ready", http.StatusServiceUnavailable)
					return
				}
				w.WriteHeader(http.StatusOK)
				return
			}
			_, _ = w.Write([]byte(name))
		})
		return LogicalRuntime{
			ServiceName:     name,
			Module:          deploymentPackTestModule(name),
			Audience:        name + "-api",
			HostAliases:     []string{name + ".local.com"},
			Handler:         handler,
			SwaggerDocument: `{"info":{"title":"` + name + `"}}`,
		}
	}
	runtime, err := NewDeploymentPackRuntime(DeploymentPackConfig{Name: "erp-services", HTTP: serverConfig}, []LogicalRuntime{logical("alpha", true), logical("beta", betaReady)})
	if err != nil {
		t.Fatal(err)
	}
	return runtime
}

func TestDeploymentPackAggregateReadinessMergesModuleJobs(t *testing.T) {
	logical := func(name, jobs string) LogicalRuntime {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/readyz" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"status":"ok","pid":123,"uptime_seconds":60,"jobs":` + jobs + `,"workers":[{"module":"` + name + `","worker_id":"` + name + `-loop","generation":3,"heartbeat_at":"2026-12-08T10:00:00Z","lease_until":"2026-12-08T10:01:00Z","active":true}],"flow_health":[{"module":"` + name + `","flow_key":"` + name + `.checkout","stage":"run","state":"completed","count":2,"sample_size":2}]}`))
				return
			}
			_, _ = w.Write([]byte(name))
		})
		return LogicalRuntime{
			ServiceName: name, Module: deploymentPackTestModule(name), Audience: name + "-api",
			HostAliases: []string{name + ".local.com"}, Handler: handler,
		}
	}
	serverConfig := httpx.ServerConfig{Addr: ":8090", ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second, MaxBodyBytes: 1024, MaxHeaderBytes: 1024}
	runtime, err := NewDeploymentPackRuntime(
		DeploymentPackConfig{Name: "erp-services", HTTP: serverConfig},
		[]LogicalRuntime{
			logical("alpha", `[{"module":"alpha","job_key":"alpha.nightly","status":"pending","last_runs":[]}]`),
			logical("beta", `[{"module":"beta","job_key":"beta.hourly","status":"running","last_runs":[]}]`),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "http://erp-services/readyz", nil)
	req.Host = "erp-services"
	res := httptest.NewRecorder()
	runtime.Server.Handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	var doc struct {
		Status        string            `json:"status"`
		PID           int               `json:"pid"`
		UptimeSeconds int64             `json:"uptime_seconds"`
		Modules       map[string]string `json:"modules"`
		Jobs          []struct {
			Module string `json:"module"`
			JobKey string `json:"job_key"`
		} `json:"jobs"`
		Workers []struct {
			Module   string `json:"module"`
			WorkerID string `json:"worker_id"`
			Active   bool   `json:"active"`
		} `json:"workers"`
		FlowHealth []httpx.FlowHealthSummary `json:"flow_health"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode aggregate readiness: %v", err)
	}
	if doc.Modules["alpha"] != "ready" || doc.Modules["beta"] != "ready" {
		t.Fatalf("expected module statuses, got %+v", doc.Modules)
	}
	if doc.PID <= 0 {
		t.Fatalf("expected pack pid, got %+v", doc)
	}
	if len(doc.Jobs) != 2 {
		t.Fatalf("expected merged jobs from both modules, got %+v", doc.Jobs)
	}
	if len(doc.Workers) != 2 || doc.Workers[0].Module != "alpha" || !doc.Workers[1].Active {
		t.Fatalf("expected merged workers from both modules, got %+v", doc.Workers)
	}
	if len(doc.FlowHealth) != 2 || doc.FlowHealth[0].Module != "alpha" || doc.FlowHealth[1].Module != "beta" || doc.FlowHealth[0].Count != 2 {
		t.Fatalf("expected module-owned flow health to remain separated, got %+v", doc.FlowHealth)
	}
}

func TestDeploymentPackModuleReadinessInheritsJobs(t *testing.T) {
	logical := LogicalRuntime{
		ServiceName: "alpha", Module: deploymentPackTestModule("alpha"), Audience: "alpha-api", HostAliases: []string{"alpha.local.com"},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/readyz" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"status":"ok","pid":4242,"uptime_seconds":7,"jobs":[{"module":"alpha","job_key":"alpha.nightly","status":"pending","last_runs":[]}],"flow_health":[{"module":"alpha","flow_key":"alpha.checkout","stage":"run","state":"waiting_event","count":1,"sample_size":1}]}`))
				return
			}
			_, _ = w.Write([]byte("alpha"))
		}),
		SwaggerDocument: `{"info":{"title":"alpha"}}`,
	}
	serverConfig := httpx.ServerConfig{Addr: ":8090", ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second, MaxBodyBytes: 1024, MaxHeaderBytes: 1024}
	runtime, err := NewDeploymentPackRuntime(DeploymentPackConfig{Name: "erp-services", HTTP: serverConfig}, []LogicalRuntime{logical, {
		ServiceName: "beta", Module: deploymentPackTestModule("beta"), Audience: "beta-api", HostAliases: []string{"beta.local.com"},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("beta"))
		}),
		SwaggerDocument: `{"info":{"title":"beta"}}`,
	}})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "http://erp-services/readyz/modules/alpha", nil)
	req.Host = "erp-services"
	res := httptest.NewRecorder()
	runtime.Server.Handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	var doc struct {
		Status string `json:"status"`
		Module string `json:"module"`
		PID    int    `json:"pid"`
		Jobs   []struct {
			JobKey string `json:"job_key"`
		} `json:"jobs"`
		FlowHealth []httpx.FlowHealthSummary `json:"flow_health"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if doc.Module != "alpha" || doc.PID != 4242 || len(doc.Jobs) != 1 || doc.Jobs[0].JobKey != "alpha.nightly" || len(doc.FlowHealth) != 1 || doc.FlowHealth[0].State != "waiting_event" {
		t.Fatalf("expected module readiness with jobs, got %+v", doc)
	}
}

func TestDeploymentPackModeIncludesAllBackgroundServices(t *testing.T) {
	for _, mode := range []string{"api", "combined"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("DEPLOYMENT_RUNTIME_MODE", mode)
			claim := "false"
			if mode == "combined" {
				claim = "true"
			}
			t.Setenv("BACKGROUND_WORK_CLAIM_ENABLED", claim)
			modules := []LogicalRuntime{}
			for _, name := range []string{"alpha", "beta"} {
				modules = append(modules, LogicalRuntime{ServiceName: name, Module: deploymentPackTestModule(name), Audience: name + "-api", Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), Background: []httpx.BackgroundService{httpx.BackgroundServiceFunc{ServiceName: name + "-consumer"}}, Scheduled: []httpx.BackgroundService{httpx.BackgroundServiceFunc{ServiceName: name + "-scheduled"}}})
			}
			cfg := DeploymentPackConfig{Name: "pack", HTTP: httpx.ServerConfig{Addr: ":8090", ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second, MaxBodyBytes: 1024, MaxHeaderBytes: 1024}}
			runtime, err := NewDeploymentPackRuntime(cfg, modules)
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if mode == "combined" {
				want = 4
			}
			if len(runtime.Background) != want {
				t.Fatalf("services=%d want=%d", len(runtime.Background), want)
			}
		})
	}
}
