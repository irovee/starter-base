package httpx

import "github.com/gin-gonic/gin"

// RouteGroup creates a child route group and applies the provided middleware
// in order. Nil middleware entries are ignored.
func RouteGroup(routes gin.IRouter, path string, middlewares ...gin.HandlerFunc) gin.IRouter {
	group := routes.Group(path)
	chain := make([]gin.HandlerFunc, 0, len(middlewares))
	for _, middleware := range middlewares {
		if middleware != nil {
			chain = append(chain, middleware)
		}
	}
	if len(chain) > 0 {
		group.Use(chain...)
	}
	return group
}

// RegisterCRUDRouteGroup creates a child route group, applies the provided
// middleware in order, and binds CRUD route surfaces on that group.
func RegisterCRUDRouteGroup(routes gin.IRouter, path string, bindings []CRUDRouteBinding, middlewares ...gin.HandlerFunc) gin.IRouter {
	group := RouteGroup(routes, path, middlewares...)
	RegisterCRUDRouteBindings(group, bindings...)
	return group
}
