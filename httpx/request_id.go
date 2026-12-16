package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"

	"github.com/gin-gonic/gin"
)

// HeaderRequestID is the request/response header used for correlation IDs.
//
// Observability contract:
//   - HTTP middleware should echo this header and store the same value in
//     context so logs, metrics, and error responses can correlate a request.
const HeaderRequestID = "X-Request-Id"

type ctxKey int

const requestIDKey ctxKey = iota

// WithRequestID stores a request ID in context.
//
// Extension:
//   - Middleware should call this after accepting or generating a request ID.
func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey, requestID)
}

// GetRequestID returns the request ID stored in context, or an empty string.
func GetRequestID(ctx context.Context) string {
	if v := ctx.Value(requestIDKey); v != nil {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// WithOrNewRequestID uses incoming request id if non-empty else generates a new one.
// Returns updated ctx and the request id used.
func WithOrNewRequestID(ctx context.Context, incoming string) (context.Context, string) {
	if incoming == "" {
		incoming = newID()
	}
	return WithRequestID(ctx, incoming), incoming
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// RequestID injects/propagates X-Request-Id for net/http handlers.
func RequestID() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rid := r.Header.Get(HeaderRequestID)
			ctx, rid := WithOrNewRequestID(r.Context(), rid)

			w.Header().Set(HeaderRequestID, rid)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequestIDGin injects/propagates X-Request-Id for Gin handlers.
func RequestIDGin() gin.HandlerFunc {
	return func(c *gin.Context) {
		rid := c.GetHeader(HeaderRequestID)
		ctx, rid := WithOrNewRequestID(c.Request.Context(), rid)

		c.Request = c.Request.WithContext(ctx)
		c.Header(HeaderRequestID, rid)
		c.Next()
	}
}
