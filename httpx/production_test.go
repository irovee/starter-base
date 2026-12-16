package httpx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestBindJSONBodyWithOptionsRejectsLargeBody(t *testing.T) {
	c := bindTestContext(`{"document_id":"` + strings.Repeat("x", 64) + `"}`)

	var req bindTestRequest
	_, err := BindJSONBodyWithOptions(c, &req, BindOptions{MaxBodyBytes: 16})
	if err == nil {
		t.Fatal("expected body limit error")
	}
	if !strings.Contains(err.Error(), "request body too large") {
		t.Fatalf("expected body too large error, got %v", err)
	}
}

func TestBindJSONBodyUsesConfiguredDefaultBodyLimit(t *testing.T) {
	SetDefaultMaxBodyBytes(16)
	t.Cleanup(func() { SetDefaultMaxBodyBytes(DefaultMaxJSONBodyBytes) })
	c := bindTestContext(`{"document_id":"` + strings.Repeat("x", 64) + `"}`)

	var req bindTestRequest
	_, err := BindJSONBody(c, &req)
	if err == nil {
		t.Fatal("expected configured default body limit error")
	}
}

func TestLoggingWithLoggerCapturesRequestFields(t *testing.T) {
	var got map[string]any
	logger := LoggerFunc{
		InfoFunc: func(_ context.Context, _ string, fields map[string]any) {
			got = fields
		},
	}
	handler := LoggingWithLogger(logger)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("ok"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req = req.WithContext(WithRequestID(req.Context(), "rid-1"))
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if got["rid"] != "rid-1" || got["method"] != http.MethodGet || got["path"] != "/health" {
		t.Fatalf("expected request fields, got %#v", got)
	}
	if got["status"] != http.StatusAccepted {
		t.Fatalf("expected status, got %#v", got)
	}
	if got["bytes"] != 2 {
		t.Fatalf("expected bytes, got %#v", got)
	}
}

func TestLoggingGinCapturesRequestFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var got map[string]any
	logger := LoggerFunc{
		InfoFunc: func(_ context.Context, _ string, fields map[string]any) {
			got = fields
		},
	}
	r := gin.New()
	r.Use(RequestIDGin(), LoggingGin(logger))
	r.GET("/gin", func(c *gin.Context) {
		c.String(http.StatusCreated, "ok")
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/gin", nil)
	req.Header.Set(HeaderRequestID, "rid-gin")
	r.ServeHTTP(rec, req)

	if got["rid"] != "rid-gin" || got["status"] != http.StatusCreated {
		t.Fatalf("expected gin request fields, got %#v", got)
	}
}

func TestLoggingGinRecordsMetrics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var countName string
	var durationName string
	metrics := MetricsFunc{
		CountFunc: func(_ context.Context, name string, _ int64, _ map[string]any) {
			countName = name
		},
		ObserveDurationFunc: func(_ context.Context, name string, _ time.Duration, _ map[string]any) {
			durationName = name
		},
	}
	r := gin.New()
	r.Use(LoggingGinWithObservability(nil, metrics))
	r.GET("/metrics", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if countName != "http_requests_total" || durationName != "http_request_duration" {
		t.Fatalf("expected request metrics, got count=%q duration=%q", countName, durationName)
	}
}

func TestRecoveryWithLoggerWritesSafeError(t *testing.T) {
	var got map[string]any
	logger := LoggerFunc{
		ErrorFunc: func(_ context.Context, _ string, fields map[string]any) {
			got = fields
		},
	}
	handler := RecoveryWithLogger(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("secret panic")
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	req = req.WithContext(WithRequestID(req.Context(), "rid-2"))
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret panic") {
		t.Fatalf("expected safe response body, got %s", rec.Body.String())
	}
	if got["rid"] != "rid-2" || got["panic"] != "secret panic" {
		t.Fatalf("expected panic diagnostics, got %#v", got)
	}
}

func TestRecoveryGinWritesSafeError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var got map[string]any
	logger := LoggerFunc{
		ErrorFunc: func(_ context.Context, _ string, fields map[string]any) {
			got = fields
		},
	}
	r := gin.New()
	r.Use(RequestIDGin(), RecoveryGin(logger))
	r.GET("/panic", func(*gin.Context) {
		panic("hidden")
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	req.Header.Set(HeaderRequestID, "rid-panic")
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "hidden") {
		t.Fatalf("expected safe response body, got %s", rec.Body.String())
	}
	if got["rid"] != "rid-panic" || got["panic"] != "hidden" {
		t.Fatalf("expected gin panic diagnostics, got %#v", got)
	}
}

func TestSecurityHeadersGinAppliesDefaults(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(SecurityHeadersGin(SecurityHeadersConfig{}))
	r.GET("/secure", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/secure", nil))

	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected security headers, got %#v", rec.Header())
	}
}

func TestRateLimitGinRejectsDeniedRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestIDGin(), RateLimitGin(RateLimiterFunc(func(context.Context, *http.Request) (RateLimitDecision, error) {
		return RateLimitDecision{Allowed: false, RetryAfter: "10"}, nil
	}), nil))
	r.GET("/limited", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/limited", nil)
	req.Header.Set(HeaderRequestID, "rid-limit")
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", rec.Code)
	}
	if rec.Header().Get("Retry-After") != "10" {
		t.Fatalf("expected retry-after header, got %#v", rec.Header())
	}
	if !strings.Contains(rec.Body.String(), `"request_id":"rid-limit"`) {
		t.Fatalf("expected request id in error body, got %s", rec.Body.String())
	}
}

