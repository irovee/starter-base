package httpx

import (
	"path"
	"strings"

	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	"github.com/gin-gonic/gin"
)

// RegisterSwaggerUI mounts the standard Swagger UI handler on a Gin route set.
//
// Architecture role:
//   - Keeps the Swagger UI transport surface base-owned instead of repeating
//     the same router wiring and imports in module HTTP packages.
func RegisterSwaggerUI(routes gin.IRoutes) {
	RegisterNamedSwaggerUI(routes, "/swagger", "swagger")
}

// RegisterNamedSwaggerUI mounts one named Swagger document below routePrefix.
// Aggregated runtimes use this to preserve logical module API boundaries while
// sharing one HTTP process.
func RegisterNamedSwaggerUI(routes gin.IRoutes, routePrefix, instanceName string) {
	routePrefix = "/" + strings.Trim(strings.TrimSpace(routePrefix), "/")
	instanceName = strings.TrimSpace(instanceName)
	if routePrefix == "/" {
		panic("swagger route prefix is required")
	}
	if instanceName == "" {
		panic("swagger instance name is required")
	}
	routes.GET(path.Join(routePrefix, "/*any"), ginSwagger.WrapHandler(
		swaggerFiles.Handler,
		ginSwagger.InstanceName(instanceName),
	))
}
