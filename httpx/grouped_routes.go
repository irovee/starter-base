package httpx

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// RegisterGroupedRoutes creates a child route group, applies middleware, and
// registers typed route metadata within that group. Absolute route paths under
// the group prefix are normalized to group-relative runtime paths.
func RegisterGroupedRoutes[Deps any](router gin.IRouter, groupPath string, deps Deps, routes []RouteDef[Deps], middlewares ...gin.HandlerFunc) (gin.IRouter, error) {
	group := RouteGroup(router, groupPath, middlewares...)
	normalized, err := groupedRoutes(groupPath, routes)
	if err != nil {
		return nil, err
	}
	if err := RegisterRoutes(group, deps, normalized); err != nil {
		return nil, err
	}
	return group, nil
}

// RegisterGroupedRoutesAndCRUDBindings creates a child route group, applies
// middleware, registers typed route metadata within that group, and then binds
// grouped CRUD handler surfaces on the same group.
func RegisterGroupedRoutesAndCRUDBindings[Deps any](router gin.IRouter, groupPath string, deps Deps, routes []RouteDef[Deps], bindings []CRUDRouteBinding, middlewares ...gin.HandlerFunc) (gin.IRouter, error) {
	group, err := RegisterGroupedRoutes(router, groupPath, deps, routes, middlewares...)
	if err != nil {
		return nil, err
	}
	RegisterCRUDRouteBindings(group, bindings...)
	return group, nil
}

func groupedRoutes[Deps any](groupPath string, routes []RouteDef[Deps]) ([]RouteDef[Deps], error) {
	groupPath = strings.TrimSuffix(groupPath, "/")
	if groupPath == "" {
		groupPath = "/"
	}
	normalized := make([]RouteDef[Deps], 0, len(routes))
	for _, route := range routes {
		next := route
		path, err := normalizeGroupedRoutePath(groupPath, route.Path)
		if err != nil {
			return nil, err
		}
		next.Path = path
		normalized = append(normalized, next)
	}
	return normalized, nil
}

func normalizeGroupedRoutePath(groupPath string, routePath string) (string, error) {
	if routePath == "" {
		return "", nil
	}
	if !strings.HasPrefix(routePath, "/") {
		return routePath, nil
	}
	if groupPath == "/" {
		return routePath, nil
	}
	if routePath == groupPath {
		return "/", nil
	}
	prefix := groupPath + "/"
	if strings.HasPrefix(routePath, prefix) {
		return strings.TrimPrefix(routePath, groupPath), nil
	}
	return routePath, nil
}
