package httpx

import (
	baseerrors "github.com/irovee/starter-base/errors"

	"github.com/gin-gonic/gin"
)

// HeaderPermissionPolicy controls how header-based permission checks are
// resolved for HTTP handlers that do not use authenticated JWT claims.
type HeaderPermissionPolicy struct {
	HeaderName              string
	RequiredPermission      string
	PermissionDeniedCode    string
	PermissionDeniedMessage string
}

// RequireHeaderPermission enforces a required permission in the configured
// comma-delimited request header and writes the standard error response on
// failure.
func RequireHeaderPermission(c *gin.Context, policy HeaderPermissionPolicy) bool {
	if PermissionInHeader(c.GetHeader(policy.HeaderName), policy.RequiredPermission) {
		return true
	}
	code := policy.PermissionDeniedCode
	if code == "" {
		code = "auth.permission_denied"
	}
	message := policy.PermissionDeniedMessage
	if message == "" {
		message = "missing required permission"
	}
	WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, code, message, nil), nil)
	return false
}

// RequireHeaderPermissionHandler wraps a handler with RequireHeaderPermission.
// When next is nil it behaves as ordinary Gin middleware and calls c.Next().
func RequireHeaderPermissionHandler(policy HeaderPermissionPolicy, next gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !RequireHeaderPermission(c, policy) {
			c.Abort()
			return
		}
		if next != nil {
			next(c)
			return
		}
		c.Next()
	}
}
