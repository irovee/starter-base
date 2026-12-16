package httpx

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

// BackgroundService is a long-running process component managed by the same
// signal context and shutdown policy as the module HTTP server.
type BackgroundService interface {
	Name() string
	Run(context.Context) error
}

// BackgroundServiceFunc adapts a function into a named background service.
type BackgroundServiceFunc struct {
	ServiceName string
	RunFunc     func(context.Context) error
}

func (s BackgroundServiceFunc) Name() string { return strings.TrimSpace(s.ServiceName) }

func (s BackgroundServiceFunc) Run(ctx context.Context) error {
	if s.RunFunc == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	return s.RunFunc(ctx)
}

// Runtime is the base-owned HTTP runtime shape used by module bootstraps.
//
// Architecture role:
//   - Keeps module bootstrap packages from redefining the same App struct.
//   - Preserves module-specific configuration types while base owns the
//     server field and construction path.
//   - Provides the migration bridge toward a fully base-owned app runner.
//
// Extension:
//   - Modules should alias this type as their bootstrap App.
//   - Do not add module-specific fields here; compose extra dependencies in
//     module wiring before creating the Runtime.
type Runtime[T any] struct {
	Config          T
	Server          *http.Server
	ShutdownTimeout time.Duration
	Registration    any
	Background      []BackgroundService
	Cleanup         []func()
	closeOnce       sync.Once
}

// NewRuntime creates the standard module HTTP runtime.
func NewRuntime[T any](cfg T, serverConfig ServerConfig, handler http.Handler) *Runtime[T] {
	return &Runtime[T]{
		Config:          cfg,
		Server:          NewServer(serverConfig, handler),
		ShutdownTimeout: serverConfig.ShutdownTimeout,
	}
}

// AddBackground registers a long-running service for base-owned lifecycle
// management. Bootstrap code may wire dependencies, but must not start the
// service itself.
func (r *Runtime[T]) AddBackground(services ...BackgroundService) {
	if r == nil {
		return
	}
	r.Background = append(r.Background, services...)
}

// NewRuntimeWithRegistration creates the standard module runtime and preserves
// an optional base-owned registration context for later lifecycle handoff.
func NewRuntimeWithRegistration[T any](cfg T, serverConfig ServerConfig, handler http.Handler, registration any) *Runtime[T] {
	runtime := NewRuntime(cfg, serverConfig, handler)
	runtime.Registration = registration
	if owner, ok := registration.(interface{ Close() }); ok {
		runtime.Cleanup = append(runtime.Cleanup, owner.Close)
	}
	return runtime
}

func (r *Runtime[T]) Close() {
	if r != nil {
		r.closeOnce.Do(func() {
			for i := len(r.Cleanup) - 1; i >= 0; i-- {
				if r.Cleanup[i] != nil {
					r.Cleanup[i]()
				}
			}
		})
	}
}
