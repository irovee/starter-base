package httpx

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/response"
)

// WriteError emits the canonical base error envelope and attaches the current
// request id when the request passed through RequestID middleware.
//
// Security:
//   - Internal errors are mapped by response.Error before reaching clients.
//   - Server-side diagnostics are logged only for 5xx responses.
func WriteError(c *gin.Context, err error, logger Logger) {
	status, payload := response.Error(err)
	payload.RequestID = GetRequestID(c.Request.Context())
	if status >= http.StatusInternalServerError {
		normalizeLogger(logger).Error(c.Request.Context(), "http resource error", map[string]any{
			"rid":    GetRequestID(c.Request.Context()),
			"method": c.Request.Method,
			"path":   c.Request.URL.Path,
			"status": status,
			"err":    err,
		})
	}
	// base:allow-direct-json-error
	c.JSON(status, payload)
}
