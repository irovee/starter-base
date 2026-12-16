package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRegisterSwaggerUIMountsHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterSwaggerUI(router)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/swagger/index.html", nil)
	router.ServeHTTP(rec, req)
	if rec.Code == http.StatusNotFound {
		t.Fatalf("status = %d, want mounted swagger handler", rec.Code)
	}
}

func TestRegisterNamedSwaggerUIMountsIndependentHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterNamedSwaggerUI(router, "/swagger/workflow", "workflow")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/swagger/workflow/index.html", nil)
	router.ServeHTTP(rec, req)
	if rec.Code == http.StatusNotFound {
		t.Fatalf("status = %d, want mounted named swagger handler", rec.Code)
	}
}
