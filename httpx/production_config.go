package httpx

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	baseerrors "github.com/irovee/starter-base/errors"
)

// ProductionConfig groups the base runtime contracts that must be explicit
// before a service starts in production.
type ProductionConfig struct {
	HTTP              ServerConfig
	Router            RouterConfig
	Database          DatabaseProductionConfig
	Auth              AuthProductionConfig
	RequireCORS       bool
	RequireRateLimit  bool
	RequireTelemetry  bool
	RequireReadiness  bool
	AllowInsecureCORS bool
}

// DatabaseProductionConfig describes database startup settings that are risky
// to leave implicit in production.
type DatabaseProductionConfig struct {
	Required        bool
	DSN             string
	AllowInsecure   bool
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// AuthProductionConfig describes the minimum authentication contract expected
// from a production service.
type AuthProductionConfig struct {
	Required             bool
	Issuer               string
	Audiences            []string
	JWKSURL              string
	SigningKeyConfigured bool
}

// ValidateProductionConfig fails closed for missing production runtime
// contracts. Services can opt into optional subsystems through Required flags.
func ValidateProductionConfig(cfg ProductionConfig) error {
	if err := ValidateServerConfig(cfg.HTTP); err != nil {
		return err
	}
	if err := validateProductionRouterConfig(cfg); err != nil {
		return err
	}
	if err := validateProductionDatabaseConfig(cfg.Database); err != nil {
		return err
	}
	if err := validateProductionAuthConfig(cfg.Auth); err != nil {
		return err
	}
	return nil
}

func validateProductionRouterConfig(cfg ProductionConfig) error {
	if !cfg.Router.EnableSecurity {
		return validationError("router security must be enabled")
	}
	if !cfg.Router.AccessLogs {
		return validationError("router access logs must be enabled")
	}
	if !cfg.Router.Health {
		return validationError("health route must be enabled")
	}
	if cfg.RequireReadiness && len(cfg.Router.Readiness) == 0 {
		return validationError("readiness checks are required")
	}
	if cfg.RequireRateLimit && cfg.Router.RateLimiter == nil {
		return validationError("rate limiter is required")
	}
	if cfg.RequireTelemetry {
		if cfg.Router.Observability.Logger == nil {
			return validationError("observability logger is required")
		}
		if cfg.Router.Observability.Metrics == nil {
			return validationError("observability metrics are required")
		}
		if cfg.Router.Observability.Tracer == nil {
			return validationError("observability tracer is required")
		}
	}
	if err := validateProductionCORS(cfg.Router.CORSOrigins, cfg.Router.CORSCredentials, cfg.RequireCORS, cfg.AllowInsecureCORS); err != nil {
		return err
	}
	return nil
}

func validateProductionCORS(origins []string, allowCredentials bool, required bool, allowInsecure bool) error {
	if required && len(origins) == 0 {
		return validationError("cors origins are required")
	}
	for _, origin := range origins {
		origin = strings.TrimSpace(origin)
		if origin == "" {
			return validationError("cors origin cannot be empty")
		}
		if origin == "*" {
			if allowCredentials {
				return validationError("cors wildcard cannot allow credentials")
			}
			if !allowInsecure {
				return validationError("cors wildcard requires explicit insecure allowance")
			}
			continue
		}
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return validationError(fmt.Sprintf("cors origin is invalid: %s", origin))
		}
		if parsed.Scheme != "https" && !allowInsecure {
			return validationError(fmt.Sprintf("cors origin must use https: %s", origin))
		}
	}
	return nil
}

func validateProductionDatabaseConfig(cfg DatabaseProductionConfig) error {
	if !cfg.Required {
		return nil
	}
	if strings.TrimSpace(cfg.DSN) == "" {
		return validationError("database dsn is required")
	}
	if !cfg.AllowInsecure && strings.Contains(strings.ToLower(cfg.DSN), "sslmode=disable") {
		return validationError("database dsn must not disable ssl")
	}
	if cfg.MaxOpenConns <= 0 {
		return validationError("database max open connections must be positive")
	}
	if cfg.MaxIdleConns < 0 {
		return validationError("database max idle connections cannot be negative")
	}
	if cfg.MaxIdleConns > cfg.MaxOpenConns {
		return validationError("database max idle connections cannot exceed max open connections")
	}
	if cfg.ConnMaxLifetime <= 0 {
		return validationError("database connection max lifetime must be positive")
	}
	return nil
}

func validateProductionAuthConfig(cfg AuthProductionConfig) error {
	if !cfg.Required {
		return nil
	}
	if strings.TrimSpace(cfg.Issuer) == "" {
		return validationError("auth issuer is required")
	}
	if len(cfg.Audiences) == 0 {
		return validationError("auth audience is required")
	}
	if strings.TrimSpace(cfg.JWKSURL) == "" && !cfg.SigningKeyConfigured {
		return validationError("auth verifier is required")
	}
	return nil
}

func validationError(message string) error {
	return baseerrors.New(baseerrors.KindValidation, message, nil)
}
