package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRegisterGroupedRoutesNormalizesAbsolutePaths(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	_, err := RegisterGroupedRoutes(router, "/v1", struct{}{}, []RouteDef[struct{}]{
		{
			Name:   "ItemsList",
			Method: http.MethodGet,
			Path:   "/v1/items",
			Doc:    RouteDocBuilder{}.GetDoc("items", "map[string]any"),
			Handler: func(struct{}) gin.HandlerFunc {
				return func(c *gin.Context) { c.Status(http.StatusNoContent) }
			},
		},
	}, func(c *gin.Context) {
		c.Header("X-Group", "on")
		c.Next()
	})
	if err != nil {
		t.Fatalf("RegisterGroupedRoutes() error = %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d want %d", rec.Code, http.StatusNoContent)
	}
	if rec.Header().Get("X-Group") != "on" {
		t.Fatal("group middleware did not run")
	}
}

func TestRegisterGroupedRoutesAllowsRelativePaths(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	_, err := RegisterGroupedRoutes(router, "/v1/ai", struct{}{}, []RouteDef[struct{}]{
		{
			Name:   "Chat",
			Method: http.MethodPost,
			Path:   "/chat",
			Doc:    RouteDocBuilder{}.CreateDoc("ai", "map[string]any", "map[string]any", http.StatusAccepted),
			Handler: func(struct{}) gin.HandlerFunc {
				return func(c *gin.Context) { c.Status(http.StatusAccepted) }
			},
		},
	})
	if err != nil {
		t.Fatalf("RegisterGroupedRoutes() error = %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/ai/chat", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d want %d", rec.Code, http.StatusAccepted)
	}
}

func TestRegisterGroupedRoutesAndCRUDBindingsRegistersBothSurfaces(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	group, err := RegisterGroupedRoutesAndCRUDBindings(
		router,
		"/v1",
		struct{}{},
		[]RouteDef[struct{}]{
			{
				Name:   "Ping",
				Method: http.MethodGet,
				Path:   "/v1/ping",
				Doc:    RouteDocBuilder{}.GetDoc("app", "map[string]any"),
				Handler: func(struct{}) gin.HandlerFunc {
					return func(c *gin.Context) { c.Status(http.StatusNoContent) }
				},
			},
		},
		[]CRUDRouteBinding{
			{
				Path: "/widgets",
				Handlers: CRUDHandlers[struct{}]{
					List: func(struct{}) gin.HandlerFunc {
						return func(c *gin.Context) { c.Status(http.StatusOK) }
					},
				},
			},
		},
	)
	if err != nil {
		t.Fatalf("RegisterGroupedRoutesAndCRUDBindings() error = %v", err)
	}
	if group == nil {
		t.Fatal("expected route group")
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/ping", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("GET /v1/ping status = %d want %d", rec.Code, http.StatusNoContent)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/v1/widgets", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/widgets status = %d want %d", rec.Code, http.StatusOK)
	}
}
