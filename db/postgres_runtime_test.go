package db

import (
	"io/fs"
	"net/http"
	"os"
	"testing"
	"testing/fstest"
	"time"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/httpx"
	"gorm.io/gorm"
)

type standardTestConfig struct{}

func (standardTestConfig) RuntimeHTTPConfig() httpx.ServerConfig { return httpxTestServerConfig() }
func (standardTestConfig) RuntimePostgresDSN() string            { return "" }
func (standardTestConfig) RuntimePostgresDebug() bool            { return false }
func (standardTestConfig) RuntimePostgresRequiredHint() string   { return "APP_DB_DSN is required" }

func TestStandardPostgresRuntimeSettings(t *testing.T) {
	cfg := StandardPostgresRuntimeSettings{
		Env:          "dev",
		HTTP:         httpxTestServerConfig(),
		DB:           StandardPostgresDBConfig{DSN: "postgres://example"},
		RequiredHint: "APP_DB_DSN is required",
	}

	if got := cfg.RuntimeHTTPConfig(); got.Addr != httpxTestServerConfig().Addr {
		t.Fatalf("RuntimeHTTPConfig addr = %q", got.Addr)
	}
	if got := cfg.RuntimePostgresDSN(); got != "postgres://example" {
		t.Fatalf("RuntimePostgresDSN = %q", got)
	}
	if got := cfg.RuntimePostgresDebug(); !got {
		t.Fatalf("RuntimePostgresDebug = %v", got)
	}
	if got := cfg.RuntimePostgresRequiredHint(); got != "APP_DB_DSN is required" {
		t.Fatalf("RuntimePostgresRequiredHint = %q", got)
	}
}

func TestLoadStandardPostgresRuntimeSettings(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("APP_DB_DSN", "postgres://example")

	cfg, err := LoadStandardPostgresRuntimeSettings(StandardPostgresRuntimeLoadOptions{
		DefaultAddr:  ":8080",
		RequiredHint: "APP_DB_DSN is required",
		DSNEnvKeys:   []string{"APP_DB_DSN", "DB_DSN"},
		RequireDSN:   true,
	})
	if err != nil {
		t.Fatalf("LoadStandardPostgresRuntimeSettings: %v", err)
	}
	if cfg.Env != "dev" {
		t.Fatalf("Env = %q", cfg.Env)
	}
	if cfg.HTTP.Addr == "" {
		t.Fatalf("HTTP.Addr = %q", cfg.HTTP.Addr)
	}
	if cfg.DB.DSN != "postgres://example" {
		t.Fatalf("DB.DSN = %q", cfg.DB.DSN)
	}
	if cfg.RequiredHint != "APP_DB_DSN is required" {
		t.Fatalf("RequiredHint = %q", cfg.RequiredHint)
	}
}

func TestLoadStandardPostgresRuntimeSettingsRequiresDSN(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	os.Unsetenv("APP_DB_DSN")
	os.Unsetenv("DB_DSN")

	_, err := LoadStandardPostgresRuntimeSettings(StandardPostgresRuntimeLoadOptions{
		DefaultAddr:  ":8080",
		RequiredHint: "APP_DB_DSN is required",
		DSNEnvKeys:   []string{"APP_DB_DSN", "DB_DSN"},
		RequireDSN:   true,
	})
	if err == nil || err.Error() != "APP_DB_DSN is required" {
		t.Fatalf("expected missing DSN error, got %v", err)
	}
}

func TestNewPostgresRuntimeRejectsEmptyDSN(t *testing.T) {
	type cfg struct{}

	_, err := NewPostgresRuntime(cfg{}, httpxTestServerConfig(), "", false, "APP_DB_DSN is required", func(*gorm.DB) (http.Handler, error) {
		return http.NewServeMux(), nil
	})
	if err == nil || err.Error() != "APP_DB_DSN is required" {
		t.Fatalf("expected missing DSN error, got %v", err)
	}
}

func TestNewRegisteredPostgresRuntimeRejectsNilModule(t *testing.T) {
	type cfg struct{}

	_, err := NewRegisteredPostgresRuntime[cfg](nil, cfg{}, httpxTestServerConfig(), "", false, "APP_DB_DSN is required", func(*base.App, *gorm.DB) (http.Handler, error) {
		return http.NewServeMux(), nil
	})
	if err == nil || err.Error() != "module is nil" {
		t.Fatalf("expected nil module error, got %v", err)
	}
}

