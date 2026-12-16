package db

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	base "github.com/irovee/starter-base"
	baseenv "github.com/irovee/starter-base/env"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
	moduleopspostgres "github.com/irovee/starter-base/moduleops/postgres"
	"gorm.io/gorm"
)

type httpHandlerFactory[Deps any] func(Deps) (http.Handler, error)

// StandardPostgresRuntimeConfig is the canonical bootstrap contract for
// Postgres-backed module runtimes that use the standard HTTP/DB/env layout.
type StandardPostgresRuntimeConfig interface {
	RuntimeHTTPConfig() httpx.ServerConfig
	RuntimePostgresDSN() string
	RuntimePostgresDebug() bool
	RuntimePostgresRequiredHint() string
}

// StandardPostgresDBConfig is the canonical DSN carrier for Postgres-backed
// module runtime configs that follow the standard HTTP/DB/env layout.
type StandardPostgresDBConfig struct {
	DSN string
}

// StandardPostgresRuntimeSettings is the canonical embedded runtime-config
// block for Postgres-backed modules that use the standard HTTP/DB/env layout.
//
// Modules may embed this into their local config.Config and keep only their
// module-specific settings beside it.
type StandardPostgresRuntimeSettings struct {
	Env          string
	HTTP         httpx.ServerConfig
	DB           StandardPostgresDBConfig
	RequiredHint string
}

func (c StandardPostgresRuntimeSettings) RuntimeHTTPConfig() httpx.ServerConfig {
	return c.HTTP
}

func (c StandardPostgresRuntimeSettings) RuntimePostgresDSN() string {
	return c.DB.DSN
}

func (c StandardPostgresRuntimeSettings) RuntimePostgresDebug() bool {
	return c.Env == "dev"
}

func (c StandardPostgresRuntimeSettings) RuntimePostgresRequiredHint() string {
	return c.RequiredHint
}

// StandardPostgresRuntimeLoadOptions captures the canonical env-loading
// contract for Postgres-backed module runtimes that use the standard
// HTTP/DB/env layout.
type StandardPostgresRuntimeLoadOptions struct {
	DefaultAddr  string
	RequiredHint string
	DSNEnvKeys   []string
	RequireDSN   bool
}

