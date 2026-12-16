package httpx

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/irovee/starter-base/repository"
)

type jwtTestPermissionCatalogResolver struct{ catalog PermissionCatalog }

func (r jwtTestPermissionCatalogResolver) ResolvePermissionCatalog(context.Context, string, string) (PermissionCatalog, error) {
	return r.catalog, nil
}

func TestJWTAuthHydratesEffectiveOrganizationalAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := []byte("secret")
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "user-1",
			Audience:  jwt.ClaimStrings{"crm"},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
		TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1",
		AuthorizationVersion: 7, HierarchyVersion: 11,
		AccessScopes: []AccessScopeClaim{
			{RoleID: "role-1", PermissionPatterns: []string{"crm.account.read"}, Effect: "allow", Type: "legal_entity", ID: "entity-1"},
			{RoleID: "role-2", PermissionPatterns: []string{"crm.*"}, Effect: "allow", Type: "tenant", ID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", IncludeDescendants: true},
		},
	})
	raw, err := token.SignedString(secret)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}

	router := gin.New()
	router.Use(JWTAuth(JWTConfig{KeyFunc: HMACKeyFunc(secret), SigningMethods: []string{"HS256"}, Required: true, Audiences: []string{"crm"}, ExpirationRequired: true}))
	router.GET("/protected", func(c *gin.Context) {
		access, ok := repository.EffectiveAccessFromContext(c.Request.Context())
		if !ok || access.AuthorizationVersion != 7 || access.HierarchyVersion != 11 {
			c.Status(http.StatusInternalServerError)
			return
		}
		if len(access.Allowed["legal_entity"]) != 1 || len(access.Allowed["*"]) != 1 || len(access.Grants) != 2 {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestJWTAuthFailsClosedForUnvalidatedSupportGrant_PWL022(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := []byte("secret")
	claims := Claims{RegisteredClaims: jwt.RegisteredClaims{Subject: "customer-admin", Audience: jwt.ClaimStrings{"crm"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}, TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", PartnerID: "partner-1", Permissions: []string{"crm.account.read"}, SupportGrantID: "grant-1", Actor: &ActorClaim{Subject: "client:support"}}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}
	request := func(validator func(context.Context, *Claims) error) int {
		r := gin.New()
		r.Use(JWTAuth(JWTConfig{KeyFunc: HMACKeyFunc(secret), SigningMethods: []string{"HS256"}, Required: true, Audiences: []string{"crm"}, ExpirationRequired: true, SupportGrantValidator: validator}))
		r.GET("/protected", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.Header.Set("Authorization", "Bearer "+raw)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := request(nil); got != http.StatusUnauthorized {
		t.Fatalf("missing validator status=%d", got)
	}
	if got := request(func(context.Context, *Claims) error { return nil }); got != http.StatusNoContent {
		t.Fatalf("active grant status=%d", got)
	}
	if got := request(func(context.Context, *Claims) error { return fmt.Errorf("revoked") }); got != http.StatusUnauthorized {
		t.Fatalf("revoked grant status=%d", got)
	}
}

func TestJWTAuthHydratesCompactOrganizationalAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := []byte("secret")
	catalog, version := mustCanonicalCatalog(t, []string{"crm.account.read", "crm.account.write"})
	bits := mustEncodeLocalBits(t, catalog, catalog)
	claims := Claims{
		RegisteredClaims: jwt.RegisteredClaims{Issuer: "https://auth.example/tenants/crm", Subject: "user-1", Audience: jwt.ClaimStrings{"crm"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
		TenantID:         "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", PermissionFormat: PermissionFormatBitset, PermissionCatalogVersion: version, PermissionBits: bits,
		AuthorizationVersion: 7, HierarchyVersion: 11,
		AccessScopes: []AccessScopeClaim{{RoleID: "owner", InheritPermissions: true, Effect: "allow", Type: "tenant", ID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", IncludeDescendants: true}},
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}

	router := gin.New()
	router.Use(JWTAuth(JWTConfig{
		KeyFunc: HMACKeyFunc(secret), SigningMethods: []string{"HS256"}, Required: true, Audiences: []string{"crm"}, ExpirationRequired: true,
		PermissionCatalogResolver: jwtTestPermissionCatalogResolver{catalog: PermissionCatalog{Version: version, Permissions: catalog}},
	}))
	router.GET("/protected", func(c *gin.Context) {
		access, ok := repository.EffectiveAccessFromContext(c.Request.Context())
		if !ok || len(access.Grants) != 1 || len(access.Grants[0].PermissionPatterns) != 2 {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestJWTAuthValidatesIssuerAudienceAndExpiration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := []byte("secret")
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":       "user-1",
		"tenant_id": "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f",
		"iss":       "https://auth.example.com",
		"aud":       "school",
		"exp":       time.Now().Add(time.Hour).Unix(),
	})
	raw, err := token.SignedString(secret)
	if err != nil {
		t.Fatalf("SignedString() error = %v", err)
	}

	router := gin.New()
	router.Use(JWTAuth(JWTConfig{
		KeyFunc:            HMACKeyFunc(secret),
		SigningMethods:     []string{"HS256"},
		Required:           true,
		Issuer:             "https://auth.example.com/",
		Audiences:          []string{"school"},
		ExpirationRequired: true,
	}))
	router.GET("/protected", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestJWTAuthRejectsWrongAudience(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := []byte("secret")
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":       "user-1",
		"tenant_id": "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f",
		"iss":       "https://auth.example.com",
		"aud":       "other",
		"exp":       time.Now().Add(time.Hour).Unix(),
	})
	raw, err := token.SignedString(secret)
	if err != nil {
		t.Fatalf("SignedString() error = %v", err)
	}

	router := gin.New()
	router.Use(JWTAuth(JWTConfig{
		KeyFunc:            HMACKeyFunc(secret),
		SigningMethods:     []string{"HS256"},
		Required:           true,
		Issuer:             "https://auth.example.com",
		Audiences:          []string{"school"},
		ExpirationRequired: true,
	}))
	router.GET("/protected", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestJWTAuthAcceptsAnyConfiguredAudience(t *testing.T) {
	raw := signedJWT(t, []byte("secret"), "notification-api", "app-1")
	router := protectedJWTRouter([]byte("secret"), JWTConfig{Audiences: []string{"crm-api", "notification-api"}})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func signedJWT(t *testing.T, secret []byte, audience, appID string) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "user-1", "tenant_id": "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", "app_id": appID,
		"iss": "https://auth.example.com", "aud": audience,
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	raw, err := token.SignedString(secret)
	if err != nil {
		t.Fatalf("SignedString() error = %v", err)
	}
	return raw
}

func protectedJWTRouter(secret []byte, overrides JWTConfig) *gin.Engine {
	gin.SetMode(gin.TestMode)
	overrides.KeyFunc = HMACKeyFunc(secret)
	overrides.SigningMethods = []string{"HS256"}
	overrides.Required = true
	overrides.Issuer = "https://auth.example.com"
	overrides.ExpirationRequired = true
	router := gin.New()
	router.Use(JWTAuth(overrides))
	router.GET("/protected", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	return router
}

func TestJWTAuthRejectsCustomClaimsValidatorFailure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := []byte("secret")
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":       "user-1",
		"tenant_id": "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f",
		"iss":       "https://auth.example.com",
		"aud":       "school-api",
		"exp":       time.Now().Add(time.Hour).Unix(),
	})
	raw, err := token.SignedString(secret)
	if err != nil {
		t.Fatalf("SignedString() error = %v", err)
	}

	router := gin.New()
	router.Use(JWTAuth(JWTConfig{
		KeyFunc:            HMACKeyFunc(secret),
		SigningMethods:     []string{"HS256"},
		Required:           true,
		Audiences:          []string{"school-api"},
		ExpirationRequired: true,
		ClaimsValidator: func(*Claims) error {
			return fmt.Errorf("reject")
		},
	}))
	router.GET("/protected", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}
