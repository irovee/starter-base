package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/query"
)

func TestMetadataHandlerWithQueryLimitsIncludesNormalizedLimits(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/metadata", MetadataHandlerWithQueryLimits(validHTTPXResourceDefinition(), query.Limits{
		MaxLimit: 25,
		MaxCost:  7,
	}))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metadata", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	for _, want := range []string{`"queryLimits"`, `"maxLimit":25`, `"maxCost":7`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("expected %s in metadata response, got %s", want, rec.Body.String())
		}
	}
}
