package httpx

import (
	"strings"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/response"
)

// DefaultTenantHeader is the conventional tenant header used by base HTTP
// middleware.
//
// SECURITY-CONTRACT:
// This header is only a transport input. Repositories trust tenant IDs only
// after middleware resolves and stores them in context.
const DefaultTenantHeader = "X-TENANT-ID"

// TenantFromHeader stores tenant ID from a header into the request context.
//
// Security:
//   - Use only behind trusted authentication/edge middleware when header-based
//     tenancy is allowed by the product.
//   - Never read tenant IDs from request bodies.
func TenantFromHeader(header string, required bool) gin.HandlerFunc {
	name := header
	if name == "" {
		name = DefaultTenantHeader
	}
	return TenantFromResolver(func(c *gin.Context) (string, bool) {
		value := strings.TrimSpace(c.GetHeader(name))
		return value, value != ""
	}, required)
}

// TenantFromClaims resolves tenant ID exclusively from verified authentication
// claims. Secured module routes use this middleware after JWTAuth so a client
// supplied tenant header can never establish or override the tenant boundary.
func TenantFromClaims(required bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		headerValue := strings.TrimSpace(c.GetHeader(DefaultTenantHeader))
		var headerTenant TenantID
		if headerValue != "" {
			parsed, err := validateTenantID(headerValue)
			if err != nil {
				WriteError(c, err, nil)
				c.Abort()
				return
			}
			headerTenant = parsed
		}
		claims, ok := ClaimsFromContext(c.Request.Context())
		claimTenant := TenantID{}
		if ok && claims != nil && strings.TrimSpace(claims.TenantID) != "" {
			parsed, err := validateTenantID(claims.TenantID)
			if err != nil {
				WriteError(c, err, nil)
				c.Abort()
				return
			}
			claimTenant = parsed
		}
		if claimTenant.IsZero() {
			if !headerTenant.IsZero() {
				WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, baseerrors.CodeAuthForbidden, "authenticated tenant claim is required", nil), nil)
				c.Abort()
				return
			}
			if required {
				WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, baseerrors.CodeAuthForbidden, "authenticated tenant claim is required", nil), nil)
				c.Abort()
				return
			}
			c.Next()
			return
		}
		if !headerTenant.IsZero() && headerTenant != claimTenant {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, baseerrors.CodeAuthForbidden, "tenant mismatch", nil), nil)
			c.Abort()
			return
		}
		c.Request = c.Request.WithContext(WithTenantID(c.Request.Context(), claimTenant))
		c.Next()
	}
}

// TenantFromClaimsOrHeader resolves tenant ID exclusively from authenticated
// claims. A supplied tenant header is an equality assertion only: it must match
// the signed claim and can never establish tenant authority by itself.
//
// Deprecated: protected routes should use TenantFromClaims. This compatibility
// name remains only to make existing call sites fail closed during the strict
// Auth cutover; it no longer implements header fallback.
func TenantFromClaimsOrHeader(header string, required bool) gin.HandlerFunc {
	name := header
	if name == "" {
		name = DefaultTenantHeader
	}
	return func(c *gin.Context) {
		headerValue := strings.TrimSpace(c.GetHeader(name))
		var headerTenant TenantID
		if headerValue != "" {
			parsed, err := validateTenantID(headerValue)
			if err != nil {
				WriteError(c, err, nil)
				c.Abort()
				return
			}
			headerTenant = parsed
		}
		claims, ok := ClaimsFromContext(c.Request.Context())
		if ok && claims != nil && strings.TrimSpace(claims.TenantID) != "" {
			claimTenant, err := validateTenantID(claims.TenantID)
			if err != nil {
				WriteError(c, err, nil)
				c.Abort()
				return
			}
			if !headerTenant.IsZero() && headerTenant != claimTenant {
				WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, baseerrors.CodeAuthForbidden, "tenant mismatch", nil), nil)
				c.Abort()
				return
			}
			c.Request = c.Request.WithContext(WithTenantID(c.Request.Context(), claimTenant))
			c.Next()
			return
		}
		// Optional means the request may have no tenant context; it never makes
		// an unsigned transport header an authority source.
		if !headerTenant.IsZero() || required {
			WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, baseerrors.CodeAuthForbidden, "authenticated tenant claim is required", nil), nil)
			c.Abort()
			return
		}
		c.Next()
	}
}

// TenantFromResolver stores tenant ID from a resolver into the request context.
//
// FRAMEWORK-EXTENSION-POINT:
// Products can resolve tenant IDs from verified claims, trusted gateway headers,
// or other authenticated request context while preserving the repository
// contract that tenant IDs are read from context.
func TenantFromResolver(resolver func(*gin.Context) (string, bool), required bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		value, ok := resolver(c)
		if !ok || value == "" {
			if required {
				err := baseerrors.New(baseerrors.KindValidation, "tenant_id is required", nil)
				status, payload := response.Error(err)
				// base:allow-direct-json-error
				c.JSON(status, payload)
				c.Abort()
				return
			}
			c.Next()
			return
		}
		tenantID, err := validateTenantID(value)
		if err != nil {
			WriteError(c, err, nil)
			c.Abort()
			return
		}
		c.Request = c.Request.WithContext(WithTenantID(c.Request.Context(), tenantID))
		c.Next()
	}
}

func validateTenantID(value string) (TenantID, error) {
	parsed, err := ParseTenantID(strings.TrimSpace(value))
	if err != nil {
		return TenantID{}, baseerrors.NewWithCode(baseerrors.KindValidation, "validation.invalid_format", "tenant_id must be a canonical UUIDv7", err)
	}
	return parsed, nil
}

// RequireTenantID returns the tenant ID from request context or writes the
// standard validation error response when missing.
func RequireTenantID(c *gin.Context) (TenantID, bool) {
	value, ok := TenantIDFromContext(c.Request.Context())
	if !ok || value.IsZero() {
		WriteError(c, baseerrors.New(baseerrors.KindValidation, "tenant_id is required", nil), nil)
		return TenantID{}, false
	}
	return value, true
}
