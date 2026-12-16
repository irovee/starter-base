package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRequireHeaderPermissionRejectsMissingPermission(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodGet, "/v1/test", nil)
	req.Header.Set("X-PERMISSIONS", "perm.read")
	c.Request = req

	ok := RequireHeaderPermission(c, HeaderPermissionPolicy{
		HeaderName:              "X-PERMISSIONS",
		RequiredPermission:      "perm.write",
		PermissionDeniedCode:    "test.permission_denied",
		PermissionDeniedMessage: "permission denied",
	})
	if ok {
		t.Fatal("RequireHeaderPermission accepted missing permission")
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d want %d body=%s", rec.Code, http.StatusForbidden, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"test.permission_denied"`) {
		t.Fatalf("missing permission-denied code: %s", rec.Body.String())
	}
}

func TestRequireHeaderPermissionHandlerCallsNext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/v1/test", RequireHeaderPermissionHandler(HeaderPermissionPolicy{
		HeaderName:         "X-PERMISSIONS",
		RequiredPermission: "perm.read",
	}, func(c *gin.Context) {
		WriteOK(c, gin.H{"ok": true})
	}))

	req := httptest.NewRequest(http.MethodGet, "/v1/test", nil)
	req.Header.Set("X-PERMISSIONS", "perm.read")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d want %d body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}
