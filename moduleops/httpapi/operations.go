package httpapi

import (
	"errors"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/swaggerparams"
)

const OperationsPath = "/module-operations"

type JobRegistrationResponse struct {
	Availability   moduleops.JobAvailability `json:"availability"`
	ReasonCode     string                    `json:"reason_code"`
	Reason         string                    `json:"reason"`
	Key            string                    `json:"key"`
	Kind           string                    `json:"kind"`
	TimeoutSeconds float64                   `json:"timeout_seconds"`
	MaxAttempts    int                       `json:"max_attempts"`
}
type OperationsInventory struct {
	Module   string                    `json:"module"`
	Mode     string                    `json:"mode"`
	Services []string                  `json:"services"`
	Jobs     []JobRegistrationResponse `json:"jobs"`
}
type OperationsController struct {
	module    string
	service   *moduleops.OperationsService
	inventory func() OperationsInventory
}

func NewOperationsController(module string, service *moduleops.OperationsService, inventory func() OperationsInventory) (*OperationsController, error) {
	if module == "" || service == nil || inventory == nil {
		return nil, fmt.Errorf("operations module, service and inventory required")
	}
	return &OperationsController{module: module, service: service, inventory: inventory}, nil
}
func OperationsRoutes(module string) []httpx.RouteDef[*OperationsController] {
	read := httpx.ResourceAction(module, "operations", httpx.ActionRead, "inspect workspace background operations").Code
	execute := httpx.ResourceAction(module, "operations", httpx.PermissionAction("execute"), "control workspace background operations").Code
	infra := httpx.ResourceAction(module, "runtime", httpx.ActionRead, "inspect infrastructure runtime health").Code
	route := func(name, method, path string, permission httpx.Permission, summary, response string, handler func(*OperationsController) gin.HandlerFunc) httpx.RouteDef[*OperationsController] {
		return httpx.RouteDef[*OperationsController]{Name: name, Method: method, Path: OperationsPath + path,
			Handler: func(c *OperationsController) gin.HandlerFunc {
				return httpx.RequireExactPermissionMiddleware(string(permission))(handler(c))
			},
			Security: httpx.RouteSecurity{Permission: httpx.Permission(permission)}, Doc: swaggerparams.RouteDoc{Tag: module + "-operations", Summary: summary, ResponseType: response, ResponseImport: "github.com/irovee/starter-base/moduleops/httpapi"}}
	}
	return []httpx.RouteDef[*OperationsController]{
		route("OperationsInventory", http.MethodGet, "", read, "Inspect background registrations", "httpapi.OperationsInventory", func(c *OperationsController) gin.HandlerFunc { return c.getInventory }),
		route("OperationsJobs", http.MethodGet, "/jobs", read, "List jobs and schedules", "httpapi.OperationsJobsResponse", func(c *OperationsController) gin.HandlerFunc { return c.jobs }),
		route("OperationsAttempts", http.MethodGet, "/jobs/:id/attempts", read, "List execution attempts", "httpapi.OperationsAttemptsResponse", func(c *OperationsController) gin.HandlerFunc { return c.attempts }),
		route("OperationsWorkers", http.MethodGet, "/workers", infra, "Inspect scheduler owner", "httpapi.OperationsWorkersResponse", func(c *OperationsController) gin.HandlerFunc { return c.workers }),
		route("OperationsCommand", http.MethodPost, "/jobs/:id/commands", execute, "Execute a governed job command", "httpapi.OperationsCommandResponse", func(c *OperationsController) gin.HandlerFunc { return c.command }),
	}
}
func RegisterOperationsRoutes(router gin.IRoutes, controller *OperationsController) error {
	if controller == nil {
		return fmt.Errorf("operations controller required")
	}
	return httpx.RegisterRoutes(router, controller, OperationsRoutes(controller.module))
}

type OperationsJobsResponse struct {
	Items      []moduleops.JobSummary `json:"items"`
	NextCursor string                 `json:"next_cursor,omitempty"`
}
type OperationsAttemptsResponse struct {
	Items      []moduleops.JobAttempt `json:"items"`
	NextCursor string                 `json:"next_cursor,omitempty"`
}
type OperationsWorkersResponse struct {
	Items []moduleops.WorkerOwner `json:"items"`
}

