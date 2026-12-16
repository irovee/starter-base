package httpx

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/repository"
	"github.com/irovee/starter-base/response"
)

// JWTConfig configures JWT authentication middleware.
type JWTConfig struct {
	KeyFunc            jwt.Keyfunc
	SigningMethods     []string
	Required           bool
	Issuer             string
	Audiences          []string
	ExpirationRequired bool
	Leeway             time.Duration
	RequiredTokenType  string
	ClaimsValidator    func(*Claims) error
	// SupportGrantValidator performs online validation for customer-approved
	// delegated support tokens. JWTAuth fails closed when support_grant_id is
	// present and this validator is not configured.
	SupportGrantValidator     func(context.Context, *Claims) error
	AuthFailureLogger         func(tokenString string, err error)
	PermissionCatalogResolver PermissionCatalogResolver
	AuthorizationDenialHook   AuthorizationDenialHook
}

// JWTAuth validates JWTs from Authorization: Bearer <token> and stores claims in context.
func JWTAuth(cfg JWTConfig) gin.HandlerFunc {
	return func(c *gin.Context) {
		tokenString := bearerToken(c.GetHeader("Authorization"))
		if tokenString == "" {
			if cfg.Required {
				if cfg.AuthFailureLogger != nil {
					cfg.AuthFailureLogger("", baseerrors.NewWithCode(baseerrors.KindUnauthorized, baseerrors.CodeAuthUnauthorized, "missing bearer token", nil))
				}
				writeAuthError(c)
				return
			}
			c.Next()
			return
		}
		claims := &Claims{}
		options := []jwt.ParserOption{}
		if len(cfg.SigningMethods) > 0 {
			options = append(options, jwt.WithValidMethods(cfg.SigningMethods))
		}
		if strings.TrimSpace(cfg.Issuer) != "" {
			options = append(options, jwt.WithIssuer(strings.TrimRight(strings.TrimSpace(cfg.Issuer), "/")))
		}
		if cfg.ExpirationRequired {
			options = append(options, jwt.WithExpirationRequired())
		}
		if cfg.Leeway > 0 {
			options = append(options, jwt.WithLeeway(cfg.Leeway))
		}
		token, err := jwt.ParseWithClaims(tokenString, claims, cfg.KeyFunc, options...)
		if err != nil || !token.Valid {
			if cfg.AuthFailureLogger != nil {
				parseErr := err
				if parseErr == nil {
					parseErr = baseerrors.NewWithCode(baseerrors.KindUnauthorized, baseerrors.CodeAuthUnauthorized, "invalid jwt token", nil)
				}
				cfg.AuthFailureLogger(tokenString, parseErr)
			}
			writeAuthError(c)
			return
		}
		if requiredType := strings.TrimSpace(cfg.RequiredTokenType); requiredType != "" {
			tokenType, _ := token.Header["typ"].(string)
			if !strings.EqualFold(strings.TrimSpace(tokenType), requiredType) {
				if cfg.AuthFailureLogger != nil {
					cfg.AuthFailureLogger(tokenString, fmt.Errorf("unexpected token type"))
				}
				writeAuthError(c)
				return
			}
		}
		if cfg.ClaimsValidator != nil {
			if err := cfg.ClaimsValidator(claims); err != nil {
				if cfg.AuthFailureLogger != nil {
					cfg.AuthFailureLogger(tokenString, err)
				}
				writeAuthError(c)
				return
			}
		}
		if strings.TrimSpace(claims.SupportGrantID) != "" {
			if claims.Actor == nil || strings.TrimSpace(claims.Actor.Subject) == "" || cfg.SupportGrantValidator == nil || cfg.SupportGrantValidator(c.Request.Context(), claims) != nil {
				recordAuthorizationDenial(c, cfg.AuthorizationDenialHook, "support_grant_inactive", nil, "")
				writeAuthError(c)
				return
			}
		}
		if err := validateAudience(claims, cfg.Audiences); err != nil {
			recordAuthorizationDenial(c, cfg.AuthorizationDenialHook, "audience_not_accepted", cfg.Audiences, "")
			if cfg.AuthFailureLogger != nil {
				cfg.AuthFailureLogger(tokenString, err)
			}
			writeAuthError(c)
			return
		}
		if err := DefaultScopeResolver.HydrateClaims(c.Request.Context(), claims, cfg.PermissionCatalogResolver); err != nil {
			if cfg.AuthFailureLogger != nil {
				cfg.AuthFailureLogger(tokenString, err)
			}
			writeAuthError(c)
			return
		}
		requestContext := WithClaims(c.Request.Context(), claims)
		allowed := map[string][]string{}
		grants := make([]repository.AccessGrant, 0, len(claims.AccessScopes))
		for _, scope := range claims.AccessScopes {
			scopeType, scopeID := strings.TrimSpace(scope.Type), strings.TrimSpace(scope.ID)
			if scopeType == "" || scopeID == "" {
				continue
			}
			allowed[scopeType] = append(allowed[scopeType], scopeID)
			if scope.IncludeDescendants && scopeType == "tenant" {
				allowed["*"] = append(allowed["*"], scopeID)
			}
			grants = append(grants, repository.AccessGrant{RoleID: strings.TrimSpace(scope.RoleID), PermissionPatterns: append([]string(nil), scope.PermissionPatterns...), Effect: strings.ToLower(strings.TrimSpace(scope.Effect)), ScopeType: scopeType, ScopeID: scopeID, IncludeDescendants: scope.IncludeDescendants})
		}
		requestContext = repository.WithEffectiveAccess(requestContext, repository.EffectiveAccess{
			TenantID: claims.TenantID, SubjectID: claims.Subject, AppID: claims.AppID,
			AuthorizationVersion: claims.AuthorizationVersion, HierarchyVersion: claims.HierarchyVersion, Allowed: allowed, Grants: grants,
		})
		c.Request = c.Request.WithContext(requestContext)
		c.Next()
	}
}

func claimsRequirePermissionCatalog(claims *Claims) bool {
	if claims == nil {
		return false
	}
	if strings.TrimSpace(claims.PermissionFormat) == PermissionFormatBitset {
		return true
	}
	for _, scope := range claims.AccessScopes {
		if strings.TrimSpace(scope.PermissionBits) != "" {
			return true
		}
	}
	return false
}

func validateAudience(claims *Claims, accepted []string) error {
	if len(accepted) == 0 {
		return nil
	}
	acceptedSet := make(map[string]struct{}, len(accepted))
	for _, value := range accepted {
		if value = strings.TrimSpace(value); value != "" {
			acceptedSet[value] = struct{}{}
		}
	}
	if len(acceptedSet) == 0 {
		return nil
	}
	for _, audience := range claims.Audience {
		if _, ok := acceptedSet[strings.TrimSpace(audience)]; ok {
			return nil
		}
	}
	return fmt.Errorf("token audience is not accepted")
}

// HMACKeyFunc returns a Keyfunc for HMAC secrets.
func HMACKeyFunc(secret []byte) jwt.Keyfunc {
	return func(token *jwt.Token) (any, error) {
		return secret, nil
	}
}

func bearerToken(header string) string {
	if header == "" {
		return ""
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 {
		// Allow raw token (no scheme) for compatibility with some Swagger auth inputs.
		return strings.TrimSpace(header)
	}
	if !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

func writeAuthError(c *gin.Context) {
	err := baseerrors.NewWithCode(baseerrors.KindUnauthorized, baseerrors.CodeAuthUnauthorized, "unauthorized", nil)
	status, payload := response.Error(err)
	// base:allow-direct-json-error
	c.JSON(status, payload)
	c.Abort()
}