// LoadStandardPostgresRuntimeSettings owns the repeated env-loading path for
// standard Postgres-backed module runtimes:
//   - APP_ENV with a dev default
//   - strict HTTP server config loading with a module default address
//   - first-non-empty DSN fallback across the provided env keys
//   - optional required-DSN enforcement using the configured hint
func LoadStandardPostgresRuntimeSettings(opts StandardPostgresRuntimeLoadOptions) (StandardPostgresRuntimeSettings, error) {
	if err := baseenv.LoadLocalDotEnvForEnvKeys(opts.DSNEnvKeys...); err != nil {
		return StandardPostgresRuntimeSettings{}, err
	}
	httpCfg, err := httpx.LoadServerConfigStrictWithDefaultAddr(opts.DefaultAddr)
	if err != nil {
		return StandardPostgresRuntimeSettings{}, err
	}
	settings := StandardPostgresRuntimeSettings{
		Env:  envOrDefault("APP_ENV", "dev"),
		HTTP: httpCfg,
		DB: StandardPostgresDBConfig{
			DSN: firstEnv(opts.DSNEnvKeys...),
		},
		RequiredHint: opts.RequiredHint,
	}
	if settings.HTTP.Addr == "" {
		return StandardPostgresRuntimeSettings{}, fmt.Errorf("HTTP_ADDR cannot be empty")
	}
	if opts.RequireDSN && settings.DB.DSN == "" {
		return StandardPostgresRuntimeSettings{}, fmt.Errorf("%s", opts.RequiredHint)
	}
	return settings, nil
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// HTTPHandlerValueFactory adapts a plain deps-to-handler constructor into the
// router factory shape used by base Postgres runtime helpers.
func HTTPHandlerValueFactory[Deps any](build func(Deps) http.Handler) httpHandlerFactory[Deps] {
	return func(deps Deps) (http.Handler, error) {
		return build(deps), nil
	}
}

// HTTPHandlerErrorFactory adapts a deps-to-concrete-handler constructor that
// already returns an error into the router factory shape used by base Postgres
// runtime helpers.
func HTTPHandlerErrorFactory[Deps any, Handler interface{ http.Handler }](build func(Deps) (Handler, error)) httpHandlerFactory[Deps] {
	return func(deps Deps) (http.Handler, error) {
		return build(deps)
	}
}

// NewPostgresRuntime opens Postgres through the base DB contract and wraps the
// resulting handler in the standard module runtime.
//
// Architecture role:
//   - Removes repeated module bootstrap code for debug-flag DB open and
//     httpx.Runtime assembly.
//   - Keeps module bootstrap focused on dependency wiring and router
//     construction rather than framework setup.
//
// Extension:
//   - Module bootstraps should use this helper when they need a single
//     Postgres-backed HTTP runtime.
//   - Module-specific repository/usecase/router wiring stays inside the build
//     callback.
func NewPostgresRuntime[T any](
	cfg T,
	serverConfig httpx.ServerConfig,
	dsn string,
	debug bool,
	requiredHint string,
	build func(*gorm.DB) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	db, err := OpenPostgres(dsn, debug, requiredHint)
	if err != nil {
		return nil, err
	}
	handler, err := build(db)
	if err != nil {
		return nil, err
	}
	return httpx.NewRuntime(cfg, serverConfig, handler), nil
}

// NewRegisteredPostgresRuntime opens Postgres, registers the module into a
// base.App, and preserves that registration context on the returned runtime.
//
// Architecture role:
//   - Gives module bootstrap code access to base-owned module registration
//     state during runtime assembly.
//   - Lets later lifecycle handoff reuse the same registered app instead of
//     rebuilding module registration out of band.
func NewRegisteredPostgresRuntime[T any](
	module base.Module,
	cfg T,
	serverConfig httpx.ServerConfig,
	dsn string,
	debug bool,
	requiredHint string,
	build func(*base.App, *gorm.DB) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	if module == nil {
		return nil, fmt.Errorf("module is nil")
	}
	app := base.NewApp(base.Config{Name: module.Name(), HTTP: serverConfig})
	built := false
	defer func() {
		if !built {
			app.Close()
		}
	}()
	if err := app.Register(module); err != nil {
		return nil, err
	}
	db, err := OpenPostgres(dsn, debug, requiredHint)
	if err != nil {
		return nil, err
	}
	if err := EnforceModuleSchema(module, db, dsn); err != nil {
		return nil, err
	}
	operations, err := moduleopspostgres.NewStore(db, moduleopspostgres.Config{Module: module.Name(), LeaseDuration: baseenv.DurationOr("BACKGROUND_WORK_LEASE_DURATION", 30*time.Second)})
	if err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	if err := app.ConfigureBackgroundWork(module.Name(), moduleops.WorkerConfig{
		Name: module.Name() + "-background-work", WorkerID: host + ":" + strconv.Itoa(os.Getpid()),
		PollInterval:  baseenv.DurationOr("BACKGROUND_WORK_POLL_INTERVAL", time.Second),
		LeaseDuration: baseenv.DurationOr("BACKGROUND_WORK_LEASE_DURATION", 30*time.Second),
		BatchSize:     baseenv.IntOr("BACKGROUND_WORK_BATCH_SIZE", 25), MaxConcurrency: baseenv.IntOr("BACKGROUND_WORK_MAX_CONCURRENCY", 25),
	}, operations); err != nil {
		return nil, err
	}
	if err := wireModulePurgeRuntime(context.Background(), app, module, db, operations); err != nil {
		return nil, err
	}
	handler, err := build(app, db)
	if err != nil {
		return nil, err
	}
	built = true
	return httpx.NewRuntimeWithRegistration(cfg, serverConfig, handler, app), nil
}

// NewLoadedRegisteredPostgresRuntime loads module config, opens Postgres,
// registers the module into a base.App, and preserves that registration
// context on the returned runtime.
//
// Architecture role:
//   - Removes the repeated bootstrap shape
//     `cfg, err := config.Load(); ... NewRegisteredPostgresRuntime(...)`.
//   - Keeps module bootstrap focused on dependency wiring while base owns the
//     config-load/runtime handoff pattern.
func NewLoadedRegisteredPostgresRuntime[T any](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	build func(*base.App, T, *gorm.DB) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	cfg, err := load()
	if err != nil {
		return nil, err
	}
	return NewRegisteredPostgresRuntime(
		module,
		cfg,
		serverConfig(cfg),
		dsn(cfg),
		debug(cfg),
		requiredHint,
		func(app *base.App, db *gorm.DB) (http.Handler, error) {
			return build(app, cfg, db)
		},
	)
}

// NewRegisteredPostgresRuntimeWithGeneratedCRUDHandlers opens Postgres,
// registers the module into a base.App, constructs generated CRUD handlers,
// and preserves that registration context on the returned runtime.
//
// Architecture role:
//   - Removes the repeated bootstrap step
//     `generatedHandlers, err := httpapi.NewGeneratedCRUDHandlers(db)`.
//   - Keeps the first generated CRUD runtime handoff in base while module
//     bootstrap stays focused on business dependency wiring.
func NewRegisteredPostgresRuntimeWithGeneratedCRUDHandlers[T any, Handlers any](
	module base.Module,
	cfg T,
	serverConfig httpx.ServerConfig,
	dsn string,
	debug bool,
	requiredHint string,
	generated func(*gorm.DB) (Handlers, error),
	build func(*base.App, *gorm.DB, Handlers) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	return NewRegisteredPostgresRuntime(module, cfg, serverConfig, dsn, debug, requiredHint, func(app *base.App, db *gorm.DB) (http.Handler, error) {
		handlers, err := generated(db)
		if err != nil {
			return nil, err
		}
		return build(app, db, handlers)
	})
}

// NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers loads module
// config, opens Postgres, registers the module into a base.App, constructs
// generated CRUD handlers, and preserves that registration context on the
// returned runtime.
//
// Architecture role:
//   - Removes the repeated bootstrap shape
//     `cfg, err := config.Load(); ... httpapi.NewGeneratedCRUDHandlers(db)`.
//   - Keeps generated CRUD assembly plus config-load/runtime handoff in base.
func NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers[T any, Handlers any](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generated func(*gorm.DB) (Handlers, error),
	build func(*base.App, T, *gorm.DB, Handlers) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	cfg, err := load()
	if err != nil {
		return nil, err
	}
	return NewRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		cfg,
		serverConfig(cfg),
		dsn(cfg),
		debug(cfg),
		requiredHint,
		generated,
		func(app *base.App, db *gorm.DB, handlers Handlers) (http.Handler, error) {
			return build(app, cfg, db, handlers)
		},
	)
}

// NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter loads module
// config, opens Postgres, registers the module into a base.App, constructs
// generated CRUD handlers, prepares router deps, and lets base own the final
// deps-to-router handoff while preserving registered module state.
func NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter[T any, Handlers any, Deps any](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generated func(*gorm.DB) (Handlers, error),
	buildDeps func(*base.App, T, *gorm.DB, Handlers) (Deps, error),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generated,
		func(app *base.App, cfg T, db *gorm.DB, handlers Handlers) (http.Handler, error) {
			deps, err := buildDeps(app, cfg, db, handlers)
			if err != nil {
				return nil, err
			}
			return router(deps)
		},
	)
}

// NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig loads
// module config, opens Postgres, registers the module into a base.App,
// constructs generated CRUD handlers, prepares router deps, and lets base own
// the final deps-to-router handoff when the router also needs loaded config.
func NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig[T any, Handlers any, Deps any](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generated func(*gorm.DB) (Handlers, error),
	buildDeps func(*base.App, T, *gorm.DB, Handlers) (Deps, error),
	router func(Deps, T) http.Handler,
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generated,
		func(app *base.App, cfg T, db *gorm.DB, handlers Handlers) (http.Handler, error) {
			deps, err := buildDeps(app, cfg, db, handlers)
			if err != nil {
				return nil, err
			}
			return router(deps, cfg), nil
		},
	)
}

// NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig
// loads module config, opens Postgres, registers the module into a base.App,
// prepares carried route deps, binds generated CRUD handlers onto those deps,
// and lets base own the final deps-to-router handoff when the router also
// needs loaded config.
func NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig[T any, Handlers any, Deps any](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, error),
	bindGenerated func(*Deps, Handlers),
	router func(Deps, T) http.Handler,
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generated,
		func(app *base.App, cfg T, db *gorm.DB, handlers Handlers) (http.Handler, error) {
			deps, err := prepareDeps(app, cfg, db)
			if err != nil {
				return nil, err
			}
			bindGenerated(&deps, handlers)
			return router(deps, cfg), nil
		},
	)
}

// NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig
// removes the repeated cfg.HTTP / cfg.DB.DSN / cfg.Env==dev bootstrap glue for
// registered Postgres modules that already expose the standard runtime config
// contract.
func NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, error),
	bindGenerated func(*Deps, Handlers),
	router func(Deps, T) http.Handler,
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(
		module,
		load,
		func(cfg T) httpx.ServerConfig { return cfg.RuntimeHTTPConfig() },
		func(cfg T) string { return cfg.RuntimePostgresDSN() },
		func(cfg T) bool { return cfg.RuntimePostgresDebug() },
		func() string {
			var zero T
			return zero.RuntimePostgresRequiredHint()
		}(),
		generated,
		prepareDeps,
		bindGenerated,
		router,
	)
}

// NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig
// owns the standard generated-CRUD handler binding plus deps-to-router handoff
// for registered Postgres-backed modules whose router constructor needs loaded
// config and already returns a concrete handler value.
func NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, error),
	router func(Deps, T) http.Handler,
) (*httpx.Runtime[T], error) {
	return NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(
		module,
		load,
		generated,
		prepareDeps,
		BindGeneratedCRUDHandlers[Deps, Handlers],
		router,
	)
}

// NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter
// owns the standard generated-CRUD handler binding plus deps-to-router handoff
// for registered Postgres-backed modules whose router does not need loaded
// config and returns an HTTP handler plus error.
func NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
	Router interface{ http.Handler },
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, error),
	router func(Deps) (Router, error),
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		load,
		func(cfg T) httpx.ServerConfig { return cfg.RuntimeHTTPConfig() },
		func(cfg T) string { return cfg.RuntimePostgresDSN() },
		func(cfg T) bool { return cfg.RuntimePostgresDebug() },
		func() string {
			var zero T
			return zero.RuntimePostgresRequiredHint()
		}(),
		generated,
		func(app *base.App, cfg T, db *gorm.DB, handlers Handlers) (http.Handler, error) {
			deps, err := prepareDeps(app, cfg, db)
			if err != nil {
				return nil, err
			}
			BindGeneratedCRUDHandlers(&deps, handlers)
			return router(deps)
		},
	)
}

// NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue
// owns the standard generated-CRUD handler binding plus deps-to-router handoff
// for registered Postgres-backed modules whose router does not need loaded
// config and returns a concrete HTTP handler value.
func NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, error),
	router func(Deps) http.Handler,
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		load,
		func(cfg T) httpx.ServerConfig { return cfg.RuntimeHTTPConfig() },
		func(cfg T) string { return cfg.RuntimePostgresDSN() },
		func(cfg T) bool { return cfg.RuntimePostgresDebug() },
		func() string {
			var zero T
			return zero.RuntimePostgresRequiredHint()
		}(),
		generated,
		func(app *base.App, cfg T, db *gorm.DB, handlers Handlers) (http.Handler, error) {
			deps, err := prepareDeps(app, cfg, db)
			if err != nil {
				return nil, err
			}
			BindGeneratedCRUDHandlers(&deps, handlers)
			return router(deps), nil
		},
	)
}

// RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModule
// removes the repeated runtime construction plus registered lifecycle handoff
// for registered Postgres-backed modules whose router does not need loaded
// config and returns an HTTP handler plus error.
func RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModule[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
	Router interface{ http.Handler },
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, error),
	router func(Deps) (Router, error),
) error {
	runtime, err := NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(
		module,
		load,
		generated,
		prepareDeps,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunRegisteredRuntime(runtime)
}

// RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue
// removes the repeated runtime construction plus registered lifecycle handoff
// for registered Postgres-backed modules whose router does not need loaded
// config and returns a concrete HTTP handler value.
func RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, error),
	router func(Deps) http.Handler,
) error {
	runtime, err := NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(
		module,
		load,
		generated,
		prepareDeps,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunRegisteredRuntime(runtime)
}

// RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfig
// removes the repeated runtime construction plus base.RunModuleRuntime handoff
// for registered Postgres-backed modules whose router constructor needs loaded
// config and already returns a concrete handler value.
func RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfig[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, error),
	router func(Deps, T) http.Handler,
) error {
	runtime, err := NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(
		module,
		load,
		generated,
		prepareDeps,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// NewModulePostgresRuntime opens Postgres, registers the module into a
// base.App, and preserves that registration context on the returned runtime
// when the module bootstrap does not need to consume the registered App during
// dependency wiring.
//
// Architecture role:
//   - Removes the repeated bootstrap callback shape
//     `func(_ *base.App, db *gorm.DB) (http.Handler, error)`.
//   - Keeps base-owned registration and lifecycle preservation while letting
//     module bootstrap code focus on DB-backed dependency wiring only.
func NewModulePostgresRuntime[T any](
	module base.Module,
	cfg T,
	serverConfig httpx.ServerConfig,
	dsn string,
	debug bool,
	requiredHint string,
	build func(*gorm.DB) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	return NewRegisteredPostgresRuntime(module, cfg, serverConfig, dsn, debug, requiredHint, func(_ *base.App, db *gorm.DB) (http.Handler, error) {
		return build(db)
	})
}

// NewModulePostgresRuntimeWithGeneratedCRUDHandlers opens Postgres, registers
// the module into a base.App, constructs generated CRUD handlers, and
// preserves that registration context on the returned runtime when bootstrap
// does not need the registered App during dependency wiring.
//
// Architecture role:
//   - Removes the repeated bootstrap callback shape that first builds
//     generated CRUD handlers from db before business wiring.
func NewModulePostgresRuntimeWithGeneratedCRUDHandlers[T any, Handlers any](
	module base.Module,
	cfg T,
	serverConfig httpx.ServerConfig,
	dsn string,
	debug bool,
	requiredHint string,
	generated func(*gorm.DB) (Handlers, error),
	build func(*gorm.DB, Handlers) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	return NewRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(module, cfg, serverConfig, dsn, debug, requiredHint, generated, func(_ *base.App, db *gorm.DB, handlers Handlers) (http.Handler, error) {
		return build(db, handlers)
	})
}

// NewLoadedModulePostgresRuntime loads module config, opens Postgres,
// registers the module into a base.App, and preserves that registration
// context on the returned runtime when bootstrap only needs cfg and db.
//
// Architecture role:
//   - Removes the repeated bootstrap shape
//     `cfg, err := config.Load(); ... NewModulePostgresRuntime(...)`.
//   - Keeps module bootstrap focused on runtime dependency wiring instead of
//     repeating base-owned config-load/runtime glue.
func NewLoadedModulePostgresRuntime[T any](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	build func(T, *gorm.DB) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntime(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		func(_ *base.App, cfg T, db *gorm.DB) (http.Handler, error) {
			return build(cfg, db)
		},
	)
}

// NewLoadedModulePostgresRuntimeWithRouter loads module config, opens
// Postgres, registers the module into a base.App, prepares router deps, and
// lets base own the final deps-to-router handoff.
//
// Architecture role:
//   - Removes the repeated bootstrap tail
//     `deps, err := ...; router, err := httpapi.NewRouter(deps)`.
//   - Keeps module bootstrap focused on business dependency preparation rather
//     than the framework step that turns prepared deps into the HTTP handler.
func NewLoadedModulePostgresRuntimeWithRouter[T any, Deps any](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	buildDeps func(T, *gorm.DB) (Deps, error),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntime(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		func(cfg T, db *gorm.DB) (http.Handler, error) {
			deps, err := buildDeps(cfg, db)
			if err != nil {
				return nil, err
			}
			return router(deps)
		},
	)
}

// NewLoadedStandardModulePostgresRuntimeWithRouter removes the repeated
// cfg.HTTP / cfg.DB.DSN / cfg.Env==dev bootstrap glue for standard
// Postgres-backed module runtimes.
func NewLoadedStandardModulePostgresRuntimeWithRouter[T StandardPostgresRuntimeConfig, Deps any](
	module base.Module,
	load func() (T, error),
	buildDeps func(T, *gorm.DB) (Deps, error),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntimeWithRouter(
		module,
		load,
		func(cfg T) httpx.ServerConfig { return cfg.RuntimeHTTPConfig() },
		func(cfg T) string { return cfg.RuntimePostgresDSN() },
		func(cfg T) bool { return cfg.RuntimePostgresDebug() },
		func() string {
			var zero T
			return zero.RuntimePostgresRequiredHint()
		}(),
		buildDeps,
		router,
	)
}

// RunLoadedStandardModulePostgresRuntimeWithRouter removes the repeated
// runtime construction plus base.RunModuleRuntime handoff for standard
// Postgres-backed modules on the plain prepared-deps router path.
func RunLoadedStandardModulePostgresRuntimeWithRouter[T StandardPostgresRuntimeConfig, Deps any](
	module base.Module,
	load func() (T, error),
	buildDeps func(T, *gorm.DB) (Deps, error),
	router httpHandlerFactory[Deps],
) error {
	runtime, err := NewLoadedStandardModulePostgresRuntimeWithRouter(
		module,
		load,
		buildDeps,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// NewLoadedStandardRegisteredPostgresRuntimeWithRouter removes the repeated
// cfg.HTTP / cfg.DB.DSN / cfg.Env==dev bootstrap glue for standard
// Postgres-backed module runtimes while preserving registered base.App
// context during dependency preparation.
func NewLoadedStandardRegisteredPostgresRuntimeWithRouter[T StandardPostgresRuntimeConfig, Deps any](
	module base.Module,
	load func() (T, error),
	buildDeps func(*base.App, T, *gorm.DB) (Deps, error),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntime(
		module,
		load,
		func(cfg T) httpx.ServerConfig { return cfg.RuntimeHTTPConfig() },
		func(cfg T) string { return cfg.RuntimePostgresDSN() },
		func(cfg T) bool { return cfg.RuntimePostgresDebug() },
		func() string {
			var zero T
			return zero.RuntimePostgresRequiredHint()
		}(),
		func(app *base.App, cfg T, db *gorm.DB) (http.Handler, error) {
			deps, err := buildDeps(app, cfg, db)
			if err != nil {
				return nil, err
			}
			return router(deps)
		},
	)
}

// RunLoadedStandardRegisteredPostgresRuntimeWithRouter removes the repeated
// runtime construction plus base.RunModuleRuntime handoff for standard
// Postgres-backed modules on the plain prepared-deps router path while
// preserving registered base.App context.
func RunLoadedStandardRegisteredPostgresRuntimeWithRouter[T StandardPostgresRuntimeConfig, Deps any](
	module base.Module,
	load func() (T, error),
	buildDeps func(*base.App, T, *gorm.DB) (Deps, error),
	router httpHandlerFactory[Deps],
) error {
	runtime, err := NewLoadedStandardRegisteredPostgresRuntimeWithRouter(
		module,
		load,
		buildDeps,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers loads module config,
// opens Postgres, registers the module into a base.App, constructs generated
// CRUD handlers, and preserves that registration context on the returned
// runtime when bootstrap only needs cfg, db, and generated handlers.
//
// Architecture role:
//   - Removes the repeated bootstrap shape
//     `cfg, err := config.Load(); ... httpapi.NewGeneratedCRUDHandlers(db)`.
//   - Keeps the generated CRUD handoff in base while module bootstrap focuses
//     on repository/usecase/router wiring.
func NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers[T any, Handlers any](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generated func(*gorm.DB) (Handlers, error),
	build func(T, *gorm.DB, Handlers) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generated,
		func(_ *base.App, cfg T, db *gorm.DB, handlers Handlers) (http.Handler, error) {
			return build(cfg, db, handlers)
		},
	)
}

// NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter loads module config,
// opens Postgres, registers the module into a base.App, constructs generated
// CRUD handlers, prepares router deps, and lets base own the final deps-to-
// router handoff.
func NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter[T any, Handlers any, Deps any](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generated func(*gorm.DB) (Handlers, error),
	buildDeps func(T, *gorm.DB, Handlers) (Deps, error),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generated,
		func(cfg T, db *gorm.DB, handlers Handlers) (http.Handler, error) {
			deps, err := buildDeps(cfg, db, handlers)
			if err != nil {
				return nil, err
			}
			return router(deps)
		},
	)
}

// NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter loads module
// config, opens Postgres, prepares carried route deps, binds generated CRUD
// handlers onto those deps, and lets base own the final deps-to-router
// handoff.
//
// Architecture role:
//   - Removes the repeated bootstrap shape where generated CRUD handlers are
//     received only to be copied into httpapi.Deps or router option structs.
func NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter[T any, Handlers any, Deps any](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, error),
	bindGenerated func(*Deps, Handlers),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generated,
		func(cfg T, db *gorm.DB, handlers Handlers) (http.Handler, error) {
			deps, err := prepareDeps(cfg, db)
			if err != nil {
				return nil, err
			}
			bindGenerated(&deps, handlers)
			return router(deps)
		},
	)
}

// NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter
// removes the repeated cfg.HTTP / cfg.DB.DSN / cfg.Env==dev bootstrap glue for
// standard Postgres-backed modules on the prepared generated-CRUD router path.
func NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, error),
	bindGenerated func(*Deps, Handlers),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(
		module,
		load,
		func(cfg T) httpx.ServerConfig { return cfg.RuntimeHTTPConfig() },
		func(cfg T) string { return cfg.RuntimePostgresDSN() },
		func(cfg T) bool { return cfg.RuntimePostgresDebug() },
		func() string {
			var zero T
			return zero.RuntimePostgresRequiredHint()
		}(),
		generated,
		prepareDeps,
		bindGenerated,
		router,
	)
}

// NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter
// owns the standard generated-CRUD handler binding plus deps-to-router handoff
// for Postgres-backed modules whose router constructor already returns an
// error.
func NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
	Router interface{ http.Handler },
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, error),
	router func(Deps) (Router, error),
) (*httpx.Runtime[T], error) {
	return NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(
		module,
		load,
		generated,
		prepareDeps,
		BindGeneratedCRUDHandlers[Deps, Handlers],
		HTTPHandlerErrorFactory(router),
	)
}

// NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue
// owns the standard generated-CRUD handler binding plus deps-to-router handoff
// for Postgres-backed modules whose router constructor does not return an
// error.
func NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, error),
	router func(Deps) http.Handler,
) (*httpx.Runtime[T], error) {
	return NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(
		module,
		load,
		generated,
		prepareDeps,
		BindGeneratedCRUDHandlers[Deps, Handlers],
		HTTPHandlerValueFactory(router),
	)
}

// NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers loads
// module config, opens Postgres, registers the module into a base.App,
// constructs generated CRUD handlers, prepares validated CRUD inputs, binds the
// generated validated handler set, and preserves that registration context on
// the returned runtime.
//
// Architecture role:
//   - Removes the repeated bootstrap shape
//     `NewGeneratedCRUDHandlers(db)` plus
//     `NewGeneratedValidatedCRUDHandlers(db, validators)`.
//   - Keeps the generated validated CRUD handoff in base while module bootstrap
//     stays focused on business validator dependencies and router wiring.
func NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers[
	T any,
	CRUDHandlers any,
	Aux any,
	Validators any,
	ValidatedHandlers any,
](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepare func(T, *gorm.DB, CRUDHandlers) (Aux, Validators, error),
	generatedValidated func(*gorm.DB, Validators) (ValidatedHandlers, error),
	build func(T, *gorm.DB, CRUDHandlers, Aux, ValidatedHandlers) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generatedCRUD,
		func(cfg T, db *gorm.DB, crud CRUDHandlers) (http.Handler, error) {
			aux, validators, err := prepare(cfg, db, crud)
			if err != nil {
				return nil, err
			}
			validated, err := generatedValidated(db, validators)
			if err != nil {
				return nil, err
			}
			return build(cfg, db, crud, aux, validated)
		},
	)
}

// NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter loads module
// config, opens Postgres, registers the module into a base.App, constructs
// generated CRUD handlers, prepares validated CRUD inputs, prepares router
// deps, and lets base own the final deps-to-router handoff.
func NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter[
	T any,
	CRUDHandlers any,
	Aux any,
	Validators any,
	ValidatedHandlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepare func(T, *gorm.DB, CRUDHandlers) (Aux, Validators, error),
	generatedValidated func(*gorm.DB, Validators) (ValidatedHandlers, error),
	buildDeps func(T, *gorm.DB, CRUDHandlers, Aux, ValidatedHandlers) (Deps, error),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generatedCRUD,
		prepare,
		generatedValidated,
		func(cfg T, db *gorm.DB, crud CRUDHandlers, aux Aux, validated ValidatedHandlers) (http.Handler, error) {
			deps, err := buildDeps(cfg, db, crud, aux, validated)
			if err != nil {
				return nil, err
			}
			return router(deps)
		},
	)
}

// NewLoadedRegisteredPostgresRuntimeWithGeneratedValidatedCRUDRouter loads
// module config, opens Postgres, preserves registered base.App context,
// constructs generated CRUD handlers, prepares validated CRUD inputs, prepares
// router deps, and lets base own the final deps-to-router handoff.
func NewLoadedRegisteredPostgresRuntimeWithGeneratedValidatedCRUDRouter[
	T any,
	CRUDHandlers any,
	Aux any,
	Validators any,
	ValidatedHandlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepare func(*base.App, T, *gorm.DB, CRUDHandlers) (Aux, Validators, error),
	generatedValidated func(*gorm.DB, Validators) (ValidatedHandlers, error),
	buildDeps func(*base.App, T, *gorm.DB, CRUDHandlers, Aux, ValidatedHandlers) (Deps, error),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generatedCRUD,
		func(app *base.App, cfg T, db *gorm.DB, crud CRUDHandlers) (http.Handler, error) {
			aux, validators, err := prepare(app, cfg, db, crud)
			if err != nil {
				return nil, err
			}
			validated, err := generatedValidated(db, validators)
			if err != nil {
				return nil, err
			}
			deps, err := buildDeps(app, cfg, db, crud, aux, validated)
			if err != nil {
				return nil, err
			}
			return router(deps)
		},
	)
}

// NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter loads
// module config, opens Postgres, constructs generated CRUD handlers, prepares
// carried route deps plus validators, binds the generated validated handler
// set onto those carried deps, and lets base own the final deps-to-router
// handoff.
//
// Architecture role:
//   - Removes the repeated two-phase bootstrap shape where the first closure
//     carries route deps forward and the second closure only attaches
//     generated CRUD + validated handler sets before routing.
func NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter[
	T any,
	CRUDHandlers any,
	Deps any,
	Validators any,
	ValidatedHandlers any,
](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, Validators, error),
	generatedValidated func(*gorm.DB, Validators) (ValidatedHandlers, error),
	bindGenerated func(*Deps, CRUDHandlers, ValidatedHandlers),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generatedCRUD,
		func(cfg T, db *gorm.DB, _ CRUDHandlers) (Deps, Validators, error) {
			return prepareDeps(cfg, db)
		},
		generatedValidated,
		func(cfg T, db *gorm.DB, crud CRUDHandlers, deps Deps, validated ValidatedHandlers) (Deps, error) {
			bindGenerated(&deps, crud, validated)
			return deps, nil
		},
		router,
	)
}

// NewLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPRouter owns the
// standard pure-generated CRUD runtime handoff for Postgres-backed modules
// whose carried deps are only the generated handler set.
func NewLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPRouter[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
	Router interface{ http.Handler },
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	router func(Deps) (Router, error),
) (*httpx.Runtime[T], error) {
	return NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(
		module,
		load,
		generated,
		func(T, *gorm.DB) (Deps, error) {
			var deps Deps
			return deps, nil
		},
		router,
	)
}

// NewLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPRouterValue owns
// the standard pure-generated CRUD runtime handoff for Postgres-backed modules
// whose carried deps are only the generated handler set and whose router
// constructor does not return an error.
func NewLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPRouterValue[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	router func(Deps) http.Handler,
) (*httpx.Runtime[T], error) {
	return NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(
		module,
		load,
		generated,
		func(T, *gorm.DB) (Deps, error) {
			var deps Deps
			return deps, nil
		},
		router,
	)
}

// RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue
// removes the remaining internal/bootstrap passthrough for pure generated CRUD
// Postgres modules whose router constructor returns a concrete handler value.
func RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	router func(Deps) http.Handler,
) error {
	runtime, err := NewLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPRouterValue(
		module,
		load,
		generated,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// NewLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPRouterValue
// owns the standard pure-generated CRUD runtime handoff for registered
// Postgres-backed modules whose carried deps are only the generated handler set
// and whose router constructor returns a concrete handler value.
func NewLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPRouterValue[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	router func(Deps) http.Handler,
) (*httpx.Runtime[T], error) {
	return NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(
		module,
		load,
		generated,
		func(*base.App, T, *gorm.DB) (Deps, error) {
			var deps Deps
			return deps, nil
		},
		router,
	)
}

// RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue
// removes the remaining lifecycle handoff boilerplate for registered pure
// generated CRUD Postgres modules whose router constructor returns a concrete
// handler value.
func RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	router func(Deps) http.Handler,
) error {
	runtime, err := NewLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPRouterValue(
		module,
		load,
		generated,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue
// removes the remaining internal/bootstrap passthrough for standard
// Postgres-backed modules that need generated CRUD handlers plus prepared deps,
// and whose router constructor returns a concrete handler value.
func RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, error),
	router func(Deps) http.Handler,
) error {
	runtime, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(
		module,
		load,
		generated,
		prepareDeps,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule
// removes the remaining internal/bootstrap passthrough for standard
// Postgres-backed modules that need generated CRUD handlers plus prepared deps,
// and whose router constructor returns an HTTP handler plus error.
func RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule[
	T StandardPostgresRuntimeConfig,
	Handlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (Handlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, error),
	router func(Deps) (http.Handler, error),
) error {
	runtime, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(
		module,
		load,
		generated,
		prepareDeps,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter
// removes the repeated cfg.HTTP / cfg.DB.DSN / cfg.Env==dev bootstrap glue for
// standard Postgres-backed modules on the prepared validated router path.
func NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Validators any,
	ValidatedHandlers any,
](
	module base.Module,
	load func() (T, error),
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, Validators, error),
	generatedValidated func(*gorm.DB, Validators) (ValidatedHandlers, error),
	bindGenerated func(*Deps, CRUDHandlers, ValidatedHandlers),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		module,
		load,
		func(cfg T) httpx.ServerConfig { return cfg.RuntimeHTTPConfig() },
		func(cfg T) string { return cfg.RuntimePostgresDSN() },
		func(cfg T) bool { return cfg.RuntimePostgresDebug() },
		func() string {
			var zero T
			return zero.RuntimePostgresRequiredHint()
		}(),
		generatedCRUD,
		prepareDeps,
		generatedValidated,
		bindGenerated,
		router,
	)
}

// NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter
// owns the standard generated validated-CRUD handler binding plus deps-to-router
// handoff for Postgres-backed modules.
func NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Validators any,
	ValidatedHandlers any,
	Router interface{ http.Handler },
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, Validators, error),
	validated func(*gorm.DB, Validators) (ValidatedHandlers, error),
	router func(Deps) (Router, error),
) (*httpx.Runtime[T], error) {
	return NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		module,
		load,
		generated,
		prepareDeps,
		validated,
		BindGeneratedValidatedCRUDHandlers[Deps, CRUDHandlers, ValidatedHandlers],
		HTTPHandlerErrorFactory(router),
	)
}

// RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDModule
// removes the repeated runtime construction plus base.RunModuleRuntime handoff
// for standard Postgres-backed modules on the prepared validated router path.
func RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDModule[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Validators any,
	ValidatedHandlers any,
](
	module base.Module,
	load func() (T, error),
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, Validators, error),
	generatedValidated func(*gorm.DB, Validators) (ValidatedHandlers, error),
	bindGenerated func(*Deps, CRUDHandlers, ValidatedHandlers),
	router httpHandlerFactory[Deps],
) error {
	runtime, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		module,
		load,
		generatedCRUD,
		prepareDeps,
		generatedValidated,
		bindGenerated,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule
// removes the repeated runtime construction plus base.RunModuleRuntime handoff
// for standard Postgres-backed modules on the prepared validated HTTP router
// path.
func RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Validators any,
	ValidatedHandlers any,
	Router interface{ http.Handler },
](
	module base.Module,
	load func() (T, error),
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, Validators, error),
	generatedValidated func(*gorm.DB, Validators) (ValidatedHandlers, error),
	router func(Deps) (Router, error),
) error {
	runtime, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(
		module,
		load,
		generatedCRUD,
		prepareDeps,
		generatedValidated,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter
// preserves registered base.App context for standard Postgres-backed modules
// on the prepared validated router path.
func NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Validators any,
	ValidatedHandlers any,
](
	module base.Module,
	load func() (T, error),
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, Validators, error),
	generatedValidated func(*gorm.DB, Validators) (ValidatedHandlers, error),
	bindGenerated func(*Deps, CRUDHandlers, ValidatedHandlers),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntimeWithGeneratedValidatedCRUDRouter(
		module,
		load,
		func(cfg T) httpx.ServerConfig { return cfg.RuntimeHTTPConfig() },
		func(cfg T) string { return cfg.RuntimePostgresDSN() },
		func(cfg T) bool { return cfg.RuntimePostgresDebug() },
		func() string {
			var zero T
			return zero.RuntimePostgresRequiredHint()
		}(),
		generatedCRUD,
		func(app *base.App, cfg T, db *gorm.DB, _ CRUDHandlers) (Deps, Validators, error) {
			return prepareDeps(app, cfg, db)
		},
		generatedValidated,
		func(_ *base.App, _ T, _ *gorm.DB, crud CRUDHandlers, deps Deps, validated ValidatedHandlers) (Deps, error) {
			bindGenerated(&deps, crud, validated)
			return deps, nil
		},
		router,
	)
}

// NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter
// owns the standard generated validated-CRUD handler binding plus deps-to-router
// handoff for registered Postgres-backed modules.
func NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Validators any,
	ValidatedHandlers any,
	Router interface{ http.Handler },
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, Validators, error),
	validated func(*gorm.DB, Validators) (ValidatedHandlers, error),
	router func(Deps) (Router, error),
) (*httpx.Runtime[T], error) {
	return NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		module,
		load,
		generated,
		prepareDeps,
		validated,
		BindGeneratedValidatedCRUDHandlers[Deps, CRUDHandlers, ValidatedHandlers],
		HTTPHandlerErrorFactory(router),
	)
}

// RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDModule
// removes the repeated runtime construction plus base.RunModuleRuntime handoff
// for registered standard Postgres-backed modules on the prepared validated
// router path.
func RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDModule[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Validators any,
	ValidatedHandlers any,
](
	module base.Module,
	load func() (T, error),
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, Validators, error),
	generatedValidated func(*gorm.DB, Validators) (ValidatedHandlers, error),
	bindGenerated func(*Deps, CRUDHandlers, ValidatedHandlers),
	router httpHandlerFactory[Deps],
) error {
	runtime, err := NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		module,
		load,
		generatedCRUD,
		prepareDeps,
		generatedValidated,
		bindGenerated,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule
// removes the repeated runtime construction plus base.RunModuleRuntime handoff
// for registered standard Postgres-backed modules on the prepared validated
// HTTP router path.
func RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Validators any,
	ValidatedHandlers any,
	Router interface{ http.Handler },
](
	module base.Module,
	load func() (T, error),
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, Validators, error),
	generatedValidated func(*gorm.DB, Validators) (ValidatedHandlers, error),
	router func(Deps) (Router, error),
) error {
	runtime, err := NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(
		module,
		load,
		generatedCRUD,
		prepareDeps,
		generatedValidated,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers loads module
// config, opens Postgres, registers the module into a base.App, constructs
// generated CRUD handlers, prepares hook-aware CRUD inputs, binds the generated
// hook-aware handler set, and preserves that registration context on the
// returned runtime.
//
// Architecture role:
//   - Removes the repeated bootstrap shape
//     `NewGeneratedCRUDHandlers(db)` plus
//     `NewGeneratedHookedCRUDHandlers(db, hooks)`.
//   - Keeps the generated hook-aware CRUD handoff in base while module
//     bootstrap stays focused on business hook dependencies and router wiring.
func NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers[
	T any,
	CRUDHandlers any,
	Aux any,
	Hooks any,
	HookedHandlers any,
](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepare func(T, *gorm.DB, CRUDHandlers) (Aux, Hooks, error),
	generatedHooked func(*gorm.DB, Hooks) (HookedHandlers, error),
	build func(T, *gorm.DB, CRUDHandlers, Aux, HookedHandlers) (http.Handler, error),
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generatedCRUD,
		func(cfg T, db *gorm.DB, crud CRUDHandlers) (http.Handler, error) {
			aux, hooks, err := prepare(cfg, db, crud)
			if err != nil {
				return nil, err
			}
			hooked, err := generatedHooked(db, hooks)
			if err != nil {
				return nil, err
			}
			return build(cfg, db, crud, aux, hooked)
		},
	)
}

// NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter loads module
// config, opens Postgres, registers the module into a base.App, constructs
// generated CRUD handlers, prepares hook-aware CRUD inputs, prepares router
// deps, and lets base own the final deps-to-router handoff.
func NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter[
	T any,
	CRUDHandlers any,
	Aux any,
	Hooks any,
	HookedHandlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepare func(T, *gorm.DB, CRUDHandlers) (Aux, Hooks, error),
	generatedHooked func(*gorm.DB, Hooks) (HookedHandlers, error),
	buildDeps func(T, *gorm.DB, CRUDHandlers, Aux, HookedHandlers) (Deps, error),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generatedCRUD,
		prepare,
		generatedHooked,
		func(cfg T, db *gorm.DB, crud CRUDHandlers, aux Aux, hooked HookedHandlers) (http.Handler, error) {
			deps, err := buildDeps(cfg, db, crud, aux, hooked)
			if err != nil {
				return nil, err
			}
			return router(deps)
		},
	)
}

// NewLoadedRegisteredPostgresRuntimeWithGeneratedHookedCRUDRouter loads module
// config, opens Postgres, preserves registered base.App context, constructs
// generated CRUD handlers, prepares hook-aware CRUD inputs, prepares router
// deps, and lets base own the final deps-to-router handoff.
func NewLoadedRegisteredPostgresRuntimeWithGeneratedHookedCRUDRouter[
	T any,
	CRUDHandlers any,
	Aux any,
	Hooks any,
	HookedHandlers any,
	Deps any,
](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepare func(*base.App, T, *gorm.DB, CRUDHandlers) (Aux, Hooks, error),
	generatedHooked func(*gorm.DB, Hooks) (HookedHandlers, error),
	buildDeps func(*base.App, T, *gorm.DB, CRUDHandlers, Aux, HookedHandlers) (Deps, error),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generatedCRUD,
		func(app *base.App, cfg T, db *gorm.DB, crud CRUDHandlers) (http.Handler, error) {
			aux, hooks, err := prepare(app, cfg, db, crud)
			if err != nil {
				return nil, err
			}
			hooked, err := generatedHooked(db, hooks)
			if err != nil {
				return nil, err
			}
			deps, err := buildDeps(app, cfg, db, crud, aux, hooked)
			if err != nil {
				return nil, err
			}
			return router(deps)
		},
	)
}

// NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter loads
// module config, opens Postgres, constructs generated CRUD handlers, prepares
// carried route deps plus hooks, binds the generated hook-aware handler set
// onto those carried deps, and lets base own the final deps-to-router handoff.
//
// Architecture role:
//   - Removes the repeated two-phase bootstrap shape where the first closure
//     carries route deps forward and the second closure only attaches
//     generated CRUD + hook-aware handler sets before routing.
func NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter[
	T any,
	CRUDHandlers any,
	Deps any,
	Hooks any,
	HookedHandlers any,
](
	module base.Module,
	load func() (T, error),
	serverConfig func(T) httpx.ServerConfig,
	dsn func(T) string,
	debug func(T) bool,
	requiredHint string,
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, Hooks, error),
	generatedHooked func(*gorm.DB, Hooks) (HookedHandlers, error),
	bindGenerated func(*Deps, CRUDHandlers, HookedHandlers),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(
		module,
		load,
		serverConfig,
		dsn,
		debug,
		requiredHint,
		generatedCRUD,
		func(cfg T, db *gorm.DB, _ CRUDHandlers) (Deps, Hooks, error) {
			return prepareDeps(cfg, db)
		},
		generatedHooked,
		func(cfg T, db *gorm.DB, crud CRUDHandlers, deps Deps, hooked HookedHandlers) (Deps, error) {
			bindGenerated(&deps, crud, hooked)
			return deps, nil
		},
		router,
	)
}

// NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter
// removes the repeated cfg.HTTP / cfg.DB.DSN / cfg.Env==dev bootstrap glue for
// standard Postgres-backed modules on the prepared hooked router path.
func NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Hooks any,
	HookedHandlers any,
](
	module base.Module,
	load func() (T, error),
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, Hooks, error),
	generatedHooked func(*gorm.DB, Hooks) (HookedHandlers, error),
	bindGenerated func(*Deps, CRUDHandlers, HookedHandlers),
	router httpHandlerFactory[Deps],
) (*httpx.Runtime[T], error) {
	return NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		module,
		load,
		func(cfg T) httpx.ServerConfig { return cfg.RuntimeHTTPConfig() },
		func(cfg T) string { return cfg.RuntimePostgresDSN() },
		func(cfg T) bool { return cfg.RuntimePostgresDebug() },
		func() string {
			var zero T
			return zero.RuntimePostgresRequiredHint()
		}(),
		generatedCRUD,
		prepareDeps,
		generatedHooked,
		bindGenerated,
		router,
	)
}

// NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter
// owns the standard generated hooked-CRUD handler binding plus deps-to-router
// handoff for Postgres-backed modules.
func NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Hooks any,
	HookedHandlers any,
	Router interface{ http.Handler },
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, Hooks, error),
	hooked func(*gorm.DB, Hooks) (HookedHandlers, error),
	router func(Deps) (Router, error),
) (*httpx.Runtime[T], error) {
	return NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		module,
		load,
		generated,
		prepareDeps,
		hooked,
		BindGeneratedHookedCRUDHandlers[Deps, CRUDHandlers, HookedHandlers],
		HTTPHandlerErrorFactory(router),
	)
}

// RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDModule
// removes the repeated runtime construction plus base.RunModuleRuntime handoff
// for standard Postgres-backed modules on the prepared hooked router path.
func RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDModule[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Hooks any,
	HookedHandlers any,
](
	module base.Module,
	load func() (T, error),
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, Hooks, error),
	generatedHooked func(*gorm.DB, Hooks) (HookedHandlers, error),
	bindGenerated func(*Deps, CRUDHandlers, HookedHandlers),
	router httpHandlerFactory[Deps],
) error {
	runtime, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		module,
		load,
		generatedCRUD,
		prepareDeps,
		generatedHooked,
		bindGenerated,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule
// removes the remaining internal/bootstrap passthrough for standard
// Postgres-backed modules that need generated CRUD handlers plus prepared deps
// and hooked CRUD handlers, and whose router constructor returns an HTTP
// handler plus error.
func RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Hooks any,
	HookedHandlers any,
	Router interface{ http.Handler },
](
	module base.Module,
	load func() (T, error),
	generated func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(T, *gorm.DB) (Deps, Hooks, error),
	hooked func(*gorm.DB, Hooks) (HookedHandlers, error),
	router func(Deps) (Router, error),
) error {
	runtime, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(
		module,
		load,
		generated,
		prepareDeps,
		hooked,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}

// NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter
// preserves registered base.App context for standard Postgres-backed modules
// that need generated CRUD handlers, prepared deps plus hooks, generated
// hook-aware CRUD handlers, and a router constructor that returns
// (http.Handler, error).
func NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Hooks any,
	HookedHandlers any,
	Router interface{ http.Handler },
](
	module base.Module,
	load func() (T, error),
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, Hooks, error),
	generatedHooked func(*gorm.DB, Hooks) (HookedHandlers, error),
	router func(Deps) (Router, error),
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredPostgresRuntimeWithGeneratedHookedCRUDRouter(
		module,
		load,
		func(cfg T) httpx.ServerConfig { return cfg.RuntimeHTTPConfig() },
		func(cfg T) string { return cfg.RuntimePostgresDSN() },
		func(cfg T) bool { return cfg.RuntimePostgresDebug() },
		func() string {
			var zero T
			return zero.RuntimePostgresRequiredHint()
		}(),
		generatedCRUD,
		func(app *base.App, cfg T, db *gorm.DB, _ CRUDHandlers) (Deps, Hooks, error) {
			return prepareDeps(app, cfg, db)
		},
		generatedHooked,
		func(_ *base.App, _ T, _ *gorm.DB, crud CRUDHandlers, deps Deps, hooked HookedHandlers) (Deps, error) {
			BindGeneratedHookedCRUDHandlers(&deps, crud, hooked)
			return deps, nil
		},
		HTTPHandlerErrorFactory(router),
	)
}

// RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule
// removes the remaining lifecycle handoff boilerplate for standard
// Postgres-backed modules that need registered app context plus prepared deps,
// generated CRUD handlers, generated hook-aware CRUD handlers, and a router
// constructor that returns (http.Handler, error).
func RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule[
	T StandardPostgresRuntimeConfig,
	CRUDHandlers any,
	Deps any,
	Hooks any,
	HookedHandlers any,
	Router interface{ http.Handler },
](
	module base.Module,
	load func() (T, error),
	generatedCRUD func(*gorm.DB) (CRUDHandlers, error),
	prepareDeps func(*base.App, T, *gorm.DB) (Deps, Hooks, error),
	generatedHooked func(*gorm.DB, Hooks) (HookedHandlers, error),
	router func(Deps) (Router, error),
) error {
	runtime, err := NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(
		module,
		load,
		generatedCRUD,
		prepareDeps,
		generatedHooked,
		router,
	)
	if err != nil {
		return err
	}
	return base.RunModuleRuntime(module, runtime)
}
