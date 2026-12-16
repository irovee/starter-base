package httpx

import (
	"strings"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

// AnyPermissionHandlerConfig configures middleware that allows a request when
// any configured permission passes a caller-owned permission check.
type AnyPermissionHandlerConfig struct {
	Permissions            []string
	HasPermission          func(*gin.Context, string) bool
	OnDenied               func(*gin.Context, string)
	PermissionDeniedCode   string
	PermissionDeniedPrefix string
}

// RequireAnyPermissionHandler wraps a handler with a caller-owned any-
// permission check. When next is nil it behaves as ordinary Gin middleware and
// calls c.Next().
func RequireAnyPermissionHandler(cfg AnyPermissionHandlerConfig, next gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if grantedPermission(cfg, c) {
			if next != nil {
				next(c)
				return
			}
			c.Next()
			return
		}
		missing := strings.Join(cfg.Permissions, " or ")
		if cfg.OnDenied != nil {
			cfg.OnDenied(c, missing)
			c.Abort()
			return
		}
		code := cfg.PermissionDeniedCode
		if code == "" {
			code = baseerrors.CodeAuthForbidden
		}
		prefix := cfg.PermissionDeniedPrefix
		if prefix == "" {
			prefix = "missing permission: "
		}
		WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, code, prefix+missing, nil), nil)
		c.Abort()
	}
}

func grantedPermission(cfg AnyPermissionHandlerConfig, c *gin.Context) bool {
	if len(cfg.Permissions) == 0 {
		return true
	}
	if cfg.HasPermission == nil {
		return false
	}
	for _, permission := range cfg.Permissions {
		if cfg.HasPermission(c, permission) {
			return true
		}
	}
	return false
}