func TestNewGinRouterWiresHealthReadinessAndSecurity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r, err := NewGinRouter(RouterConfig{
		EnableSecurity: true,
		Health:         true,
		Readiness:      map[string]HealthCheck{"self": nil},
	})
	if err != nil {
		t.Fatalf("new gin router: %v", err)
	}

	health := httptest.NewRecorder()
	r.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if health.Code != http.StatusOK {
		t.Fatalf("expected health 200, got %d", health.Code)
	}

	ready := httptest.NewRecorder()
	r.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if ready.Code != http.StatusOK {
		t.Fatalf("expected readiness 200, got %d", ready.Code)
	}
	if ready.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("expected security headers, got %#v", ready.Header())
	}
}

func TestNewGinRouterRejectsEmptyReadinessChecks(t *testing.T) {
	_, err := NewGinRouter(RouterConfig{Readiness: map[string]HealthCheck{}})
	if err == nil || !strings.Contains(err.Error(), "readiness requires at least one check") {
		t.Fatalf("expected readiness error, got %v", err)
	}
}

func TestNewProductionGinRouterRejectsIncompleteDynamicConfig(t *testing.T) {
	if _, err := NewProductionGinRouter(RouterConfig{}); err == nil {
		t.Fatal("expected production router to reject missing security")
	}
	if _, err := NewProductionGinRouter(RouterConfig{EnableSecurity: true}); err == nil {
		t.Fatal("expected production router to reject missing access logs")
	}
	if _, err := NewProductionGinRouter(RouterConfig{EnableSecurity: true, AccessLogs: true}); err == nil {
		t.Fatal("expected production router to reject missing readiness")
	}
}

func TestValidateReadinessChecksValidatesShapeWithoutExecuting(t *testing.T) {
	called := false
	err := ValidateReadinessChecks(map[string]HealthCheck{
		"db": func(context.Context) error {
			called = true
			return nil
		},
	})
	if err != nil {
		t.Fatalf("validate readiness checks: %v", err)
	}
	if called {
		t.Fatal("expected shape validation without executing readiness check")
	}
	if err := ValidateReadinessChecks(map[string]HealthCheck{"": nil}); err == nil {
		t.Fatal("expected blank readiness check name error")
	}
}

func TestReadinessHandlerReportsFailedChecks(t *testing.T) {
	handler := ReadinessHandler(map[string]HealthCheck{
		"db": func(context.Context) error { return errors.New("down") },
	})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"status":"degraded"`) {
		t.Fatalf("expected degraded body, got %s", rec.Body.String())
	}
}

func TestLoadServerConfigStrictRejectsInvalidDuration(t *testing.T) {
	t.Setenv("HTTP_ADDR", ":8081")
	t.Setenv("HTTP_READ_TIMEOUT", "bad")

	_, err := LoadServerConfigStrict()
	if err == nil {
		t.Fatal("expected invalid duration error")
	}
}

func TestLoadServerConfigStrictRejectsInvalidMaxBodyBytes(t *testing.T) {
	t.Setenv("HTTP_MAX_BODY_BYTES", "bad")

	_, err := LoadServerConfigStrict()
	if err == nil {
		t.Fatal("expected invalid integer error")
	}
}

func TestLoadServerConfigStrictWithDefaultAddrUsesModuleDefault(t *testing.T) {
	t.Setenv("HTTP_ADDR", "")

	cfg, err := LoadServerConfigStrictWithDefaultAddr(":8099")
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Addr != ":8099" {
		t.Fatalf("expected module default addr, got %q", cfg.Addr)
	}
}

func TestLoadServerConfigStrictWithDefaultAddrAllowsHTTPAddrOverride(t *testing.T) {
	t.Setenv("HTTP_ADDR", ":9000")

	cfg, err := LoadServerConfigStrictWithDefaultAddr(":8099")
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Addr != ":9000" {
		t.Fatalf("expected HTTP_ADDR override, got %q", cfg.Addr)
	}
}

func TestValidateServerConfigRejectsMissingAddr(t *testing.T) {
	err := ValidateServerConfig(ServerConfig{
		ReadTimeout:     time.Second,
		WriteTimeout:    time.Second,
		IdleTimeout:     time.Second,
		ShutdownTimeout: time.Second,
		MaxBodyBytes:    DefaultMaxJSONBodyBytes,
		MaxHeaderBytes:  http.DefaultMaxHeaderBytes,
	})
	if err == nil {
		t.Fatal("expected validation error")
	}
}

func TestServeWithShutdownTimeoutRejectsNilServer(t *testing.T) {
	if err := ServeWithShutdownTimeout(context.Background(), nil, time.Second, nil); err == nil {
		t.Fatal("expected nil server error")
	}
}

func TestLoadServerConfigIncludesShutdownTimeout(t *testing.T) {
	t.Setenv("HTTP_SHUTDOWN_TIMEOUT", "3s")

	cfg, err := LoadServerConfigStrict()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.ShutdownTimeout != 3*time.Second {
		t.Fatalf("expected shutdown timeout, got %s", cfg.ShutdownTimeout)
	}
}

func TestLoadServerConfigIncludesMaxBodyBytes(t *testing.T) {
	t.Setenv("HTTP_MAX_BODY_BYTES", "2048")

	cfg, err := LoadServerConfigStrict()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.MaxBodyBytes != 2048 {
		t.Fatalf("expected max body bytes, got %d", cfg.MaxBodyBytes)
	}
}

func TestLoadServerConfigIncludesMaxHeaderBytes(t *testing.T) {
	t.Setenv("HTTP_MAX_HEADER_BYTES", "4096")

	cfg, err := LoadServerConfigStrict()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.MaxHeaderBytes != 4096 {
		t.Fatalf("expected max header bytes, got %d", cfg.MaxHeaderBytes)
	}
}
