package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRequireInternalServiceToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, configured, provided string
		want                       int
	}{{"valid", "secret", "secret", http.StatusNoContent}, {"wrong", "secret", "other", http.StatusUnauthorized}, {"unconfigured", "", "", http.StatusUnauthorized}} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.GET("/internal", RequireInternalServiceToken(tc.configured), func(c *gin.Context) { c.Status(http.StatusNoContent) })
			req := httptest.NewRequest(http.MethodGet, "/internal", nil)
			if tc.provided != "" {
				req.Header.Set(InternalServiceTokenHeader, tc.provided)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status=%d want=%d", rec.Code, tc.want)
			}
		})
	}
}
