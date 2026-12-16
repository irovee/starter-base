package httpx

import (
	baseerrors "github.com/irovee/starter-base/errors"

	"github.com/gin-gonic/gin"
)

// AuthTenantPolicy controls how tenant and claims context must be resolved for
// authenticated HTTP handlers.
type AuthTenantPolicy struct {
	RequireContextTenant  bool
	UnauthorizedCode      string
	UnauthorizedMessage   string
	MissingTenantCode     string
	MissingTenantMessage  string
	TenantMismatchCode    string
	TenantMismatchMessage string
}

// SubjectClaimsPolicy controls how auth-context helpers report missing
// authenticated claims.
type SubjectClaimsPolicy struct {
	UnauthorizedCode    string
	UnauthorizedMessage string
}

// PermissionClaimsPolicy controls how RequirePermissionClaims reports invalid
// authenticated claims or missing permissions.
type PermissionClaimsPolicy struct {
	SubjectClaimsPolicy
	RequiredPermission          string
	ExactPermission             bool
	PermissionDeniedCode        string
	PermissionDeniedMessage     string
	PlatformAdminInvalidCode    string
	PlatformAdminInvalidMessage string
	AuthorizationDenialHook     AuthorizationDenialHook
}

// RequireClaims resolves authenticated claims from request context and writes
// the standard error response on failure.
func RequireClaims(c *gin.Context, policy SubjectClaimsPolicy) (*Claims, bool) {
	claims, ok := ClaimsFromContext(c.Request.Context())
	if !ok || claims == nil {
		code := policy.UnauthorizedCode
		if code == "" {
			code = baseerrors.CodeAuthUnauthorized
		}
		message := policy.UnauthorizedMessage
		if message == "" {
			message = "unauthorized"
		}
		WriteError(c, baseerrors.NewWithCode(baseerrors.KindUnauthorized, code, message, nil), nil)
		return nil, false
	}
	return claims, true
}

// OptionalClaims resolves authenticated claims from request context without
// writing an error response when they are absent.
func OptionalClaims(c *gin.Context) (*Claims, bool) {
	claims, ok := ClaimsFromContext(c.Request.Context())
	if !ok || claims == nil {
		return nil, false
	}
	return claims, true
}

// RequireSubjectClaims resolves authenticated claims with a non-empty subject
// from request context and writes the standard error response on failure.
func RequireSubjectClaims(c *gin.Context, policy SubjectClaimsPolicy) (*Claims, bool) {
	claims, ok := RequireClaims(c, policy)
	if !ok {
		return nil, false
	}
	if claims.Subject == "" {
		code := policy.UnauthorizedCode
		if code == "" {
			code = baseerrors.CodeAuthUnauthorized
		}
		message := policy.UnauthorizedMessage
		if message == "" {
			message = "unauthorized"
		}
		WriteError(c, baseerrors.NewWithCode(baseerrors.KindUnauthorized, code, message, nil), nil)
		return nil, false
	}
	return claims, true
}

// RequirePermissionClaims resolves authenticated claims, enforces the
// platform-admin JTI contract, and checks that the required permission is
// present when one is configured.
func RequirePermissionClaims(c *gin.Context, policy PermissionClaimsPolicy) (*Claims, bool) {
	claims, ok := RequireClaims(c, policy.SubjectClaimsPolicy)
	if !ok {
		return nil, false
	}
	if claims.PlatformAdmin && claims.ID == "" {
		code := policy.PlatformAdminInvalidCode
		if code == "" {
			code = "auth.platform_admin_invalid"
		}
		message := policy.PlatformAdminInvalidMessage
		if message == "" {
			message = "platform admin token requires jti"
		}
		WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, code, message, nil), nil)
		return nil, false
	}
	required := policy.RequiredPermission
	if required == "" {
		return claims, true
	}
	if permissionInClaims(claims.Permissions, required, policy.ExactPermission) {
		return claims, true
	}
	recordAuthorizationDenial(c, policy.AuthorizationDenialHook, "permission_denied", nil, required)
	code := policy.PermissionDeniedCode
	if code == "" {
		code = "auth.permission_denied"
	}
	message := policy.PermissionDeniedMessage
	if message == "" {
		message = "missing required permission"
	}
	WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, code, message, nil), nil)
	return nil, false
}

func permissionInClaims(granted []string, required string, exact bool) bool {
	if !exact {
		return PermissionInList(granted, required)
	}
	for _, permission := range granted {
		if permission == required {
			return true
		}
	}
	return false
}

// RequirePermissionClaimsHandler wraps a handler with RequirePermissionClaims
// and an optional claims validator before calling next.
func RequirePermissionClaimsHandler(policy PermissionClaimsPolicy, validate func(*gin.Context, *Claims) error, next gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, ok := RequirePermissionClaims(c, policy)
		if !ok {
			c.Abort()
			return
		}
		if validate != nil {
			if err := validate(c, claims); err != nil {
				WriteError(c, err, nil)
				c.Abort()
				return
			}
		}
		if next != nil {
			next(c)
			return
		}
		c.Next()
	}
}

// RequireSubjectTenantClaims resolves authenticated claims plus an effective
// tenant ID from request context and writes the standard error response on
// failure.
func RequireSubjectTenantClaims(c *gin.Context, policy AuthTenantPolicy) (*Claims, TenantID, bool) {
	claims, ok := RequireSubjectClaims(c, SubjectClaimsPolicy{
		UnauthorizedCode:    policy.UnauthorizedCode,
		UnauthorizedMessage: policy.UnauthorizedMessage,
	})
	if !ok {
		return nil, TenantID{}, false
	}
	contextTenantID, hasContextTenant := TenantIDFromContext(c.Request.Context())
	tenantID := TenantID{}
	if claims.TenantID != "" {
		parsed, err := ParseTenantID(claims.TenantID)
		if err != nil {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindUnauthorized, baseerrors.CodeAuthUnauthorized, "authenticated tenant claim is invalid", err), nil)
			return nil, TenantID{}, false
		}
		tenantID = parsed
	}
	if policy.RequireContextTenant {
		tenantID = contextTenantID
	} else if hasContextTenant && !contextTenantID.IsZero() {
		if claims.TenantID != "" && tenantID != contextTenantID && claims.ScopeType != "app" {
			code := policy.TenantMismatchCode
			if code == "" {
				code = "tenant.mismatch"
			}
			message := policy.TenantMismatchMessage
			if message == "" {
				message = "tenant header does not match token tenant"
			}
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, code, message, nil), nil)
			return nil, TenantID{}, false
		}
		tenantID = contextTenantID
	}
	if tenantID.IsZero() {
		code := policy.MissingTenantCode
		message := policy.MissingTenantMessage
		if message == "" {
			message = "tenant_id is required"
		}
		if code != "" {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, code, message, nil), nil)
		} else {
			WriteError(c, baseerrors.New(baseerrors.KindValidation, message, nil), nil)
		}
		return nil, TenantID{}, false
	}
	return claims, tenantID, true
}
