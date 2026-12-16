package db

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/httpx"
	"gorm.io/gorm"
)

// HostedPostgresModule binds one logical module to its isolated Postgres
// database inside a shared process deployment.
type HostedPostgresModule struct {
	Module       base.Module
	DSN          string
	Debug        bool
	RequiredHint string
}

// HostedPostgresDatabases provides module-owned database handles without
// exposing a default database that could accidentally cross ownership
// boundaries.
type HostedPostgresDatabases struct {
	byModule map[string]*gorm.DB
}

// Get returns the database owned by moduleName.
func (d HostedPostgresDatabases) Get(moduleName string) (*gorm.DB, bool) {
	db, ok := d.byModule[strings.TrimSpace(moduleName)]
	return db, ok
}

// Require returns the database owned by moduleName or an explicit binding
// error. Bootstrap code should use this instead of selecting a fallback DB.
func (d HostedPostgresDatabases) Require(moduleName string) (*gorm.DB, error) {
	name := strings.TrimSpace(moduleName)
	if name == "" {
		return nil, fmt.Errorf("module name is required")
	}
	database, ok := d.Get(name)
	if !ok || database == nil {
		return nil, fmt.Errorf("database for module %s is not bound", name)
	}
	return database, nil
}

// ModuleNames returns bound logical module names in stable order.
func (d HostedPostgresDatabases) ModuleNames() []string {
	names := make([]string, 0, len(d.byModule))
	for name := range d.byModule {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Readiness returns one named readiness check per logical module database.
func (d HostedPostgresDatabases) Readiness() map[string]httpx.HealthCheck {
	checks := make(map[string]httpx.HealthCheck, len(d.byModule))
	for name, database := range d.byModule {
		checks[name+"-db"] = GORMHealthCheck(database)
	}
	return checks
}

type hostedPostgresOpener func(dsn string, debug bool, requiredHint string) (*gorm.DB, error)
type hostedSchemaEnforcer func(base.Module, *gorm.DB, string) error

// NewHostedPostgresRuntime registers all logical modules, opens their isolated
// databases, and builds one shared HTTP runtime.
//
// Registration is completed before any database is opened. Resource/table
// collisions therefore fail deterministically without partially starting the
// host.
func NewHostedPostgresRuntime[T any](
	hostName string,
	cfg T,
	serverConfig httpx.ServerConfig,
	modules []HostedPostgresModule,
	build func(*base.App, HostedPostgresDatabases) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	return newHostedPostgresRuntime(hostName, cfg, serverConfig, modules, OpenPostgres, EnforceModuleSchema, build)
}

func newHostedPostgresRuntime[T any](
	hostName string,
	cfg T,
	serverConfig httpx.ServerConfig,
	modules []HostedPostgresModule,
	open hostedPostgresOpener,
	enforceSchema hostedSchemaEnforcer,
	build func(*base.App, HostedPostgresDatabases) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	name := strings.TrimSpace(hostName)
	if name == "" {
		return nil, fmt.Errorf("host name is required")
	}
	if len(modules) == 0 {
		return nil, fmt.Errorf("host %s requires at least one module", name)
	}
	if open == nil {
		return nil, fmt.Errorf("postgres opener is required")
	}
	if enforceSchema == nil {
		return nil, fmt.Errorf("database schema enforcer is required")
	}
	if build == nil {
		return nil, fmt.Errorf("host %s handler builder is required", name)
	}

	app := base.NewApp(base.Config{Name: name, HTTP: serverConfig})
	seen := make(map[string]struct{}, len(modules))
	for index, binding := range modules {
		if binding.Module == nil {
			return nil, fmt.Errorf("host %s module binding %d is nil", name, index)
		}
		moduleName := strings.TrimSpace(binding.Module.Name())
		if _, exists := seen[moduleName]; exists {
			return nil, fmt.Errorf("host %s module %s has duplicate database binding", name, moduleName)
		}
		seen[moduleName] = struct{}{}
		if err := app.Register(binding.Module); err != nil {
			return nil, err
		}
	}

	databases := HostedPostgresDatabases{byModule: make(map[string]*gorm.DB, len(modules))}
	for _, binding := range modules {
		moduleName := strings.TrimSpace(binding.Module.Name())
		database, err := open(binding.DSN, binding.Debug, binding.RequiredHint)
		if err != nil {
			return nil, fmt.Errorf("open %s database: %w", moduleName, err)
		}
		if err := enforceSchema(binding.Module, database, binding.DSN); err != nil {
			return nil, fmt.Errorf("validate %s database schema: %w", moduleName, err)
		}
		databases.byModule[moduleName] = database
	}

	handler, err := build(app, databases)
	if err != nil {
		return nil, err
	}
	if handler == nil {
		return nil, fmt.Errorf("host %s handler is nil", name)
	}
	return httpx.NewRuntimeWithRegistration(cfg, serverConfig, handler, app), nil
}
