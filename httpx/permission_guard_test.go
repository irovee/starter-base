package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRequireAnyPermissionHandlerAllowsMatchingPermission(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/v1/items", RequireAnyPermissionHandler(AnyPermissionHandlerConfig{
		Permissions: []string{"item.read", "item.admin"},
		HasPermission: func(c *gin.Context, permission string) bool {
			return permission == "item.admin"
		},
	}, func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestRequireAnyPermissionHandlerRunsDeniedHook(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	missing := ""
	router.GET("/v1/items", RequireAnyPermissionHandler(AnyPermissionHandlerConfig{
		Permissions: []string{"item.read", "item.admin"},
		HasPermission: func(c *gin.Context, permission string) bool {
			return false
		},
		OnDenied: func(c *gin.Context, want string) {
			missing = want
			c.Status(http.StatusForbidden)
		},
	}, nil))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if missing != "item.read or item.admin" {
		t.Fatalf("missing = %q, want %q", missing, "item.read or item.admin")
	}
}

func TestRequireAnyPermissionHandlerUsesDefaultForbiddenEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/v1/items", RequireAnyPermissionHandler(AnyPermissionHandlerConfig{
		Permissions: []string{"item.read"},
		HasPermission: func(c *gin.Context, permission string) bool {
			return false
		},
	}, nil))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}
