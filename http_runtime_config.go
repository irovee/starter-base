package base

import (
	"fmt"
	"net/http"

	"github.com/irovee/starter-base/httpx"
)

// StandardHTTPRuntimeConfig is the canonical config-side contract for
// zero-dependency HTTP modules that only need standard HTTP server loading.
type StandardHTTPRuntimeConfig interface {
	RuntimeHTTPConfig() httpx.ServerConfig
}

// StandardHTTPRuntimeSettings is the canonical embedded runtime-config block
// for zero-dependency HTTP modules that only need standard HTTP server
// loading.
type StandardHTTPRuntimeSettings struct {
	HTTP httpx.ServerConfig
}

func (c StandardHTTPRuntimeSettings) RuntimeHTTPConfig() httpx.ServerConfig {
	return c.HTTP
}

// LoadStandardHTTPRuntimeSettings owns the repeated zero-dependency HTTP
// module config path: strict HTTP server loading with a module default
// address.
func LoadStandardHTTPRuntimeSettings(defaultAddr string) (StandardHTTPRuntimeSettings, error) {
	httpCfg, err := httpx.LoadServerConfigStrictWithDefaultAddr(defaultAddr)
	if err != nil {
		return StandardHTTPRuntimeSettings{}, err
	}
	if httpCfg.Addr == "" {
		return StandardHTTPRuntimeSettings{}, fmt.Errorf("HTTP_ADDR cannot be empty")
	}
	return StandardHTTPRuntimeSettings{HTTP: httpCfg}, nil
}

// NewLoadedStandardRegisteredHTTPRuntime removes the repeated cfg.HTTP
// selector handoff for zero-dependency HTTP modules that use the standard
// embedded HTTP runtime settings.
func NewLoadedStandardRegisteredHTTPRuntime[T StandardHTTPRuntimeConfig](
	module Module,
	load func() (T, error),
	fallbackHandler http.Handler,
) (*httpx.Runtime[T], error) {
	return NewLoadedRegisteredHTTPRuntime(module, load, func(cfg T) httpx.ServerConfig {
		return cfg.RuntimeHTTPConfig()
	}, fallbackHandler)
}

// RunLoadedStandardRegisteredHTTPModule removes the repeated cfg.HTTP selector
// handoff from zero-dependency module cmd/server entrypoints.
func RunLoadedStandardRegisteredHTTPModule[T StandardHTTPRuntimeConfig](
	module Module,
	load func() (T, error),
	fallbackHandler http.Handler,
) error {
	runtime, err := NewLoadedStandardRegisteredHTTPRuntime(module, load, fallbackHandler)
	if err != nil {
		return err
	}
	return RunRegisteredRuntime(runtime)
}
