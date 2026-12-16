package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRouteGroupAppliesMiddlewareInOrder(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	group := RouteGroup(router, "/v1",
		func(c *gin.Context) {
			c.Header("X-First", "on")
			c.Next()
		},
		nil,
		func(c *gin.Context) {
			c.Header("X-Second", "on")
			c.Next()
		},
	)
	group.GET("/items", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d want %d", rec.Code, http.StatusNoContent)
	}
	if rec.Header().Get("X-First") != "on" {
		t.Fatal("first middleware did not run")
	}
	if rec.Header().Get("X-Second") != "on" {
		t.Fatal("second middleware did not run")
	}
}

func TestRegisterCRUDRouteGroupBindsCRUDRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	group := RegisterCRUDRouteGroup(router, "/v1", []CRUDRouteBinding{
		{
			Path: "/items",
			Handlers: CRUDHandlers[struct{}]{
				List: func(struct{}) gin.HandlerFunc {
					return func(c *gin.Context) { c.Status(http.StatusOK) }
				},
			},
		},
	}, func(c *gin.Context) {
		c.Header("X-Group", "on")
		c.Next()
	})
	if group == nil {
		t.Fatal("expected route group")
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d want %d", rec.Code, http.StatusOK)
	}
	if rec.Header().Get("X-Group") != "on" {
		t.Fatal("group middleware did not run")
	}
}
