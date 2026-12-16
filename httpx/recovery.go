package httpx

import (
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/response"
)

// Recovery converts panics into 500 JSON responses.
//
// Security:
//   - Panic values are not returned to clients.
func Recovery() Middleware {
	return RecoveryWithLogger(nil)
}

// RecoveryWithLogger converts panics into safe 500 JSON responses and records
// panic diagnostics through logger.
//
// ARCHITECTURE-CONTRACT:
// Recovery middleware should be installed before business handlers so unexpected
// panics preserve the stable error envelope.
func RecoveryWithLogger(logger Logger) Middleware {
	logger = normalizeLogger(logger)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			defer func() {
				if rec := recover(); rec != nil {
					logger.Error(r.Context(), "panic recovered", map[string]any{
						"rid":    GetRequestID(r.Context()),
						"method": r.Method,
						"path":   r.URL.Path,
						"panic":  rec,
					})
					if recorder.wrote {
						return
					}
					_ = response.WriteJSON(recorder, http.StatusInternalServerError, response.ErrorBody{
						Code:      baseerrors.CodeInternalUnexpected,
						Message:   "unexpected error",
						RequestID: GetRequestID(r.Context()),
					})
				}
			}()
			next.ServeHTTP(recorder, r)
		})
	}
}

// RecoveryGin converts Gin panics into safe 500 JSON responses and records
// panic diagnostics through logger.
func RecoveryGin(logger Logger) gin.HandlerFunc {
	logger = normalizeLogger(logger)
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Error(c.Request.Context(), "panic recovered", map[string]any{
					"rid":    GetRequestID(c.Request.Context()),
					"method": c.Request.Method,
					"path":   c.Request.URL.Path,
					"panic":  rec,
					"stack":  string(debug.Stack()),
				})
				if c.Writer.Written() {
					c.Abort()
					return
				}
				c.AbortWithStatusJSON(http.StatusInternalServerError, response.ErrorBody{
					Code:      baseerrors.CodeInternalUnexpected,
					Message:   "unexpected error",
					RequestID: GetRequestID(c.Request.Context()),
				})
			}
		}()
		c.Next()
	}
}
