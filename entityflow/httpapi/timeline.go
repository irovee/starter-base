package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/entityflow"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/swaggerparams"
)

// TimelinePath is the entity-timeline route mounted under the module
// operations surface. It is read-only and creates no persistence.
const TimelinePath = "/module-operations/entity-timeline"

// TimelineController serves the redacted entity timeline projection. It
// performs no writes and owns no tables.
type TimelineController struct {
	module  string
	service *entityflow.Service
}

// NewTimelineController builds the controller. The service is required; store
// wiring stays in bootstrap.
func NewTimelineController(module string, service *entityflow.Service) (*TimelineController, error) {
	if module == "" || service == nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "timeline module and service are required", nil)
	}
	return &TimelineController{module: module, service: service}, nil
}

// TimelineRoutes declares the typed route metadata mounted by Base.
func TimelineRoutes(module string) []httpx.RouteDef[*TimelineController] {
	read := httpx.ResourceAction(module, "operations", httpx.ActionRead, "inspect workspace background operations").Code
	return []httpx.RouteDef[*TimelineController]{
		{
			Name: "EntityTimeline", Method: http.MethodGet, Path: TimelinePath,
			Handler: func(c *TimelineController) gin.HandlerFunc {
				return httpx.RequireExactPermissionMiddleware(string(read))(c.timeline)
			},
			Security: httpx.RouteSecurity{Permission: httpx.Permission(read)},
			Doc:      swaggerparams.RouteDoc{Tag: module + "-operations", Summary: "Inspect one entity communication timeline", ResponseType: "httpapi.EntityTimelineResponse", ResponseImport: "github.com/irovee/starter-base/entityflow/httpapi"},
		},
	}
}

// RegisterTimelineRoutes mounts the entity timeline on a module router.
func RegisterTimelineRoutes(router gin.IRoutes, controller *TimelineController) error {
	if controller == nil {
		return baseerrors.New(baseerrors.KindValidation, "timeline controller is required", nil)
	}
	return httpx.RegisterRoutes(router, controller, TimelineRoutes(controller.module))
}

// EntityTimelineResponse is the redacted timeline page.
type EntityTimelineResponse struct {
	Items []entityflow.TimelineEvent `json:"items"`
}

func (c *TimelineController) timeline(ctx *gin.Context) {
	if _, _, ok := httpx.RequireSubjectTenantClaims(ctx, httpx.AuthTenantPolicy{RequireContextTenant: true}); !ok {
		return
	}
	for key := range ctx.Request.URL.Query() {
		if key != "entity_type" && key != "entity_id" && key != "limit" {
			httpx.WriteError(ctx, baseerrors.New(baseerrors.KindValidation, "unsupported timeline query field", nil), nil)
			return
		}
	}
	query := entityflow.TimelineQuery{
		EntityType: ctx.Query("entity_type"),
		EntityID:   ctx.Query("entity_id"),
		Limit:      100,
	}
	if raw := ctx.Query("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			httpx.WriteError(ctx, baseerrors.New(baseerrors.KindValidation, "limit must be between 1 and 200", nil), nil)
			return
		}
		query.Limit = parsed
	}
	items, err := c.service.Timeline(ctx.Request.Context(), query)
	if err != nil {
		httpx.WriteError(ctx, err, nil)
		return
	}
	httpx.WriteOK(ctx, EntityTimelineResponse{Items: items})
}
