package httpx

import (
	"context"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/response"
	baseusecase "github.com/irovee/starter-base/usecase"
)

// TenantAccessGuard verifies tenant-scoped access for guarded CRUD handlers.
//
// Architecture role:
//   - Keeps membership and record-tenant lookup behind a module-owned port.
//   - Lets base own the repeated HTTP policy flow around those checks.
type TenantAccessGuard interface {
	EnsureTenantMember(ctx context.Context, tenantID, userID string) error
	ResolveTenantForRecord(ctx context.Context, table, id, userID string) (string, error)
}

// TenantScopedListCRUDService extends the shared CRUD workflow with the common
// auth-style "list only records visible to this subject within an optional
// tenant scope" operation.
type TenantScopedListCRUDService[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] interface {
	baseusecase.CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response]
	ListByUser(ctx context.Context, userID, tenantID string, q query.Query[K]) ([]Response, error)
}

// TenantGuardedListCRUDHandlerConfig wires a CRUD transport that keeps the
// standard resource metadata/configuration in base while enforcing tenant
// membership and record-tenant resolution before delegated CRUD operations.
type TenantGuardedListCRUDHandlerConfig[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Service               TenantScopedListCRUDService[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]
	Guard                 TenantAccessGuard
	Table                 string
	HTTP                  DomainHTTPConfig[K, Response]
	PatchFieldsQueryParam string
}

// TenantGuardedListCRUDHandler owns the repeated auth-style guarded CRUD HTTP
// policy layer for resources whose list operation is subject-aware.
type TenantGuardedListCRUDHandler[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	resource              *Resource[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response]
	service               TenantScopedListCRUDService[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]
	guard                 TenantAccessGuard
	table                 string
	patchFieldsQueryParam string
}

// NewTenantGuardedListCRUDHandler builds the guarded CRUD handler from shared
// domain HTTP metadata plus a subject-scoped list service and access guard.
func NewTenantGuardedListCRUDHandler[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg TenantGuardedListCRUDHandlerConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (*TenantGuardedListCRUDHandler[T, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	if cfg.Service == nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "tenant guarded crud service is required", nil)
	}
	if cfg.Guard == nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "tenant guarded crud access guard is required", nil)
	}
	resource, err := NewResourceFromDomainConfig[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response](cfg.Service, cfg.HTTP)
	if err != nil {
		return nil, err
	}
	table := cfg.Table
	if table == "" {
		table = cfg.HTTP.ResourceDefinition.TableName
	}
	if table == "" {
		return nil, baseerrors.New(baseerrors.KindValidation, "tenant guarded crud table is required", nil)
	}
	patchFieldsKey := cfg.PatchFieldsQueryParam
	if patchFieldsKey == "" {
		patchFieldsKey = "patch_fields"
	}
	return &TenantGuardedListCRUDHandler[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		resource:              resource,
		service:               cfg.Service,
		guard:                 cfg.Guard,
		table:                 table,
		patchFieldsQueryParam: patchFieldsKey,
	}, nil
}

