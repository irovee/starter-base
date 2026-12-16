package httpx

import (
	"net/http"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

// RouterConfig controls standard Gin router construction.
//
// Architecture role:
//   - Centralizes base middleware order for request IDs, recovery, access logs,
//     security headers, rate limiting, CORS, and health/readiness routes.
//   - Allows services to opt into production HTTP defaults without copying
//     middleware wiring.
//
// Extension:
//   - Product routes should be registered after router construction.
//   - Product-specific middleware may wrap the returned router, but should not
//     bypass recovery and request ID middleware.
type RouterConfig struct {
	Observability   Observability
	SecurityHeaders SecurityHeadersConfig
	EnableSecurity  bool
	RateLimiter     RateLimiter
	CORSOrigins     []string
	CORSCredentials bool
	Health          bool
	Readiness       map[string]HealthCheck
	AccessLogs      bool
}

// NewGinRouter constructs a production-ready Gin router with base middleware.
//
// ARCHITECTURE-CONTRACT:
// This function owns base middleware ordering. Keep request ID and recovery at
// the front of the chain so later middleware and handlers can log safely.
func NewGinRouter(cfg RouterConfig) (*gin.Engine, error) {
	return newGinRouter(cfg)
}

// NewProductionGinRouter rejects incomplete dynamic configuration before
// constructing a router. Framework wrappers use this when static validation
// cannot inspect the caller-provided RouterConfig literal.
func NewProductionGinRouter(cfg RouterConfig) (*gin.Engine, error) {
	if !cfg.EnableSecurity {
		return nil, baseerrors.New(baseerrors.KindValidation, "production router security headers are required", nil)
	}
	if !cfg.AccessLogs {
		return nil, baseerrors.New(baseerrors.KindValidation, "production router access logs are required", nil)
	}
	if cfg.Readiness == nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "production router readiness checks are required", nil)
	}
	return newGinRouter(cfg)
}

func newGinRouter(cfg RouterConfig) (*gin.Engine, error) {
	obs := normalizeObservability(cfg.Observability)
	// base:allow-gin-new
	router := gin.New()
	router.Use(RequestIDGin(), RecoveryGin(obs.Logger))
	if cfg.AccessLogs {
		router.Use(LoggingGinWithObservability(obs.Logger, obs.Metrics))
	}
	if cfg.EnableSecurity {
		router.Use(SecurityHeadersGin(cfg.SecurityHeaders))
	}
	if cfg.RateLimiter != nil {
		router.Use(RateLimitGin(cfg.RateLimiter, obs.Logger))
	}
	if len(cfg.CORSOrigins) > 0 {
		router.Use(CORSMiddleware(cfg.CORSOrigins, cfg.CORSCredentials))
	}
	if cfg.Health {
		router.GET("/healthz", gin.WrapF(HealthHandler()))
	}
	if cfg.Readiness != nil {
		if err := ValidateReadinessChecks(cfg.Readiness); err != nil {
			return nil, baseerrors.New(baseerrors.KindValidation, err.Error(), err)
		}
		router.GET("/readyz", gin.WrapF(ReadinessHandler(cfg.Readiness)))
	}
	return router, nil
}

// NewHTTPMux constructs a production-ready net/http mux with health routes.
//
// Extension:
//   - Use this for lightweight services that do not need Gin resource handlers.
//   - Middleware composition for net/http should happen outside this helper.
func NewHTTPMux(cfg RouterConfig) (*http.ServeMux, error) {
	mux := http.NewServeMux()
	if cfg.Health {
		mux.HandleFunc("/healthz", HealthHandler())
	}
	if cfg.Readiness != nil {
		if err := ValidateReadinessChecks(cfg.Readiness); err != nil {
			return nil, baseerrors.New(baseerrors.KindValidation, err.Error(), err)
		}
		mux.HandleFunc("/readyz", ReadinessHandler(cfg.Readiness))
	}
	return mux, nil
}
