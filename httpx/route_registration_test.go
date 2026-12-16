package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/swaggerparams"
)

func TestRegisterRoutesRegistersCustomRouteAndSkipsHealthMetadata(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, err := NewGinRouter(RouterConfig{Health: true})
	if err != nil {
		t.Fatalf("new router: %v", err)
	}
	routes := []RouteDef[struct{}]{
		HealthRoute[struct{}](),
		{
			Name:   "ExamplePing",
			Method: http.MethodGet,
			Path:   "/v1/example:ping",
			Handler: func(struct{}) gin.HandlerFunc {
				return func(c *gin.Context) {
					WriteOK(c, gin.H{"status": "ok"})
				}
			},
			Doc: swaggerparams.RouteDoc{
				Tag:          "example",
				Summary:      "Ping example",
				ResponseType: "map[string]string",
			},
		},
	}

	if err := RegisterRoutes(router, struct{}{}, routes); err != nil {
		t.Fatalf("register routes: %v", err)
	}

	for _, target := range []string{"/healthz", "/v1/example:ping"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want %d; body=%s", target, rec.Code, http.StatusOK, rec.Body.String())
		}
	}
}

func TestNewRouteHandlerBuildsRouterAndRegistersRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler, err := NewRouteHandler(RouterConfig{
		Health:         true,
		EnableSecurity: true,
		AccessLogs:     true,
		Readiness: map[string]HealthCheck{
			"test": func(context.Context) error { return nil },
		},
	}, struct{}{}, []RouteDef[struct{}]{
		HealthRoute[struct{}](),
		{
			Name:   "ExamplePing",
			Method: http.MethodGet,
			Path:   "/v1/example:ping",
			Handler: func(struct{}) gin.HandlerFunc {
				return func(c *gin.Context) {
					WriteOK(c, gin.H{"status": "ok"})
				}
			},
			Doc: swaggerparams.RouteDoc{
				Tag:          "example",
				Summary:      "Ping example",
				ResponseType: "map[string]string",
			},
		},
	})
	if err != nil {
		t.Fatalf("new route handler: %v", err)
	}
	for _, target := range []string{"/healthz", "/v1/example:ping"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want %d; body=%s", target, rec.Code, http.StatusOK, rec.Body.String())
		}
	}
}