func (h *TenantGuardedListCRUDHandler[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Create(c *gin.Context) {
	claims, tenantID, ok := RequireSubjectTenantClaims(c, AuthTenantPolicy{RequireContextTenant: true})
	if !ok {
		return
	}
	if err := h.guard.EnsureTenantMember(c.Request.Context(), tenantID.String(), claims.Subject); err != nil {
		h.resource.writeError(c, err)
		return
	}
	c.Request = c.Request.WithContext(WithTenantID(c.Request.Context(), tenantID))
	h.resource.Create(c)
}

func (h *TenantGuardedListCRUDHandler[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]) GetByID(c *gin.Context) {
	claims, ok := RequireSubjectClaims(c, SubjectClaimsPolicy{})
	if !ok {
		return
	}
	tenantID, err := h.guard.ResolveTenantForRecord(c.Request.Context(), h.table, c.Param("id"), claims.Subject)
	if err != nil {
		h.resource.writeError(c, err)
		return
	}
	guardCtx, err := tenantGuardRequestContext(c.Request.Context(), tenantID)
	if err != nil {
		h.resource.writeError(c, err)
		return
	}
	c.Request = c.Request.WithContext(guardCtx)
	h.resource.GetByID(c)
}

func (h *TenantGuardedListCRUDHandler[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]) List(c *gin.Context) {
	start, span := h.resource.startOperation(c, "list")
	defer h.resource.finishOperation(c, "list", start, span)

	claims, ok := RequireSubjectClaims(c, SubjectClaimsPolicy{})
	if !ok {
		return
	}
	q, _ := h.resource.parseQueryFromRequest(c.Request)
	if q.ParseError != nil {
		h.resource.writeError(c, q.ParseError)
		return
	}
	tenantID, _ := TenantIDFromContext(c.Request.Context())
	items, err := h.service.ListByUser(c.Request.Context(), claims.Subject, tenantID.String(), q)
	if err != nil {
		h.resource.writeError(c, err)
		return
	}
	if h.resource.listResponse != nil {
		WriteOK(c, h.resource.listResponse(items, q))
		return
	}
	if err := h.resource.validateResponses(items); err != nil {
		h.resource.writeError(c, err)
		return
	}
	WriteOK(c, response.NewListEnvelope[Response](items, q))
}

func (h *TenantGuardedListCRUDHandler[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Update(c *gin.Context) {
	claims, ok := RequireSubjectClaims(c, SubjectClaimsPolicy{})
	if !ok {
		return
	}
	tenantID, err := h.guard.ResolveTenantForRecord(c.Request.Context(), h.table, c.Param("id"), claims.Subject)
	if err != nil {
		h.resource.writeError(c, err)
		return
	}
	guardCtx, err := tenantGuardRequestContext(c.Request.Context(), tenantID)
	if err != nil {
		h.resource.writeError(c, err)
		return
	}
	c.Request = c.Request.WithContext(guardCtx)
	h.resource.Update(c)
}

func (h *TenantGuardedListCRUDHandler[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Patch(c *gin.Context) {
	start, span := h.resource.startOperation(c, "patch")
	defer h.resource.finishOperation(c, "patch", start, span)

	claims, ok := RequireSubjectClaims(c, SubjectClaimsPolicy{})
	if !ok {
		return
	}
	id := c.Param("id")
	var req PatchRequest
	if err := BindJSONWithOptions(c, &req, h.resource.bindOptions(OperationPatch)); err != nil {
		h.resource.writeError(c, err)
		return
	}
	fields, err := ParseRequiredPatchFieldsQuery(c.Request, h.patchFieldsQueryParam, h.resource.patchFieldResolver)
	if err != nil {
		h.resource.writeError(c, err)
		return
	}
	tenantID, err := h.guard.ResolveTenantForRecord(c.Request.Context(), h.table, id, claims.Subject)
	if err != nil {
		h.resource.writeError(c, err)
		return
	}
	ctx, err := tenantGuardRequestContext(c.Request.Context(), tenantID)
	if err != nil {
		h.resource.writeError(c, err)
		return
	}
	resp, err := h.service.Patch(ctx, id, req, fields)
	if err != nil {
		h.resource.writeError(c, err)
		return
	}
	if err := h.resource.validateResponse(resp); err != nil {
		h.resource.writeError(c, err)
		return
	}
	WriteOK(c, resp)
}

func (h *TenantGuardedListCRUDHandler[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Delete(c *gin.Context) {
	claims, ok := RequireSubjectClaims(c, SubjectClaimsPolicy{})
	if !ok {
		return
	}
	tenantID, err := h.guard.ResolveTenantForRecord(c.Request.Context(), h.table, c.Param("id"), claims.Subject)
	if err != nil {
		h.resource.writeError(c, err)
		return
	}
	guardCtx, err := tenantGuardRequestContext(c.Request.Context(), tenantID)
	if err != nil {
		h.resource.writeError(c, err)
		return
	}
	c.Request = c.Request.WithContext(guardCtx)
	h.resource.Delete(c)
}

// tenantGuardRequestContext binds a module-resolved tenant string to request
// context. Non-canonical values fail closed instead of panicking.
func tenantGuardRequestContext(ctx context.Context, tenantID string) (context.Context, error) {
	id, err := ParseTenantID(tenantID)
	if err != nil {
		return nil, baseerrors.NewWithCode(baseerrors.KindValidation, "validation.invalid_format", "tenant_id must be a canonical UUIDv7", err)
	}
	return WithTenantID(ctx, id), nil
}
