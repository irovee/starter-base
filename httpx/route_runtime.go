package httpx

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// NewGinRouterWithRoutes constructs a base Gin router and registers typed route
// metadata in one step.
//
// Architecture role:
//   - Owns the repeated NewGinRouter + RegisterRoutes assembly for modules that
//     expose custom typed route metadata.
//   - Keeps zero-dependency and dependency-injected route composition behind
//     base httpx instead of repeating the same router bootstrap pattern.
//
// Extension:
//   - Modules with typed custom routes should prefer this helper over manually
//     wiring router bootstrap and route registration.
func NewGinRouterWithRoutes[Deps any](cfg RouterConfig, deps Deps, routes []RouteDef[Deps]) (*gin.Engine, error) {
	router, err := NewProductionGinRouter(cfg)
	if err != nil {
		return nil, err
	}
	if err := RegisterRoutes(router, deps, routes); err != nil {
		return nil, err
	}
	return router, nil
}

// NewRouteHandler constructs an HTTP handler from base router config and typed
// route metadata.
//
// This helper is the base-owned runtime assembly path for modules whose custom
// routes can be expressed as typed RouteDef metadata.
func NewRouteHandler[Deps any](cfg RouterConfig, deps Deps, routes []RouteDef[Deps]) (http.Handler, error) {
	return NewGinRouterWithRoutes(cfg, deps, routes)
}