func TestNewRegisteredPostgresRuntimeRejectsEmptyDSNAfterRegistration(t *testing.T) {
	type cfg struct{}

	_, err := NewRegisteredPostgresRuntime(testBaseModule{name: "example"}, cfg{}, httpxTestServerConfig(), "", false, "APP_DB_DSN is required", func(*base.App, *gorm.DB) (http.Handler, error) {
		return http.NewServeMux(), nil
	})
	if err == nil || err.Error() != "APP_DB_DSN is required" {
		t.Fatalf("expected missing DSN error, got %v", err)
	}
}

func TestNewLoadedRegisteredPostgresRuntimePropagatesLoadError(t *testing.T) {
	type cfg struct{}

	_, err := NewLoadedRegisteredPostgresRuntime(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*base.App, cfg, *gorm.DB) (http.Handler, error) {
			return http.NewServeMux(), nil
		},
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedModulePostgresRuntimePropagatesLoadError(t *testing.T) {
	type cfg struct{}

	_, err := NewLoadedModulePostgresRuntime(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(cfg, *gorm.DB) (http.Handler, error) {
			return http.NewServeMux(), nil
		},
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedModulePostgresRuntimeWithRouterPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type deps struct{}

	_, err := NewLoadedModulePostgresRuntimeWithRouter(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(cfg, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardModulePostgresRuntimeWithRouterPropagatesLoadError(t *testing.T) {
	type deps struct{}

	_, err := NewLoadedStandardModulePostgresRuntimeWithRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardModulePostgresRuntimeWithRouterPropagatesLoadError(t *testing.T) {
	type deps struct{}

	err := RunLoadedStandardModulePostgresRuntimeWithRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardRegisteredPostgresRuntimeWithRouterPropagatesLoadError(t *testing.T) {
	type deps struct{}

	_, err := NewLoadedStandardRegisteredPostgresRuntimeWithRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardRegisteredPostgresRuntimeWithRouterPropagatesLoadError(t *testing.T) {
	type deps struct{}

	err := RunLoadedStandardRegisteredPostgresRuntimeWithRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPRouterValuePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPRouterValue(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(deps) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValuePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	err := RunLoadedStandardRegisteredPostgresRuntimeWithGeneratedCRUDHTTPModuleValue(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(deps) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlersPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}

	_, err := NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDHandlers(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, cfg, *gorm.DB, generated) (http.Handler, error) {
			return http.NewServeMux(), nil
		},
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouter(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, cfg, *gorm.DB, generated) (deps, error) { return deps{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlersPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}

	_, err := NewLoadedModulePostgresRuntimeWithGeneratedCRUDHandlers(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(cfg, *gorm.DB, generated) (http.Handler, error) {
			return http.NewServeMux(), nil
		},
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedModulePostgresRuntimeWithGeneratedCRUDRouterPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedModulePostgresRuntimeWithGeneratedCRUDRouter(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(cfg, *gorm.DB, generated) (deps, error) { return deps{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouterPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(cfg, *gorm.DB) (deps, error) { return deps{}, nil },
		func(*deps, generated) {},
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouterPropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(*deps, generated) {},
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterPropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) (*http.ServeMux, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValuePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPRouterValuePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPRouterValue(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(deps) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValuePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	err := RunLoadedStandardModulePostgresRuntimeWithGeneratedCRUDHTTPModuleValue(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(deps) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfigPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedRegisteredPostgresRuntimeWithGeneratedCRUDRouterWithConfig(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, cfg, *gorm.DB, generated) (deps, error) { return deps{}, nil },
		func(deps, cfg) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfigPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, cfg, *gorm.DB) (deps, error) { return deps{}, nil },
		func(*deps, generated) {},
		func(deps, cfg) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfigPropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDRouterWithConfig(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(*deps, generated) {},
		func(deps, standardTestConfig) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfigPropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterWithConfig(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps, standardTestConfig) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterPropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValuePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	_, err := NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPRouterValue(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfigPropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	err := RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleWithConfig(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps, standardTestConfig) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValuePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	err := RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModulePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	err := RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedCRUDHTTPModule(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValuePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	err := RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModuleValue(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) http.Handler { return http.NewServeMux() },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModulePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}

	err := RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedCRUDHTTPModule(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, error) { return deps{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModulePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}
	type hooks struct{}
	type hooked struct{}

	err := RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, hooks, error) { return deps{}, hooks{}, nil },
		func(*gorm.DB, hooks) (hooked, error) { return hooked{}, nil },
		func(deps) (*http.ServeMux, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouterPropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}
	type hooks struct{}
	type hooked struct{}

	_, err := NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, hooks, error) { return deps{}, hooks{}, nil },
		func(*gorm.DB, hooks) (hooked, error) { return hooked{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouterPropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}
	type validators struct{}
	type validated struct{}

	_, err := NewLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, validators, error) {
			return deps{}, validators{}, nil
		},
		func(*gorm.DB, validators) (validated, error) { return validated{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModulePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}
	type validators struct{}
	type validated struct{}

	err := RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, validators, error) {
			return deps{}, validators{}, nil
		},
		func(*gorm.DB, validators) (validated, error) { return validated{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModulePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}
	type hooks struct{}
	type hooked struct{}

	err := RunLoadedStandardRegisteredPostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPModule(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(*base.App, standardTestConfig, *gorm.DB) (deps, hooks, error) { return deps{}, hooks{}, nil },
		func(*gorm.DB, hooks) (hooked, error) { return hooked{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestHTTPHandlerValueFactory(t *testing.T) {
	handler := http.NewServeMux()
	got, err := HTTPHandlerValueFactory(func(string) http.Handler {
		return handler
	})("deps")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != handler {
		t.Fatal("expected original handler")
	}
}

func TestHTTPHandlerErrorFactory(t *testing.T) {
	handler := http.NewServeMux()
	got, err := HTTPHandlerErrorFactory(func(string) (*http.ServeMux, error) {
		return handler, nil
	})("deps")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != handler {
		t.Fatal("expected original handler")
	}
}

func TestNewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlersPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}
	type aux struct{}
	type validators struct{}
	type validated struct{}

	_, err := NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDHandlers(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(cfg, *gorm.DB, generated) (aux, validators, error) { return aux{}, validators{}, nil },
		func(*gorm.DB, validators) (validated, error) { return validated{}, nil },
		func(cfg, *gorm.DB, generated, aux, validated) (http.Handler, error) {
			return http.NewServeMux(), nil
		},
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouterPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}
	type aux struct{}
	type validators struct{}
	type validated struct{}
	type deps struct{}

	_, err := NewLoadedModulePostgresRuntimeWithGeneratedValidatedCRUDRouter(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(cfg, *gorm.DB, generated) (aux, validators, error) { return aux{}, validators{}, nil },
		func(*gorm.DB, validators) (validated, error) { return validated{}, nil },
		func(cfg, *gorm.DB, generated, aux, validated) (deps, error) { return deps{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouterPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}
	type deps struct{}
	type validators struct{}
	type validated struct{}

	_, err := NewLoadedModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(cfg, *gorm.DB) (deps, validators, error) { return deps{}, validators{}, nil },
		func(*gorm.DB, validators) (validated, error) { return validated{}, nil },
		func(*deps, generated, validated) {},
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouterPropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}
	type validators struct{}
	type validated struct{}

	_, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, validators, error) { return deps{}, validators{}, nil },
		func(*gorm.DB, validators) (validated, error) { return validated{}, nil },
		func(*deps, generated, validated) {},
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouterPropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}
	type validators struct{}
	type validated struct{}

	_, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, validators, error) { return deps{}, validators{}, nil },
		func(*gorm.DB, validators) (validated, error) { return validated{}, nil },
		func(deps) (*http.ServeMux, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDModulePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}
	type validators struct{}
	type validated struct{}

	err := RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDModule(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, validators, error) { return deps{}, validators{}, nil },
		func(*gorm.DB, validators) (validated, error) { return validated{}, nil },
		func(*deps, generated, validated) {},
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModulePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}
	type validators struct{}
	type validated struct{}

	err := RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedValidatedCRUDHTTPModule(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, validators, error) { return deps{}, validators{}, nil },
		func(*gorm.DB, validators) (validated, error) { return validated{}, nil },
		func(deps) (*http.ServeMux, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlersPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}
	type aux struct{}
	type hooks struct{}
	type hooked struct{}

	_, err := NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDHandlers(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(cfg, *gorm.DB, generated) (aux, hooks, error) { return aux{}, hooks{}, nil },
		func(*gorm.DB, hooks) (hooked, error) { return hooked{}, nil },
		func(cfg, *gorm.DB, generated, aux, hooked) (http.Handler, error) {
			return http.NewServeMux(), nil
		},
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouterPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}
	type aux struct{}
	type hooks struct{}
	type hooked struct{}
	type deps struct{}

	_, err := NewLoadedModulePostgresRuntimeWithGeneratedHookedCRUDRouter(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(cfg, *gorm.DB, generated) (aux, hooks, error) { return aux{}, hooks{}, nil },
		func(*gorm.DB, hooks) (hooked, error) { return hooked{}, nil },
		func(cfg, *gorm.DB, generated, aux, hooked) (deps, error) { return deps{}, nil },
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouterPropagatesLoadError(t *testing.T) {
	type cfg struct{}
	type generated struct{}
	type deps struct{}
	type hooks struct{}
	type hooked struct{}

	_, err := NewLoadedModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		testBaseModule{name: "example"},
		func() (cfg, error) { return cfg{}, http.ErrNoCookie },
		func(cfg) httpx.ServerConfig { return httpxTestServerConfig() },
		func(cfg) string { return "" },
		func(cfg) bool { return false },
		"APP_DB_DSN is required",
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(cfg, *gorm.DB) (deps, hooks, error) { return deps{}, hooks{}, nil },
		func(*gorm.DB, hooks) (hooked, error) { return hooked{}, nil },
		func(*deps, generated, hooked) {},
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouterPropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}
	type hooks struct{}
	type hooked struct{}

	_, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, hooks, error) { return deps{}, hooks{}, nil },
		func(*gorm.DB, hooks) (hooked, error) { return hooked{}, nil },
		func(*deps, generated, hooked) {},
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestNewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouterPropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}
	type hooks struct{}
	type hooked struct{}

	_, err := NewLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDHTTPRouter(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, hooks, error) { return deps{}, hooks{}, nil },
		func(*gorm.DB, hooks) (hooked, error) { return hooked{}, nil },
		func(deps) (*http.ServeMux, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDModulePropagatesLoadError(t *testing.T) {
	type generated struct{}
	type deps struct{}
	type hooks struct{}
	type hooked struct{}

	err := RunLoadedStandardModulePostgresRuntimeWithPreparedGeneratedHookedCRUDModule(
		testBaseModule{name: "example"},
		func() (standardTestConfig, error) { return standardTestConfig{}, http.ErrNoCookie },
		func(*gorm.DB) (generated, error) { return generated{}, nil },
		func(standardTestConfig, *gorm.DB) (deps, hooks, error) { return deps{}, hooks{}, nil },
		func(*gorm.DB, hooks) (hooked, error) { return hooked{}, nil },
		func(*deps, generated, hooked) {},
		func(deps) (http.Handler, error) { return http.NewServeMux(), nil },
	)
	if err == nil || err != http.ErrNoCookie {
		t.Fatalf("expected load error, got %v", err)
	}
}

type testBaseModule struct {
	name string
}

func (m testBaseModule) Name() string { return m.name }
func (testBaseModule) Resources() []basemetadata.ResourceDefinition {
	return nil
}
func (testBaseModule) Register(*base.App) error { return nil }
func (testBaseModule) Migrations() fs.FS {
	return fstest.MapFS{"000001_test.up.sql": &fstest.MapFile{Data: []byte("-- test")}}
}

func httpxTestServerConfig() httpx.ServerConfig {
	return httpx.ServerConfig{
		Addr:            "127.0.0.1:0",
		ReadTimeout:     time.Second,
		WriteTimeout:    time.Second,
		IdleTimeout:     time.Second,
		ShutdownTimeout: time.Second,
		MaxHeaderBytes:  1024,
		MaxBodyBytes:    1024,
	}
}
