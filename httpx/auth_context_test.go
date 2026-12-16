package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"github.com/gin-gonic/gin"
)

func TestRequireSubjectTenantClaimsUsesHeaderTenantWhenAllowed(t *testing.T) {
	c, _ := authContext(t, &Claims{RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"}, TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a"}, "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a")
	claims, tenantID, ok := RequireSubjectTenantClaims(c, AuthTenantPolicy{})
	if !ok {
		t.Fatal("RequireSubjectTenantClaims rejected valid claims")
	}
	if claims.Subject != "user-1" || tenantID.String() != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a" {
		t.Fatalf("claims/tenant = %#v %q", claims, tenantID)
	}
}

func TestRequireSubjectClaimsRejectsMissingSubject(t *testing.T) {
	c, rec := authContext(t, &Claims{}, "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a")
	if _, ok := RequireSubjectClaims(c, SubjectClaimsPolicy{
		UnauthorizedMessage: "authenticated user is required",
	}); ok {
		t.Fatal("RequireSubjectClaims accepted missing subject")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestOptionalClaimsDoesNotWriteErrorWhenMissing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/items", nil)

	if claims, ok := OptionalClaims(c); ok || claims != nil {
		t.Fatalf("OptionalClaims() = %#v, %v; want nil, false", claims, ok)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d want untouched recorder status %d", rec.Code, http.StatusOK)
	}
}

func TestOptionalClaimsReturnsExistingClaims(t *testing.T) {
	c, _ := authContext(t, &Claims{RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"}}, "")
	claims, ok := OptionalClaims(c)
	if !ok || claims.Subject != "user-1" {
		t.Fatalf("OptionalClaims() = %#v, %v", claims, ok)
	}
}

func TestRequirePermissionClaimsRejectsPlatformAdminWithoutJTI(t *testing.T) {
	c, rec := authContext(t, &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "admin-1"},
		PlatformAdmin:    true,
		Permissions:      []string{"auth.user.read"},
	}, "")
	if _, ok := RequirePermissionClaims(c, PermissionClaimsPolicy{
		RequiredPermission: "auth.user.read",
	}); ok {
		t.Fatal("RequirePermissionClaims accepted invalid platform admin token")
	}
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "auth.platform_admin_invalid") {
		t.Fatalf("response = %d %s", rec.Code, rec.Body.String())
	}
}

func TestRequirePermissionClaimsRejectsMissingPermission(t *testing.T) {
	c, rec := authContext(t, &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
		Permissions:      []string{"auth.user.read"},
	}, "")
	if _, ok := RequirePermissionClaims(c, PermissionClaimsPolicy{
		RequiredPermission: "auth.user.write",
	}); ok {
		t.Fatal("RequirePermissionClaims accepted missing permission")
	}
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "auth.permission_denied") {
		t.Fatalf("response = %d %s", rec.Code, rec.Body.String())
	}
}

func TestRequirePermissionClaimsAcceptsRequiredPermission(t *testing.T) {
	c, _ := authContext(t, &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
		Permissions:      []string{"auth.user.write"},
	}, "")
	claims, ok := RequirePermissionClaims(c, PermissionClaimsPolicy{
		RequiredPermission: "auth.user.write",
	})
	if !ok {
		t.Fatal("RequirePermissionClaims rejected valid permission")
	}
	if claims.Subject != "user-1" {
		t.Fatalf("subject = %q want user-1", claims.Subject)
	}
}

func TestRequirePermissionClaimsAcceptsBoundedWildcardGrant(t *testing.T) {
	c, _ := authContext(t, &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "admin-1"},
		Permissions:      []string{"auth.*"},
	}, "")
	if _, ok := RequirePermissionClaims(c, PermissionClaimsPolicy{
		RequiredPermission: "auth.tenant.read",
	}); !ok {
		t.Fatal("RequirePermissionClaims rejected bounded wildcard grant")
	}
}

func TestRequirePermissionClaimsExactPolicyRejectsBoundedWildcardGrant(t *testing.T) {
	c, rec := authContext(t, &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "recovery-service"},
		Permissions:      []string{"auth.*"},
	}, "")
	if _, ok := RequirePermissionClaims(c, PermissionClaimsPolicy{
		RequiredPermission: "auth.tenant.execute",
		ExactPermission:    true,
	}); ok {
		t.Fatal("exact permission policy accepted wildcard grant")
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d want %d", rec.Code, http.StatusForbidden)
	}
}

func TestRequirePermissionClaimsHandlerRunsValidator(t *testing.T) {
	ran := false
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(mirrorLocalClaims(c.Request.Context(), &Claims{
			RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
			Permissions:      []string{"auth.user.write"},
		}))
		c.Next()
	})
	router.GET("/v1/items", RequirePermissionClaimsHandler(PermissionClaimsPolicy{
		RequiredPermission: "auth.user.write",
	}, func(c *gin.Context, claims *Claims) error {
		ran = claims.Subject == "user-1"
		return nil
	}, func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)

	if !ran {
		t.Fatal("validator did not run")
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d want %d", rec.Code, http.StatusNoContent)
	}
}

func TestRequireSubjectTenantClaimsRejectsTenantMismatch(t *testing.T) {
	c, rec := authContext(t, &Claims{RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"}, TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a"}, "01890f8e-7b6d-7cc0-88c4-dc0c0c07398b")
	if _, _, ok := RequireSubjectTenantClaims(c, AuthTenantPolicy{}); ok {
		t.Fatal("RequireSubjectTenantClaims accepted mismatched tenant")
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d want %d", rec.Code, http.StatusForbidden)
	}
}

func TestRequireSubjectTenantClaimsSupportsContextTenantOnlyPolicy(t *testing.T) {
	c, _ := authContext(t, &Claims{RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"}, TenantID: ""}, "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a")
	_, tenantID, ok := RequireSubjectTenantClaims(c, AuthTenantPolicy{
		RequireContextTenant: true,
		MissingTenantCode:    "notification.tenant_required",
		MissingTenantMessage: "tenant is required",
	})
	if !ok {
		t.Fatal("RequireSubjectTenantClaims rejected valid context tenant")
	}
	if tenantID.String() != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a" {
		t.Fatalf("tenantID = %q want 01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", tenantID)
	}

	c, rec := authContext(t, &Claims{RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"}, TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a"}, "")
	if _, _, ok := RequireSubjectTenantClaims(c, AuthTenantPolicy{
		RequireContextTenant: true,
		MissingTenantCode:    "notification.tenant_required",
		MissingTenantMessage: "tenant is required",
	}); ok {
		t.Fatal("RequireSubjectTenantClaims accepted missing context tenant")
	}
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "notification.tenant_required") {
		t.Fatalf("response = %d %s", rec.Code, rec.Body.String())
	}
}

func TestRequireSubjectTenantClaimsRejectsMissingSubject(t *testing.T) {
	c, rec := authContext(t, &Claims{}, "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a")
	if _, _, ok := RequireSubjectTenantClaims(c, AuthTenantPolicy{
		UnauthorizedMessage: "authenticated user is required",
	}); ok {
		t.Fatal("RequireSubjectTenantClaims accepted missing subject")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d want %d", rec.Code, http.StatusUnauthorized)
	}
}

func authContext(t *testing.T, claims *Claims, tenantID string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	ctx := req.Context()
	if claims != nil {
		ctx = mirrorLocalClaims(ctx, claims)
	}
	if tenantID != "" {
		ctx = mirrorTenantID(ctx, tenantID)
	}
	c.Request = req.WithContext(ctx)
	return c, rec
}
