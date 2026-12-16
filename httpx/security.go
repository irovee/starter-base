package httpx

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// SecurityHeadersConfig controls standard defensive response headers.
//
// Security:
//   - Values are intentionally explicit so product services can tune browser
//     policy without replacing the middleware.
type SecurityHeadersConfig struct {
	HSTS                  string
	ContentTypeOptions    string
	ReferrerPolicy        string
	FrameOptions          string
	ContentSecurityPolicy string
}

// DefaultSecurityHeaders returns production-oriented defensive header defaults.
func DefaultSecurityHeaders() SecurityHeadersConfig {
	return SecurityHeadersConfig{
		HSTS:                  "max-age=31536000; includeSubDomains",
		ContentTypeOptions:    "nosniff",
		ReferrerPolicy:        "no-referrer",
		FrameOptions:          "DENY",
		ContentSecurityPolicy: "default-src 'self'",
	}
}

// SecurityHeaders applies defensive headers to net/http responses.
//
// Side effects:
//   - Sets headers before the next handler writes a response.
func SecurityHeaders(cfg SecurityHeadersConfig) Middleware {
	cfg = normalizeSecurityHeaders(cfg)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			applySecurityHeaders(w.Header(), cfg)
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeadersGin applies defensive headers to Gin responses.
//
// Extension:
//   - Add product-specific headers in product middleware after base security
//     defaults are applied.
func SecurityHeadersGin(cfg SecurityHeadersConfig) gin.HandlerFunc {
	cfg = normalizeSecurityHeaders(cfg)
	return func(c *gin.Context) {
		applySecurityHeaders(c.Writer.Header(), cfg)
		c.Next()
	}
}

func normalizeSecurityHeaders(cfg SecurityHeadersConfig) SecurityHeadersConfig {
	defaults := DefaultSecurityHeaders()
	if cfg.HSTS == "" {
		cfg.HSTS = defaults.HSTS
	}
	if cfg.ContentTypeOptions == "" {
		cfg.ContentTypeOptions = defaults.ContentTypeOptions
	}
	if cfg.ReferrerPolicy == "" {
		cfg.ReferrerPolicy = defaults.ReferrerPolicy
	}
	if cfg.FrameOptions == "" {
		cfg.FrameOptions = defaults.FrameOptions
	}
	if cfg.ContentSecurityPolicy == "" {
		cfg.ContentSecurityPolicy = defaults.ContentSecurityPolicy
	}
	return cfg
}

func applySecurityHeaders(header http.Header, cfg SecurityHeadersConfig) {
	if cfg.HSTS != "" {
		header.Set("Strict-Transport-Security", cfg.HSTS)
	}
	if cfg.ContentTypeOptions != "" {
		header.Set("X-Content-Type-Options", cfg.ContentTypeOptions)
	}
	if cfg.ReferrerPolicy != "" {
		header.Set("Referrer-Policy", cfg.ReferrerPolicy)
	}
	if cfg.FrameOptions != "" {
		header.Set("X-Frame-Options", cfg.FrameOptions)
	}
	if cfg.ContentSecurityPolicy != "" {
		header.Set("Content-Security-Policy", cfg.ContentSecurityPolicy)
	}
}
