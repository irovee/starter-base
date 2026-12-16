package httpx

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

// WriteOAuthError maps base application errors to OAuth-compatible error
// responses.
//
// Architecture role:
//   - Keeps OAuth transport semantics in base instead of module handlers.
//   - Preserves the OAuth wire shape for protocol endpoints that cannot use the
//     canonical base error envelope.
func WriteOAuthError(c *gin.Context, err error) {
	if err == nil {
		return
	}
	status, code, description := OAuthErrorStatusAndCode(err)
	if status >= http.StatusInternalServerError {
		normalizeLogger(nil).Error(c.Request.Context(), "http oauth error", map[string]any{
			"rid":        GetRequestID(c.Request.Context()),
			"method":     c.Request.Method,
			"path":       c.Request.URL.Path,
			"status":     status,
			"oauth_code": code,
			"err":        err,
		})
	}
	WriteOAuthErrorResponse(c, status, code, description)
}

// OAuthErrorStatusAndCode converts an application error into OAuth status,
// error code, and description values.
func OAuthErrorStatusAndCode(err error) (int, string, string) {
	var appErr *baseerrors.AppError
	if errors.As(err, &appErr) {
		if appErr.Code != "" && strings.HasPrefix(appErr.Code, "oauth.") {
			code := strings.TrimPrefix(appErr.Code, "oauth.")
			return OAuthStatus(code), code, appErr.Message
		}
		msg := strings.ToLower(strings.TrimSpace(appErr.Message))
		switch {
		case strings.Contains(msg, "authorization_pending"):
			return http.StatusBadRequest, "authorization_pending", "authorization pending"
		case strings.Contains(msg, "slow_down"):
			return http.StatusBadRequest, "slow_down", "slow down"
		case strings.Contains(msg, "expired"):
			return http.StatusBadRequest, "expired_token", "token expired"
		case appErr.Kind == baseerrors.KindValidation:
			return http.StatusBadRequest, "invalid_request", appErr.Message
		case appErr.Kind == baseerrors.KindUnauthorized:
			return http.StatusUnauthorized, "invalid_client", appErr.Message
		case appErr.Kind == baseerrors.KindForbidden:
			return http.StatusBadRequest, "unauthorized_client", appErr.Message
		default:
			return http.StatusInternalServerError, "server_error", "server error"
		}
	}
	return http.StatusInternalServerError, "server_error", "server error"
}

// OAuthStatus returns the HTTP status required for a known OAuth error code.
func OAuthStatus(code string) int {
	switch code {
	case "invalid_client":
		return http.StatusUnauthorized
	case "server_error", "temporarily_unavailable":
		return http.StatusInternalServerError
	default:
		return http.StatusBadRequest
	}
}
