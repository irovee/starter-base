package httpx

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	baseenv "github.com/irovee/starter-base/env"
	baseerrors "github.com/irovee/starter-base/errors"
)

// ServerConfig defines HTTP server settings.
//
// Architecture role:
//   - Centralizes runtime HTTP limits and timeouts so handlers and resources do
//     not own server lifecycle policy.
//   - MaxBodyBytes also feeds the base JSON binder default.
type ServerConfig struct {
	Addr            string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
	MaxBodyBytes    int64
	MaxHeaderBytes  int
}

// LoadServerConfigStrict loads server settings and returns invalid environment
// values as configuration errors.
//
// Failure scenarios:
//   - Invalid duration, integer, or missing required server setting.
//   - Invalid configuration shape rejected by ValidateServerConfig.
//
// AI-MAINTENANCE-NOTE:
// Keep environment parsing explicit. Do not add fallback environment key
// guessing because deployment contracts should be visible.
func LoadServerConfigStrict() (ServerConfig, error) {
	return LoadServerConfigStrictWithDefaultAddr(":8080")
}

// LoadServerConfigStrictWithDefaultAddr loads server settings with a
// service-specific default address.
//
// Architecture:
//   - HTTP_ADDR remains the deployment override.
//   - Runnable modules pass unique defaults so local multi-service startup does
//     not require every process to set HTTP_ADDR manually.
//
// AI-MAINTENANCE-NOTE:
// Keep module defaults centralized in each module's config package and document
// assigned ports in docs/PORTS.md before adding a new runnable service.
func LoadServerConfigStrictWithDefaultAddr(defaultAddr string) (ServerConfig, error) {
	defaultAddr = strings.TrimSpace(defaultAddr)
	if defaultAddr == "" {
		defaultAddr = ":8080"
	}

	// base:allow-incomplete-server-config
	cfg := ServerConfig{Addr: baseenv.String("HTTP_ADDR", defaultAddr)}
	var err error
	if cfg.ReadTimeout, err = baseenv.Duration("HTTP_READ_TIMEOUT", 10*time.Second); err != nil {
		return ServerConfig{}, err
	}
	if cfg.WriteTimeout, err = baseenv.Duration("HTTP_WRITE_TIMEOUT", 10*time.Second); err != nil {
		return ServerConfig{}, err
	}
	if cfg.IdleTimeout, err = baseenv.Duration("HTTP_IDLE_TIMEOUT", 60*time.Second); err != nil {
		return ServerConfig{}, err
	}
	if cfg.ShutdownTimeout, err = baseenv.Duration("HTTP_SHUTDOWN_TIMEOUT", 10*time.Second); err != nil {
		return ServerConfig{}, err
	}
	if cfg.MaxBodyBytes, err = baseenv.Int64("HTTP_MAX_BODY_BYTES", DefaultMaxJSONBodyBytes); err != nil {
		return ServerConfig{}, err
	}
	maxHeaderBytes, err := baseenv.Int64("HTTP_MAX_HEADER_BYTES", http.DefaultMaxHeaderBytes)
	if err != nil {
		return ServerConfig{}, err
	}
	cfg.MaxHeaderBytes = int(maxHeaderBytes)
	if err := ValidateServerConfig(cfg); err != nil {
		return ServerConfig{}, err
	}
	return cfg, nil
}

// ValidateServerConfig validates required HTTP server settings.
//
// Security:
//   - Positive read/write/header/body limits prevent accidentally unbounded
//     public HTTP surfaces.
func ValidateServerConfig(cfg ServerConfig) error {
	if cfg.Addr == "" {
		return baseerrors.New(baseerrors.KindValidation, "http addr is required", nil)
	}
	if cfg.ReadTimeout <= 0 {
		return baseerrors.New(baseerrors.KindValidation, "http read timeout must be positive", nil)
	}
	if cfg.WriteTimeout <= 0 {
		return baseerrors.New(baseerrors.KindValidation, "http write timeout must be positive", nil)
	}
	if cfg.IdleTimeout <= 0 {
		return baseerrors.New(baseerrors.KindValidation, "http idle timeout must be positive", nil)
	}
	if cfg.ShutdownTimeout < 0 {
		return baseerrors.New(baseerrors.KindValidation, "http shutdown timeout cannot be negative", nil)
	}
	if cfg.MaxBodyBytes <= 0 {
		return baseerrors.New(baseerrors.KindValidation, "http max body bytes must be positive", nil)
	}
	if cfg.MaxHeaderBytes <= 0 {
		return baseerrors.New(baseerrors.KindValidation, "http max header bytes must be positive", nil)
	}
	return nil
}

