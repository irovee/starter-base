package httpx

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/irovee/starter-base/observability"
)

func TestValidateProductionConfigAcceptsCompleteConfig(t *testing.T) {
	err := ValidateProductionConfig(validProductionConfig())
	if err != nil {
		t.Fatalf("validate production config: %v", err)
	}
}

func TestValidateProductionConfigRequiresRouterSecurity(t *testing.T) {
	cfg := validProductionConfig()
	cfg.Router.EnableSecurity = false

	assertProductionConfigError(t, cfg, "router security must be enabled")
}

func TestValidateProductionConfigRequiresReadinessWhenConfigured(t *testing.T) {
	cfg := validProductionConfig()
	cfg.Router.Readiness = nil

	assertProductionConfigError(t, cfg, "readiness checks are required")
}

func TestValidateProductionConfigRejectsWildcardCORSWithoutExplicitAllowance(t *testing.T) {
	cfg := validProductionConfig()
	cfg.Router.CORSOrigins = []string{"*"}
	cfg.Router.CORSCredentials = false

	assertProductionConfigError(t, cfg, "cors wildcard requires explicit insecure allowance")
}

func TestValidateProductionConfigRejectsWildcardCORSCredentials(t *testing.T) {
	cfg := validProductionConfig()
	cfg.Router.CORSOrigins = []string{"*"}
	cfg.Router.CORSCredentials = true
	cfg.AllowInsecureCORS = true

	assertProductionConfigError(t, cfg, "cors wildcard cannot allow credentials")
}

func TestValidateProductionConfigRejectsHTTPOriginByDefault(t *testing.T) {
	cfg := validProductionConfig()
	cfg.Router.CORSOrigins = []string{"http://localhost:3000"}

	assertProductionConfigError(t, cfg, "cors origin must use https")
}

func TestValidateProductionConfigRequiresDatabaseDSN(t *testing.T) {
	cfg := validProductionConfig()
	cfg.Database.DSN = ""

	assertProductionConfigError(t, cfg, "database dsn is required")
}

func TestValidateProductionConfigRejectsInsecureDatabaseDSN(t *testing.T) {
	cfg := validProductionConfig()
	cfg.Database.DSN = "postgres://user:pass@db/app?sslmode=disable"

	assertProductionConfigError(t, cfg, "database dsn must not disable ssl")
}

func TestValidateProductionConfigRequiresAuthVerifier(t *testing.T) {
	cfg := validProductionConfig()
	cfg.Auth.JWKSURL = ""
	cfg.Auth.SigningKeyConfigured = false

	assertProductionConfigError(t, cfg, "auth verifier is required")
}

func TestValidateProductionConfigRequiresRateLimiterWhenConfigured(t *testing.T) {
	cfg := validProductionConfig()
	cfg.Router.RateLimiter = nil

	assertProductionConfigError(t, cfg, "rate limiter is required")
}

func TestValidateProductionConfigRequiresTelemetryWhenConfigured(t *testing.T) {
	cfg := validProductionConfig()
	cfg.Router.Observability.Logger = nil

	assertProductionConfigError(t, cfg, "observability logger is required")
}

func validProductionConfig() ProductionConfig {
	return ProductionConfig{
		HTTP: ServerConfig{
			Addr:            ":8080",
			ReadTimeout:     10 * time.Second,
			WriteTimeout:    10 * time.Second,
			IdleTimeout:     60 * time.Second,
			ShutdownTimeout: 10 * time.Second,
			MaxBodyBytes:    DefaultMaxJSONBodyBytes,
			MaxHeaderBytes:  http.DefaultMaxHeaderBytes,
		},
		Router: RouterConfig{
			EnableSecurity: true,
			AccessLogs:     true,
			Health:         true,
			Readiness: map[string]HealthCheck{
				"db": func(context.Context) error { return nil },
			},
			CORSOrigins: []string{"https://example.com"},
			RateLimiter: RateLimiterFunc(func(context.Context, *http.Request) (RateLimitDecision, error) {
				return RateLimitDecision{Allowed: true}, nil
			}),
			Observability: Observability{
				Logger:  observability.StdLogger(),
				Metrics: observability.NopMetrics(),
				Tracer:  observability.NopTracer(),
			},
		},
		Database: DatabaseProductionConfig{
			Required:        true,
			DSN:             "postgres://user:pass@db/app?sslmode=require",
			MaxOpenConns:    20,
			MaxIdleConns:    5,
			ConnMaxLifetime: 30 * time.Minute,
		},
		Auth: AuthProductionConfig{
			Required:  true,
			Issuer:    "https://issuer.example.com",
			Audiences: []string{"api"},
			JWKSURL:   "https://issuer.example.com/.well-known/jwks.json",
		},
		RequireCORS:      true,
		RequireRateLimit: true,
		RequireTelemetry: true,
		RequireReadiness: true,
	}
}

func assertProductionConfigError(t *testing.T, cfg ProductionConfig, want string) {
	t.Helper()
	err := ValidateProductionConfig(cfg)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("expected %q error, got %v", want, err)
	}
}
