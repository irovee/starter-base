package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/saga"
	"github.com/irovee/starter-base/swaggerparams"
)

type SagaController struct{ service *saga.Service }
type SagaListResponse struct {
	Items      []saga.RecoveryRun `json:"items"`
	NextCursor string             `json:"next_cursor,omitempty"`
}
type SagaDefinitionResponse struct {
	Name    string   `json:"name"`
	Version int      `json:"version"`
	Steps   []string `json:"steps"`
}
type SagaDefinitionsResponse struct {
	Items []SagaDefinitionResponse `json:"items"`
}
type SagaRetryRequest struct {
	StepKey          string `json:"step_key" binding:"required"`
	ExpectedRevision int64  `json:"expected_revision" binding:"required,min=1"`
	CommandID        string `json:"command_id" binding:"required,uuid"`
	Reason           string `json:"reason" binding:"required,max=1000"`
	SourceEvidence   string `json:"source_evidence" binding:"required,max=512"`
}

func RegisterSagaRoutes(router gin.IRoutes, module string, service *saga.Service) error {
	if service == nil {
		return fmt.Errorf("saga service required")
	}
	return httpx.RegisterRoutes(router, &SagaController{service: service}, SagaRoutes(module))
}
func SagaRoutes(module string) []httpx.RouteDef[*SagaController] {
	read := httpx.ResourceAction(module, "operations", httpx.ActionRead, "inspect workspace background operations").Code
	execute := httpx.ResourceAction(module, "operations", httpx.PermissionAction("execute"), "control workspace background operations").Code
	route := func(name, method, path string, permission httpx.Permission, response string, handler func(*SagaController) gin.HandlerFunc) httpx.RouteDef[*SagaController] {
		return httpx.RouteDef[*SagaController]{Name: name, Method: method, Path: OperationsPath + path, Handler: func(c *SagaController) gin.HandlerFunc {
			return httpx.RequireExactPermissionMiddleware(string(permission))(handler(c))
		}, Security: httpx.RouteSecurity{Permission: httpx.Permission(permission)}, Doc: swaggerparams.RouteDoc{Tag: module + "-operations", Summary: name, ResponseType: response, ResponseImport: "github.com/irovee/starter-base/moduleops/httpapi"}}
	}
	return []httpx.RouteDef[*SagaController]{
		route("SagaDefinitions", http.MethodGet, "/saga-definitions", read, "httpapi.SagaDefinitionsResponse", func(c *SagaController) gin.HandlerFunc { return c.definitions }),
		route("SagaRuns", http.MethodGet, "/sagas", read, "httpapi.SagaListResponse", func(c *SagaController) gin.HandlerFunc { return c.list }),
		route("SagaTrace", http.MethodGet, "/sagas/:id", read, "httpapi.SagaTraceResponse", func(c *SagaController) gin.HandlerFunc { return c.trace }),
		route("SagaRetry", http.MethodPost, "/sagas/:id/retry", execute, "httpapi.SagaRecoveryResponse", func(c *SagaController) gin.HandlerFunc { return c.retry }),
		route("SagaCancel", http.MethodPost, "/sagas/:id/cancel", execute, "httpapi.SagaRecoveryResponse", func(c *SagaController) gin.HandlerFunc { return c.cancel }),
	}
}
func (c *SagaController) definitions(ctx *gin.Context) {
	if _, _, ok := httpx.RequireSubjectTenantClaims(ctx, httpx.AuthTenantPolicy{RequireContextTenant: true}); !ok {
		return
	}
	response := SagaDefinitionsResponse{Items: []SagaDefinitionResponse{}}
	for _, definition := range c.service.Definitions() {
		item := SagaDefinitionResponse{Name: definition.Name, Version: definition.Version, Steps: []string{}}
		for _, step := range definition.Steps {
			item.Steps = append(item.Steps, step.Key)
		}
		response.Items = append(response.Items, item)
	}
	httpx.WriteOK(ctx, response)
}
func (c *SagaController) list(ctx *gin.Context) {
	if _, _, ok := httpx.RequireSubjectTenantClaims(ctx, httpx.AuthTenantPolicy{RequireContextTenant: true}); !ok {
		return
	}
	if !validateSagaQuery(ctx, "cursor", "limit", "status", "definition") {
		return
	}
	limit, ok := sagaLimit(ctx)
	if !ok {
		return
	}
	rows, err := c.service.List(ctx.Request.Context(), saga.InspectionQuery{Cursor: ctx.Query("cursor"), Limit: limit, Status: ctx.Query("status"), Definition: ctx.Query("definition")})
	if err != nil {
		httpx.WriteError(ctx, baseerrors.New(baseerrors.KindInternal, "saga inspection failed", err), nil)
		return
	}
	response := SagaListResponse{Items: rows}
	if len(rows) == limit {
		response.NextCursor = rows[len(rows)-1].ID
	}
	httpx.WriteOK(ctx, response)
}
func (c *SagaController) trace(ctx *gin.Context) {
	if _, _, ok := httpx.RequireSubjectTenantClaims(ctx, httpx.AuthTenantPolicy{RequireContextTenant: true}); !ok {
		return
	}
	if !validateSagaQuery(ctx, "after", "limit") {
		return
	}
	limit, ok := sagaLimit(ctx)
	if !ok {
		return
	}
	var after int64
	if raw := ctx.Query("after"); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 0 {
			httpx.WriteError(ctx, baseerrors.New(baseerrors.KindValidation, "after must be nonnegative", nil), nil)
			return
		}
		after = value
	}
	result, err := c.service.Trace(ctx.Request.Context(), ctx.Param("id"), after, limit)
	if err != nil {
		kind := baseerrors.KindInternal
		if errors.Is(err, saga.ErrInspectionNotFound) {
			kind = baseerrors.KindNotFound
		}
		httpx.WriteError(ctx, baseerrors.New(kind, "saga trace is unavailable", err), nil)
		return
	}
	httpx.WriteOK(ctx, result)
}
func (c *SagaController) retry(ctx *gin.Context) {
	claims, _, ok := httpx.RequireSubjectTenantClaims(ctx, httpx.AuthTenantPolicy{RequireContextTenant: true})
	if !ok {
		return
	}
	if !validateSagaQuery(ctx) {
		return
	}
	var request SagaRetryRequest
	if !httpx.BindWorkflowJSON(ctx, &request) {
		return
	}
	commandID, err := uuid.Parse(request.CommandID)
	if err != nil || commandID.Version() != 7 {
		httpx.WriteError(ctx, baseerrors.New(baseerrors.KindValidation, "command_id must be UUIDv7", nil), nil)
		return
	}
	result, _, err := c.service.ResumeRetry(ctx.Request.Context(), saga.ResumeCommand{RunID: ctx.Param("id"), StepKey: request.StepKey, ExpectedRevision: request.ExpectedRevision, IdempotencyKey: request.CommandID, ActorID: claims.Subject, Reason: request.Reason, SourceEvidence: request.SourceEvidence})
	if err != nil {
		httpx.WriteError(ctx, baseerrors.New(baseerrors.KindConflict, "saga recovery preconditions failed", err), nil)
		return
	}
	httpx.WriteOK(ctx, result)
}
func sagaLimit(ctx *gin.Context) (int, bool) {
	limit := 50
	if raw := ctx.Query("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			httpx.WriteError(ctx, baseerrors.New(baseerrors.KindValidation, "limit must be between 1 and 100", nil), nil)
			return 0, false
		}
		limit = value
	}
	return limit, true
}

