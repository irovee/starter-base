package httpx

import (
	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/query"
)

// MetadataHandler returns a Gin handler that serves the resource metadata
// response for def.
//
// FRAMEWORK-EXTENSION-POINT:
// Generated modules should expose metadata through this handler so clients,
// Swagger tooling, and AI agents see the same field/relation/query contract the
// server enforces.
func MetadataHandler(def basemetadata.ResourceDefinition) gin.HandlerFunc {
	return func(c *gin.Context) {
		WriteOK(c, def.MetadataResponse())
	}
}

// MetadataHandlerWithQueryLimits returns metadata plus the effective query
// complexity limits for the resource.
//
// API contract:
//   - Limits are normalized before exposure so clients see the same budgets
//     enforced by query.ParseQuery and repository validation.
func MetadataHandlerWithQueryLimits(def basemetadata.ResourceDefinition, limits query.Limits) gin.HandlerFunc {
	normalized := query.NormalizeLimits(limits)
	return func(c *gin.Context) {
		WriteOK(c, def.MetadataResponseWithQueryLimits(&basemetadata.QueryLimitsDefinition{
			MaxLimit:            normalized.MaxLimit,
			MaxOffset:           normalized.MaxOffset,
			MaxIncludeDepth:     normalized.MaxIncludeDepth,
			MaxIncludeCount:     normalized.MaxIncludeCount,
			MaxSelectFields:     normalized.MaxSelectFields,
			MaxSortFields:       normalized.MaxSortFields,
			MaxFilterConditions: normalized.MaxFilterConditions,
			MaxFilterDepth:      normalized.MaxFilterDepth,
			MaxInValues:         normalized.MaxInValues,
			MaxCost:             normalized.MaxCost,
		}))
	}
}

// RegisterMetadataRoute registers a GET metadata route for def.
//
// Extension:
//   - Use RegisterMetadataRouteWithQueryLimits for public list resources so
//     clients can discover query budgets.
func RegisterMetadataRoute(router gin.IRoutes, path string, def basemetadata.ResourceDefinition) {
	router.GET(path, MetadataHandler(def))
}

// RegisterMetadataRouteWithQueryLimits registers a metadata route that includes
// normalized query budgets.
func RegisterMetadataRouteWithQueryLimits(router gin.IRoutes, path string, def basemetadata.ResourceDefinition, limits query.Limits) {
	router.GET(path, MetadataHandlerWithQueryLimits(def, limits))
}