// NewServer constructs an HTTP server from the base config.
//
// Side effects:
//   - Updates the process default JSON body limit used by base bind helpers.
func NewServer(cfg ServerConfig, handler http.Handler) *http.Server {
	SetDefaultMaxBodyBytes(cfg.MaxBodyBytes)
	return &http.Server{
		Addr:           cfg.Addr,
		Handler:        handler,
		ReadTimeout:    cfg.ReadTimeout,
		WriteTimeout:   cfg.WriteTimeout,
		IdleTimeout:    cfg.IdleTimeout,
		MaxHeaderBytes: cfg.MaxHeaderBytes,
	}
}

// Serve starts srv and gracefully shuts it down when ctx is canceled.
//
// ARCHITECTURE-CONTRACT:
// Server lifecycle belongs at bootstrap/runtime boundaries. Resource handlers
// must not own signal handling or graceful shutdown.
func Serve(ctx context.Context, srv *http.Server, logger Logger) error {
	return ServeWithShutdownTimeout(ctx, srv, 10*time.Second, logger)
}

// ServeWithShutdownTimeout starts srv and gracefully shuts it down when ctx is
// canceled.
//
// Failure scenarios:
//   - Nil server.
//   - ListenAndServe error other than http.ErrServerClosed.
//   - Shutdown timeout or shutdown failure.
func ServeWithShutdownTimeout(ctx context.Context, srv *http.Server, shutdown time.Duration, logger Logger) error {
	if srv == nil {
		return baseerrors.New(baseerrors.KindValidation, "http server is required", nil)
	}
	if shutdown <= 0 {
		shutdown = 10 * time.Second
	}
	logger = normalizeLogger(logger)
	errCh := make(chan error, 1)
	go func() {
		err := srv.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errCh <- err
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info(ctx, "http server shutdown requested", map[string]any{"addr": srv.Addr})
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdown)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error(ctx, "http server shutdown failed", map[string]any{"addr": srv.Addr, "err": err})
			return err
		}
		return <-errCh
	}
}

// ServeWithSignals starts srv and cancels it when one of signals arrives.
//
// Extension:
//   - Binaries can pass custom signal sets for tests or platform-specific
//     process managers while keeping shutdown behavior centralized.
func ServeWithSignals(srv *http.Server, shutdown time.Duration, logger Logger, signals ...os.Signal) error {
	if len(signals) == 0 {
		signals = defaultShutdownSignals()
	}
	ctx, stop := signal.NotifyContext(context.Background(), signals...)
	defer stop()
	return ServeWithShutdownTimeout(ctx, srv, shutdown, logger)
}

// RunServerWithSignals starts a module server with the base lifecycle policy.
//
// Architecture role:
//   - Keeps binary entrypoints thin.
//   - Centralizes listen logging, signal handling, and graceful shutdown.
//   - Preserves module-specific dependency wiring until bootstrap moves fully
//     into base.App.
//
// Extension:
//   - Modules should call this from cmd/server after their current bootstrap
//     constructs the server.
//   - Do not call http.Server.ListenAndServe directly from module binaries.
func RunServerWithSignals(module string, srv *http.Server, shutdown time.Duration) error {
	return RunServerWithSignalsAndBackground(module, srv, shutdown)
}

// RunServerWithSignalsAndBackground starts the HTTP server and long-running
// module services under one signal context. Any unexpected component failure
// cancels the complete runtime.
func RunServerWithSignalsAndBackground(module string, srv *http.Server, shutdown time.Duration, services ...BackgroundService) error {
	logger := normalizeLogger(nil)
	if srv != nil {
		logger.Info(context.Background(), module+" server listening", map[string]any{"addr": srv.Addr})
	}
	for _, service := range services {
		if service == nil || service.Name() == "" {
			return baseerrors.New(baseerrors.KindValidation, "background service name is required", nil)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), defaultShutdownSignals()...)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	type result struct {
		name string
		err  error
	}
	results := make(chan result, len(services)+1)
	go func() {
		results <- result{name: "http", err: ServeWithShutdownTimeout(ctx, srv, shutdown, logger)}
	}()
	for _, service := range services {
		service := service
		logger.Info(ctx, module+" background service starting", map[string]any{"service": service.Name()})
		go func() {
			results <- result{name: service.Name(), err: service.Run(ctx)}
		}()
	}

	first := <-results
	if first.err == nil && ctx.Err() == nil {
		first.err = baseerrors.New(baseerrors.KindInternal, first.name+" stopped unexpectedly", nil)
	}
	cancel()
	for range services {
		<-results
	}
	if errors.Is(first.err, context.Canceled) && ctx.Err() != nil {
		return nil
	}
	return first.err
}

func defaultShutdownSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}