func (c *SagaController) cancel(ctx *gin.Context) {
	claims, _, ok := httpx.RequireSubjectTenantClaims(ctx, httpx.AuthTenantPolicy{RequireContextTenant: true})
	if !ok {
		return
	}
	if !validateSagaQuery(ctx) {
		return
	}
	var request SagaCancelRequest

	if !httpx.BindWorkflowJSON(ctx, &request) {
		return
	}
	result, _, err := c.service.CancelGoverned(ctx.Request.Context(), saga.CancelCommand{RunID: ctx.Param("id"), CommandID: request.CommandID, ExpectedRevision: request.ExpectedRevision, ActorID: claims.Subject, Reason: request.Reason})
	if err != nil {
		httpx.WriteError(ctx, baseerrors.New(baseerrors.KindConflict, "saga cancellation preconditions failed", err), nil)
		return
	}
	httpx.WriteOK(ctx, result)
}

type SagaTraceResponse = saga.Trace
type SagaRecoveryResponse = saga.RecoveryInspection

type SagaCancelRequest struct {
	CommandID        string `json:"command_id" binding:"required,uuid"`
	ExpectedRevision int64  `json:"expected_revision" binding:"required,min=1"`
	Reason           string `json:"reason" binding:"required,max=1024"`
}

func validateSagaQuery(ctx *gin.Context, allowed ...string) bool {
	for key, values := range ctx.Request.URL.Query() {
		valid := false
		for _, field := range allowed {
			if key == field {
				valid = true
			}
		}
		if !valid || len(values) != 1 {
			httpx.WriteError(ctx, baseerrors.New(baseerrors.KindValidation, "unsupported or repeated saga query field", nil), nil)
			return false
		}
	}
	for _, value := range []string{ctx.Param("id"), ctx.Query("cursor")} {
		if value != "" {
			if _, err := uuid.Parse(value); err != nil {
				httpx.WriteError(ctx, baseerrors.New(baseerrors.KindValidation, "saga identifier must be UUID", nil), nil)
				return false
			}
		}
	}
	return true
}
