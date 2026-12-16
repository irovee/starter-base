package httpx

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
)

// RegisterRoutes registers typed route metadata on a Gin route group.
//
// Architecture contract:
//   - Custom routes should keep runtime registration and Swagger metadata
//     derived from the same RouteDef slice.
//   - The base health route is documented through RouteDef but registered by
//     NewGinRouter when RouterConfig.Health is true.
func RegisterRoutes[Deps any](router gin.IRoutes, deps Deps, routes []RouteDef[Deps]) error {
	if err := ValidateRoutes(routes); err != nil {
		return err
	}
	for _, route := range routes {
		if route.Handler == nil && isBaseHealthRoute(route.Name, route.Method, route.Path) {
			continue
		}
		handler := enforceRouteRequestBoundary(route.Doc.Params, route.Handler(deps))
		switch route.Method {
		case http.MethodGet:
			router.GET(route.Path, handler)
		case http.MethodPost:
			router.POST(route.Path, handler)
		case http.MethodPut:
			router.PUT(route.Path, handler)
		case http.MethodPatch:
			router.PATCH(route.Path, handler)
		case http.MethodDelete:
			router.DELETE(route.Path, handler)
		case http.MethodOptions:
			router.OPTIONS(route.Path, handler)
		case http.MethodHead:
			router.HEAD(route.Path, handler)
		default:
			return fmt.Errorf("route %s method %q is unsupported", route.Name, route.Method)
		}
	}
	return nil
}
