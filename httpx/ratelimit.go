package httpx

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/response"
)

// RateLimitDecision is the result of a rate-limit check.
//
// API contract:
//   - Allowed=false maps to the stable rate.limit_exceeded error code.
//   - RetryAfter is copied to the Retry-After response header when present.
type RateLimitDecision struct {
	Allowed    bool
	RetryAfter string
}

// RateLimiter decides whether a request may proceed.
//
// Expected implementations:
//   - In-memory, Redis, gateway-backed, or product-specific rate limiters.
//
// SECURITY-CONTRACT:
// Limiters must make decisions from trusted request context and authenticated
// identity, not from mutable client payload fields.
type RateLimiter interface {
	Allow(ctx context.Context, r *http.Request) (RateLimitDecision, error)
}

// RateLimiterFunc adapts a function into a RateLimiter.
type RateLimiterFunc func(context.Context, *http.Request) (RateLimitDecision, error)

// Allow checks a request.
func (f RateLimiterFunc) Allow(ctx context.Context, r *http.Request) (RateLimitDecision, error) {
	if f == nil {
		return RateLimitDecision{Allowed: true}, nil
	}
	return f(ctx, r)
}

// RateLimit applies a rate limiter to net/http handlers.
//
// Side effects:
//   - Writes a stable JSON error response when the limiter denies or fails.
//   - Does not call next when the request is rejected.
func RateLimit(limiter RateLimiter, logger Logger) Middleware {
	logger = normalizeLogger(logger)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if limiter == nil {
				next.ServeHTTP(w, r)
				return
			}
			decision, err := limiter.Allow(r.Context(), r)
			if err != nil {
				logger.Error(r.Context(), "rate limit check failed", map[string]any{"err": err, "path": r.URL.Path})
				_ = response.WriteJSON(w, http.StatusInternalServerError, response.ErrorBody{Code: baseerrors.CodeInternalUnexpected, Message: "unexpected error", RequestID: GetRequestID(r.Context())})
				return
			}
			if !decision.Allowed {
				if decision.RetryAfter != "" {
					w.Header().Set("Retry-After", decision.RetryAfter)
				}
				_ = response.WriteJSON(w, http.StatusTooManyRequests, response.ErrorBody{Code: baseerrors.CodeRateLimitExceeded, Message: "rate limit exceeded", RequestID: GetRequestID(r.Context())})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RateLimitGin applies a rate limiter to Gin handlers.
//
// Extension:
//   - Use when services construct Gin routers directly but still want the base
//     error envelope and Retry-After behavior.
func RateLimitGin(limiter RateLimiter, logger Logger) gin.HandlerFunc {
	logger = normalizeLogger(logger)
	return func(c *gin.Context) {
		if limiter == nil {
			c.Next()
			return
		}
		decision, err := limiter.Allow(c.Request.Context(), c.Request)
		if err != nil {
			WriteError(c, baseerrors.New(baseerrors.KindInternal, "unexpected error", err), logger)
			c.Abort()
			return
		}
		if !decision.Allowed {
			if decision.RetryAfter != "" {
				c.Header("Retry-After", decision.RetryAfter)
			}
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindRateLimited, baseerrors.CodeRateLimitExceeded, "rate limit exceeded", nil), nil)
			c.Abort()
			return
		}
		c.Next()
	}
}