func (c *OperationsController) query(ctx *gin.Context) (moduleops.OperationQuery, bool) {
	claims, _, ok := httpx.RequireSubjectTenantClaims(ctx, httpx.AuthTenantPolicy{RequireContextTenant: true})
	if !ok {
		return moduleops.OperationQuery{}, false
	}
	q := moduleops.OperationQuery{Limit: 50, Cursor: ctx.Query("cursor"), Status: ctx.Query("status"), JobKey: ctx.Query("job_key"), JobID: ctx.Param("id")}
	for key := range ctx.Request.URL.Query() {
		if key != "cursor" && key != "limit" && key != "status" && key != "job_key" {
			c.failure(ctx, baseerrors.New(baseerrors.KindValidation, "unsupported operations query field", nil))
			return q, false
		}
	}
	if raw := ctx.Query("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			c.failure(ctx, baseerrors.New(baseerrors.KindValidation, "limit must be between 1 and 100", nil))
			return q, false
		}
		q.Limit = n
	}
	for _, raw := range []string{q.Cursor, q.JobID} {
		if raw != "" {
			if _, err := uuid.Parse(raw); err != nil {
				c.failure(ctx, baseerrors.New(baseerrors.KindValidation, "invalid operation identifier", nil))
				return q, false
			}
		}
	}
	for _, p := range claims.Permissions {
		if p == c.module+".runtime.read" {
			q.Infrastructure = true
		}
	}
	return q, true
}
func (c *OperationsController) getInventory(ctx *gin.Context) {
	if _, ok := c.query(ctx); ok {
		inventory := c.inventory()
		policies, err := c.service.JobPolicies(ctx.Request.Context())
		if err != nil {
			c.failure(ctx, err)
			return
		}
		byKey := map[string]moduleops.JobPolicy{}
		for _, policy := range policies {
			byKey[policy.Key] = policy
		}
		for i := range inventory.Jobs {
			job := &inventory.Jobs[i]
			if policy, ok := byKey[job.Key]; ok {
				job.Availability = policy.Availability
				job.ReasonCode = policy.ReasonCode
				job.Reason = policy.Reason
			} else if job.Availability == moduleops.JobRegistered {
				job.Availability = moduleops.JobUnavailable
				job.ReasonCode = "job.unreconciled"
				job.Reason = "The scheduler owner has not reconciled this job."
			}
		}
		httpx.WriteOK(ctx, inventory)
	}
}
func (c *OperationsController) jobs(ctx *gin.Context) {
	q, ok := c.query(ctx)
	if !ok {
		return
	}
	items, err := c.service.Jobs(ctx.Request.Context(), q)
	if err != nil {
		c.failure(ctx, err)
		return
	}
	claims, _, _ := httpx.RequireSubjectTenantClaims(ctx, httpx.AuthTenantPolicy{RequireContextTenant: true})
	canExecute, canExecuteGlobal := false, false
	for _, p := range claims.Permissions {
		if p == c.module+".operations.execute" {
			canExecute = true
		}
		if p == c.module+".runtime.execute" {
			canExecuteGlobal = true
		}
	}
	for i := range items {
		if !canExecute || (items[i].Scope != "tenant" && !canExecuteGlobal) {
			items[i].Actions = []string{}
		}
	}
	response := OperationsJobsResponse{Items: items}
	if len(items) == q.Limit {
		response.NextCursor = items[len(items)-1].ID
	}
	httpx.WriteOK(ctx, response)
}
func (c *OperationsController) attempts(ctx *gin.Context) {
	q, ok := c.query(ctx)
	if !ok {
		return
	}
	items, err := c.service.Attempts(ctx.Request.Context(), q)
	if err != nil {
		c.failure(ctx, err)
		return
	}
	response := OperationsAttemptsResponse{Items: items}
	if len(items) == q.Limit {
		response.NextCursor = items[len(items)-1].ID
	}
	httpx.WriteOK(ctx, response)
}
func (c *OperationsController) workers(ctx *gin.Context) {
	if _, ok := c.query(ctx); !ok {
		return
	}
	items, err := c.service.Workers(ctx.Request.Context())
	if err != nil {
		c.failure(ctx, err)
		return
	}
	httpx.WriteOK(ctx, OperationsWorkersResponse{Items: items})
}
func (c *OperationsController) command(ctx *gin.Context) {
	claims, _, ok := httpx.RequireSubjectTenantClaims(ctx, httpx.AuthTenantPolicy{RequireContextTenant: true})
	if !ok {
		return
	}
	var command moduleops.OperationCommand
	if !httpx.BindWorkflowJSON(ctx, &command) {
		return
	}
	command.JobID = ctx.Param("id")
	command.ActorID = claims.Subject
	for _, raw := range []string{command.JobID, command.ID} {
		id, err := uuid.Parse(raw)
		if err != nil || id.Version() != 7 {
			c.failure(ctx, baseerrors.New(baseerrors.KindValidation, "operation and command identifiers must be UUIDv7", nil))
			return
		}
	}
	for _, p := range claims.Permissions {
		if p == c.module+".runtime.execute" {
			command.Infrastructure = true
		}
	}
	result, err := c.service.Execute(ctx.Request.Context(), command)
	if err != nil {
		c.failure(ctx, err)
		return
	}
	httpx.WriteOK(ctx, result)
}
func (c *OperationsController) failure(ctx *gin.Context, err error) {
	kind, code, message := baseerrors.KindInternal, "operations.failed", "operation could not be completed"
	if errors.Is(err, moduleops.ErrJobUnavailable) {
		kind, code, message = baseerrors.KindConflict, "operations.job_unavailable", "job execution is unavailable; inspect availability and hold details"
	}
	if errors.Is(err, moduleops.ErrOperationConflict) {
		kind, code, message = baseerrors.KindConflict, "operations.conflict", "operation state or revision changed"
	}
	if errors.Is(err, moduleops.ErrOperationNotFound) {
		kind, code, message = baseerrors.KindNotFound, "operations.not_found", "operation not found"
	}
	var application *baseerrors.AppError
	if errors.As(err, &application) {
		httpx.WriteError(ctx, err, nil)
		return
	}
	httpx.WriteError(ctx, baseerrors.NewWithCode(kind, code, message, err), nil)
}

type OperationsCommandResponse = moduleops.OperationReceipt
