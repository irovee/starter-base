package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRequireTenantIDReturnsContextTenant(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest("GET", "/", nil)
	c.Request = req.WithContext(mirrorTenantID(req.Context(), "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"))

	value, ok := RequireTenantID(c)
	if !ok || value.String() != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f" {
		t.Fatalf("RequireTenantID() = (%q, %v), want (%q, true)", value, ok, "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f")
	}
}

func TestRequireTenantIDWritesValidationErrorWhenMissing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest("GET", "/", nil)

	value, ok := RequireTenantID(c)
	if ok || !value.IsZero() {
		t.Fatalf("RequireTenantID() = (%q, %v), want (\"\", false)", value, ok)
	}
	if rec.Code != 400 {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestTenantFromClaimsOrHeaderRejectsMismatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(mirrorLocalClaims(c.Request.Context(), &Claims{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c073983"}))
		c.Next()
	})
	router.Use(TenantFromClaimsOrHeader("", true))
	router.GET("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(DefaultTenantHeader, "01890f8e-7b6d-7cc0-88c4-dc0c0c073984")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

func TestTenantFromClaimsRejectsInvalidHeaderWithoutClaim(t *testing.T) {
	router := gin.New()
	router.Use(TenantFromClaims(true))
	router.GET("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(DefaultTenantHeader, "header-tenant")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusBadRequest)
	}
}

func TestTenantFromClaimsRejectsHeaderMismatch(t *testing.T) {
	router := gin.New()
	router.Use(func(c *gin.Context) {
		claims := &Claims{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c073983"}
		c.Request = c.Request.WithContext(mirrorLocalClaims(c.Request.Context(), claims))
		c.Next()
	}, TenantFromClaims(true))
	router.GET("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(DefaultTenantHeader, "01890f8e-7b6d-7cc0-88c4-dc0c0c073984")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusForbidden)
	}
}

func TestTenantFromClaimsUsesVerifiedClaimWithoutHeader(t *testing.T) {
	router := gin.New()
	router.Use(func(c *gin.Context) {
		claims := &Claims{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c073983"}
		c.Request = c.Request.WithContext(mirrorLocalClaims(c.Request.Context(), claims))
		c.Next()
	})
	router.Use(TenantFromClaims(true))
	router.GET("/", func(c *gin.Context) {
		value, _ := TenantIDFromContext(c.Request.Context())
		c.String(http.StatusOK, value.String())
	})

	res := httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/", nil))
	if res.Code != http.StatusOK || res.Body.String() != "01890f8e-7b6d-7cc0-88c4-dc0c0c073983" {
		t.Fatalf("status/body = %d/%q", res.Code, res.Body.String())
	}
}

func TestTenantFromClaimsOrHeaderUsesClaimsTenant(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(mirrorLocalClaims(c.Request.Context(), &Claims{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c073983"}))
		c.Next()
	})
	router.Use(TenantFromClaimsOrHeader("", true))
	router.GET("/", func(c *gin.Context) {
		tenantID, ok := TenantIDFromContext(c.Request.Context())
		if !ok || tenantID.String() != "01890f8e-7b6d-7cc0-88c4-dc0c0c073983" {
			t.Fatalf("tenantID = (%q, %v), want (01890f8e-7b6d-7cc0-88c4-dc0c0c073983, true)", tenantID, ok)
		}
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestTenantFromClaimsOrHeaderRejectsHeaderOnlyAuthority(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(TenantFromClaimsOrHeader("", true))
	router.GET("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(DefaultTenantHeader, "01890f8e-7b6d-7cc0-88c4-dc0c0c073984")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

func TestTenantFromHeaderRejectsOversizedTenantID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(TenantFromHeader("", true))
	router.GET("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(DefaultTenantHeader, "12345678-1234-1234-1234-123456789012x")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestTenantFromClaimsOrHeaderRejectsOversizedClaimsTenant(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(mirrorLocalClaims(c.Request.Context(), &Claims{TenantID: "12345678-1234-1234-1234-123456789012x"}))
		c.Next()
	})
	router.Use(TenantFromClaimsOrHeader("", true))
	router.GET("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}
