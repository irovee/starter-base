package httpx

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/basemetadata"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/repository"
	"github.com/irovee/starter-base/response"
	baseusecase "github.com/irovee/starter-base/usecase"
)

// ResourceFactoryConfig wires a Resource from shared domain basemetadata.
//
// This is the lower-level factory shape. Prefer DomainHTTPConfig when the
// generated domain exposes ResourceDefinition and QueryRelationDefinitions.
//
// ARCHITECTURE-CONTRACT:
// Factories translate metadata into handler configuration only. They must not
// add business rules, database calls, or authorization decisions.
type ResourceFactoryConfig[T any, ID ~string, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Service                      baseusecase.CRUDUseCasePort[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]
	Registry                     query.RelationRegistry
	ResourceDefinition           basemetadata.ResourceDefinition
	RelationResourceDefinitions  map[string]basemetadata.ResourceDefinition
	RootFields                   map[string]K
	SortFields                   map[string]K
	PatchFields                  map[string]K
	FilterFields                 []K
	RelationFields               map[string][]string
	ParseQuery                   func(*http.Request) (query.Query[K], bool)
	ListResponse                 func([]Response, query.Query[K]) any
	Observability                Observability
	MaxBodyBytes                 int64
	QueryLimits                  query.Limits
	RequestValidationDefinition  basemetadata.ResourceDefinition
	ResponseValidationDefinition basemetadata.ResourceDefinition
}

// DomainHTTPConfig wires an HTTP resource directly from domain basemetadata.
//
// The config controls strict query parsing, include/filter allowlists,
// pagination mode, soft-delete query behavior, and the list response envelope.
//
// Composition contract:
//   - Generated modules should prefer this config because it reuses
//     ResourceDefinition, relation definitions, request validation metadata, and
//     response validation metadata from the domain package.
//   - Custom modules may override list envelopes and query limits, but must keep
//     field and relation allowlists metadata-driven.
type DomainHTTPConfig[K ~string, Response any] struct {
	Registry                     query.RelationRegistry
	ResourceDefinition           basemetadata.ResourceDefinition
	RelationResourceDefinitions  map[string]basemetadata.ResourceDefinition
	RootFields                   map[string]K
	SortFields                   map[string]K
	PatchFields                  map[string]K
	FilterFields                 []K
	RelationFields               map[string][]string
	ExcludeIncludes              []string
	PaginationMode               query.PaginationMode
	CursorField                  K
	CursorColumn                 string
	CursorDesc                   bool
	IncludeDeletedKey            string
	DefaultIncludeDeleted        bool
	ListResponse                 func([]Response, query.Query[K]) any
	Observability                Observability
	MaxBodyBytes                 int64
	QueryLimits                  query.Limits
	RequestValidationDefinition  basemetadata.ResourceDefinition
	ResponseValidationDefinition basemetadata.ResourceDefinition
}

// CRUDHandler is the transport surface exposed by standard CRUD HTTP
// resources.
//
// Architecture role:
//   - Lets modules register CRUD routes without wrapping *Resource in
//     module-local forwarding structs.
//   - Keeps the handler contract base-owned so permissioned or grouped route
//     registration does not need per-module copies of the same interface.
type CRUDHandler interface {
	Create(*gin.Context)
	List(*gin.Context)
	GetByID(*gin.Context)
	Update(*gin.Context)
	Patch(*gin.Context)
	Delete(*gin.Context)
}

// CRUDHandlerReadOnly is the transport surface for resources that expose only
// list and get-by-id operations.
type CRUDHandlerReadOnly interface {
	List(*gin.Context)
	GetByID(*gin.Context)
}

// CRUDHandlerArchiveRestore exposes optional archive/restore lifecycle actions
// for resources backed by soft-delete basemetadata.
type CRUDHandlerArchiveRestore interface {
	Archive(*gin.Context)
	Restore(*gin.Context)
}

// CRUDHandlerNoDelete is the transport surface for resources that expose
// standard CRUD routes except delete.
type CRUDHandlerNoDelete interface {
	Create(*gin.Context)
	List(*gin.Context)
	GetByID(*gin.Context)
	Update(*gin.Context)
	Patch(*gin.Context)
}

// CRUDHandlerNoUpdate is the transport surface for resources that expose
// standard CRUD routes except replace/update.
type CRUDHandlerNoUpdate interface {
	Create(*gin.Context)
	List(*gin.Context)
	GetByID(*gin.Context)
	Patch(*gin.Context)
	Delete(*gin.Context)
}

// CRUDHandlerCreateListGetByID is the transport surface for append-only or
// read-mostly resources that support only create, list, and get-by-id.
type CRUDHandlerCreateListGetByID interface {
	Create(*gin.Context)
	List(*gin.Context)
	GetByID(*gin.Context)
}

// CRUDDomainResourceConfig wires a generated CRUD HTTP resource from a
// repository, domain mappers, lifecycle hooks, and basemetadata.
//
// Architecture role:
//   - Keeps repeated CRUDUseCase and Resource construction in base.
//   - Lets modules provide only resource-specific mappers, validation hooks,
//     lifecycle hooks, and list envelope mapping.
//
// Boundary contract:
//   - Repository implementations stay behind BaseRepositoryPort.
//   - HTTP request/response DTOs stay at the transport edge.
//   - Business modules must not duplicate CRUD orchestration when this helper
//     can express the resource.
type CRUDDomainResourceConfig[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Repo                      repository.BaseRepositoryPort[T, string, K]
	HTTP                      DomainHTTPConfig[K, Response]
	UseStringIDAuditLifecycle bool
	Create                    func(context.Context, CreateRequest) (*T, error)
	Update                    func(context.Context, *T, UpdateRequest) error
	Patch                     func(context.Context, *T, PatchRequest) error
	Response                  func(context.Context, *T) Response
	Validate                  func(context.Context, *T) error
	BusinessRule              func(context.Context, *T) error
	PrePatchCheck             func(context.Context, *T, PatchRequest, []K) error
	PatchCheck                func(context.Context, *T, []K) error
	PatchFields               func(context.Context, *T, []K) ([]K, error)
	PrepareAdd                func(*T) error
	PrepareWrite              func(*T) error
	BeforeAdd                 func(*T) error
	BeforeWrite               func(*T) error
	AfterAdd                  func(context.Context, *T) error
	AfterWrite                func(context.Context, *T) error
	AfterPatch                func(context.Context, *T, []K) error
	Policy                    baseusecase.CRUDPolicy[T, string, K, CreateRequest, UpdateRequest, PatchRequest]
	Public                    bool
}

// MappedCRUDDomainResourceConfig wires a CRUD HTTP resource from standard
// request-to-domain mappers plus basemetadata.
//
// Architecture role:
//   - Removes repeated CRUD resource assembly that only adapts request mappers,
//     response projectors, and optional request-level business hooks.
//   - Keeps normal CRUD handler construction in base when module code does not
//     need a fully custom Create/Update/Patch implementation.
type MappedCRUDDomainResourceConfig[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Repo                      repository.BaseRepositoryPort[T, string, K]
	HTTP                      DomainHTTPConfig[K, Response]
	UseStringIDAuditLifecycle bool
	CreateMapper              func(CreateRequest) *T
	UpdateMapper              func(*T, UpdateRequest)
	PatchMapper               func(*T, PatchRequest)
	ToResponse                func(*T) Response
	ToResponseWithContext     func(context.Context, *T) Response
	BeforeCreateRequest       func(context.Context, CreateRequest) error
	BeforeUpdateRequest       func(context.Context, *T, UpdateRequest) error
	BeforePatchRequest        func(context.Context, *T, PatchRequest) error
	Validate                  func(context.Context, *T) error
	BusinessRule              func(context.Context, *T) error
	PrePatchCheck             func(context.Context, *T, PatchRequest, []K) error
	PatchCheck                func(context.Context, *T, []K) error
	PatchFields               func(context.Context, *T, []K) ([]K, error)
	BeforeAdd                 func(*T) error
	BeforeWrite               func(*T) error
	AfterAdd                  func(context.Context, *T) error
	AfterWrite                func(context.Context, *T) error
	AfterPatch                func(context.Context, *T, []K) error
	Policy                    baseusecase.CRUDPolicy[T, string, K, CreateRequest, UpdateRequest, PatchRequest]
	Public                    bool
}

// PublicMappedCRUDDomainResourceConfig narrows mapped CRUD HTTP resource
// construction to the base string-ID audit lifecycle and public access while
// still allowing module-owned hooks where the simple public helpers are not
// enough.
type PublicMappedCRUDDomainResourceConfig[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Repo                  repository.BaseRepositoryPort[T, string, K]
	HTTP                  DomainHTTPConfig[K, Response]
	CreateMapper          func(CreateRequest) *T
	UpdateMapper          func(*T, UpdateRequest)
	PatchMapper           func(*T, PatchRequest)
	ToResponse            func(*T) Response
	ToResponseWithContext func(context.Context, *T) Response
	BeforeCreateRequest   func(context.Context, CreateRequest) error
	BeforeUpdateRequest   func(context.Context, *T, UpdateRequest) error
	BeforePatchRequest    func(context.Context, *T, PatchRequest) error
	Validate              func(context.Context, *T) error
	BusinessRule          func(context.Context, *T) error
	PrePatchCheck         func(context.Context, *T, PatchRequest, []K) error
	PatchCheck            func(context.Context, *T, []K) error
	PatchFields           func(context.Context, *T, []K) ([]K, error)
	PrepareAdd            func(*T) error
	PrepareWrite          func(*T) error
	BeforeAdd             func(*T) error
	BeforeWrite           func(*T) error
	AfterAdd              func(context.Context, *T) error
	AfterWrite            func(context.Context, *T) error
	AfterPatch            func(context.Context, *T, []K) error
	Policy                baseusecase.CRUDPolicy[T, string, K, CreateRequest, UpdateRequest, PatchRequest]
}

// PublicMappedCRUDHooks narrows the module-owned behavior for public mapped
// CRUD resources when generated/base-owned code already supplies metadata,
// mappers, and the standard string-ID audit transport surface.
type PublicMappedCRUDHooks[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	ToResponseWithContext func(context.Context, *T) Response
	BeforeCreateRequest   func(context.Context, CreateRequest) error
	BeforeUpdateRequest   func(context.Context, *T, UpdateRequest) error
	BeforePatchRequest    func(context.Context, *T, PatchRequest) error
	Validate              func(context.Context, *T) error
	BusinessRule          func(context.Context, *T) error
	PrePatchCheck         func(context.Context, *T, PatchRequest, []K) error
	PatchCheck            func(context.Context, *T, []K) error
	PatchFields           func(context.Context, *T, []K) ([]K, error)
	PrepareAdd            func(*T) error
	PrepareWrite          func(*T) error
	BeforeAdd             func(*T) error
	BeforeWrite           func(*T) error
	AfterAdd              func(context.Context, *T) error
	AfterWrite            func(context.Context, *T) error
	AfterPatch            func(context.Context, *T, []K) error
	Policy                baseusecase.CRUDPolicy[T, string, K, CreateRequest, UpdateRequest, PatchRequest]
}

// ValidatedPublicMappedCRUDRouteConfig narrows the common route-registration
// case where a module owns only metadata, pure request mappers, a list
// envelope, and an entity validator for a public string-ID audit CRUD
// resource.
type ValidatedPublicMappedCRUDRouteConfig[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Routes       gin.IRoutes
	Path         string
	Repo         repository.BaseRepositoryPort[T, string, K]
	HTTP         DomainHTTPConfig[K, Response]
	CreateMapper func(CreateRequest) *T
	UpdateMapper func(*T, UpdateRequest)
	PatchMapper  func(*T, PatchRequest)
	ToResponse   func(*T) Response
	Validate     func(context.Context, *T) error
}

// PublicMappedCRUDRouteConfig narrows the common route-registration case where
// a module owns only metadata, pure request mappers, a list envelope, and a
// small set of lifecycle or validation hooks for a public string-ID audit CRUD
// resource.
type PublicMappedCRUDRouteConfig[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Routes                gin.IRoutes
	Path                  string
	Repo                  repository.BaseRepositoryPort[T, string, K]
	HTTP                  DomainHTTPConfig[K, Response]
	CreateMapper          func(CreateRequest) *T
	UpdateMapper          func(*T, UpdateRequest)
	PatchMapper           func(*T, PatchRequest)
	ToResponse            func(*T) Response
	ToResponseWithContext func(context.Context, *T) Response
	BeforeCreateRequest   func(context.Context, CreateRequest) error
	BeforeUpdateRequest   func(context.Context, *T, UpdateRequest) error
	BeforePatchRequest    func(context.Context, *T, PatchRequest) error
	Validate              func(context.Context, *T) error
	BusinessRule          func(context.Context, *T) error
	PrePatchCheck         func(context.Context, *T, PatchRequest, []K) error
	PatchCheck            func(context.Context, *T, []K) error
	PatchFields           func(context.Context, *T, []K) ([]K, error)
	PrepareAdd            func(*T) error
	PrepareWrite          func(*T) error
	BeforeAdd             func(*T) error
	BeforeWrite           func(*T) error
	AfterAdd              func(context.Context, *T) error
	AfterWrite            func(context.Context, *T) error
	AfterPatch            func(context.Context, *T, []K) error
	Policy                baseusecase.CRUDPolicy[T, string, K, CreateRequest, UpdateRequest, PatchRequest]
}

// NewCRUDDomainResource builds the standard base CRUD use case and HTTP
// resource from domain basemetadata.
//
// Modules should prefer this helper for normal CRUD routes. Custom usecases
// should remain for workflows that cannot be represented as metadata, mappers,
// validation hooks, lifecycle hooks, and policy callbacks.
func NewCRUDDomainResource[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg CRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (*Resource[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	create := cfg.Create
	if cfg.HTTP.ResourceDefinition.Tenant != nil && create != nil {
		create = func(ctx context.Context, request CreateRequest) (*T, error) {
			entity, err := cfg.Create(ctx, request)
			if err != nil || entity == nil {
				return entity, err
			}
			tenantID, ok := TenantIDFromContext(ctx)
			if !ok || tenantID.IsZero() {
				return nil, baseerrors.NewWithCode(baseerrors.KindValidation, "tenant.required", "tenant_id is required", nil)
			}
			if err := DefaultTenantGuard.AssignTenantID(entity, tenantID); err != nil {
				return nil, baseerrors.NewWithCode(baseerrors.KindInternal, "tenant.assignment_failed", "tenant identity could not be assigned", err)
			}
			return entity, nil
		}
	}
	domainCfg := baseusecase.DomainCRUDConfig[
		T,
		K,
		CreateRequest,
		UpdateRequest,
		PatchRequest,
		Response,
	]{
		Repo:          cfg.Repo,
		Create:        create,
		Update:        cfg.Update,
		Patch:         cfg.Patch,
		Response:      cfg.Response,
		Validate:      cfg.Validate,
		BusinessRule:  cfg.BusinessRule,
		PrePatchCheck: cfg.PrePatchCheck,
		PatchCheck:    cfg.PatchCheck,
		PatchFields:   cfg.PatchFields,
		PrepareAdd:    cfg.PrepareAdd,
		PrepareWrite:  cfg.PrepareWrite,
		BeforeAdd:     cfg.BeforeAdd,
		BeforeWrite:   cfg.BeforeWrite,
		AfterAdd:      cfg.AfterAdd,
		AfterWrite:    cfg.AfterWrite,
		AfterPatch:    cfg.AfterPatch,
		Public:        cfg.Public,
		Policy:        cfg.Policy,
	}
	if cfg.UseStringIDAuditLifecycle {
		domainCfg = baseusecase.WithStringIDAuditLifecycle(domainCfg)
	}
	uc, err := baseusecase.NewDomainCRUDUseCase(domainCfg)
	if err != nil {
		return nil, err
	}
	if cfg.HTTP.QueryLimits == (query.Limits{}) {
		cfg.HTTP.QueryLimits = query.DefaultLimits()
	}
	return NewResourceFromDomainConfig[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response](uc, cfg.HTTP)
}

// NewStringIDAuditCRUDDomainResource builds the standard base CRUD use case
// and HTTP resource for domain resources that use the base string ID /
// created_at / updated_at lifecycle.
func NewStringIDAuditCRUDDomainResource[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg CRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (*Resource[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	cfg.UseStringIDAuditLifecycle = true
	return NewCRUDDomainResource(cfg)
}

// NewMappedCRUDDomainResource builds the standard base CRUD use case and HTTP
// resource from request mappers and domain basemetadata.
func NewMappedCRUDDomainResource[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg MappedCRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (*Resource[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	if err := validateMappedCRUDDomainResourceConfig(cfg); err != nil {
		return nil, err
	}
	return NewCRUDDomainResource(CRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo:                      cfg.Repo,
		HTTP:                      cfg.HTTP,
		UseStringIDAuditLifecycle: cfg.UseStringIDAuditLifecycle,
		Create: func(ctx context.Context, req CreateRequest) (*T, error) {
			if cfg.BeforeCreateRequest != nil {
				if err := cfg.BeforeCreateRequest(ctx, req); err != nil {
					return nil, err
				}
			}
			return cfg.CreateMapper(req), nil
		},
		Update: func(ctx context.Context, entity *T, req UpdateRequest) error {
			if cfg.BeforeUpdateRequest != nil {
				if err := cfg.BeforeUpdateRequest(ctx, entity, req); err != nil {
					return err
				}
			}
			cfg.UpdateMapper(entity, req)
			return nil
		},
		Patch: func(ctx context.Context, entity *T, req PatchRequest) error {
			if cfg.BeforePatchRequest != nil {
				if err := cfg.BeforePatchRequest(ctx, entity, req); err != nil {
					return err
				}
			}
			cfg.PatchMapper(entity, req)
			return nil
		},
		Response: func(ctx context.Context, entity *T) Response {
			if cfg.ToResponseWithContext != nil {
				return cfg.ToResponseWithContext(ctx, entity)
			}
			return cfg.ToResponse(entity)
		},
		Validate:      cfg.Validate,
		BusinessRule:  cfg.BusinessRule,
		PrePatchCheck: cfg.PrePatchCheck,
		PatchCheck:    cfg.PatchCheck,
		BeforeAdd:     cfg.BeforeAdd,
		BeforeWrite:   cfg.BeforeWrite,
		AfterAdd:      cfg.AfterAdd,
		AfterWrite:    cfg.AfterWrite,
		AfterPatch:    cfg.AfterPatch,
		Policy:        cfg.Policy,
		Public:        cfg.Public,
	})
}

// NewMappedStringIDAuditCRUDDomainResource builds the standard base CRUD use
// case and HTTP resource for mapped domain resources that use the base string
// ID / created_at / updated_at lifecycle.
func NewMappedStringIDAuditCRUDDomainResource[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg MappedCRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (*Resource[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	cfg.UseStringIDAuditLifecycle = true
	return NewMappedCRUDDomainResource(cfg)
}

// NewPublicMappedStringIDAuditCRUDDomainResource builds the standard base CRUD
// use case and HTTP resource for the common handler case where a resource uses
// pure mapper functions, metadata-driven HTTP config, the base string ID /
// created_at / updated_at lifecycle, and no module-specific hooks beyond
// public access.
func NewPublicMappedStringIDAuditCRUDDomainResource[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	repo repository.BaseRepositoryPort[T, string, K],
	http DomainHTTPConfig[K, Response],
	createMapper func(CreateRequest) *T,
	updateMapper func(*T, UpdateRequest),
	patchMapper func(*T, PatchRequest),
	toResponse func(*T) Response,
) (*Resource[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	return NewMappedStringIDAuditCRUDDomainResource(MappedCRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo:         repo,
		HTTP:         http,
		CreateMapper: createMapper,
		UpdateMapper: updateMapper,
		PatchMapper:  patchMapper,
		ToResponse:   toResponse,
		Public:       true,
	})
}

// NewValidatedPublicMappedStringIDAuditCRUDDomainResource builds the standard
// base CRUD use case and HTTP resource for the common handler case where a
// resource uses pure mapper functions, metadata-driven HTTP config, the base
// string ID / created_at / updated_at lifecycle, public access, and a
// module-specific entity validator.
func NewValidatedPublicMappedStringIDAuditCRUDDomainResource[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	repo repository.BaseRepositoryPort[T, string, K],
	http DomainHTTPConfig[K, Response],
	createMapper func(CreateRequest) *T,
	updateMapper func(*T, UpdateRequest),
	patchMapper func(*T, PatchRequest),
	toResponse func(*T) Response,
	validate func(context.Context, *T) error,
) (*Resource[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	return NewMappedStringIDAuditCRUDDomainResource(MappedCRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo:         repo,
		HTTP:         http,
		CreateMapper: createMapper,
		UpdateMapper: updateMapper,
		PatchMapper:  patchMapper,
		ToResponse:   toResponse,
		Validate:     validate,
		Public:       true,
	})
}

// NewValidatedPublicMappedStringIDAuditCRUDHandler builds the standard public
// mapped CRUD HTTP handler surface for the common case where a resource uses
// pure mapper functions, metadata-driven HTTP config, base string ID / audit
// lifecycle, and a module-specific entity validator.
func NewValidatedPublicMappedStringIDAuditCRUDHandler[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	repo repository.BaseRepositoryPort[T, string, K],
	http DomainHTTPConfig[K, Response],
	createMapper func(CreateRequest) *T,
	updateMapper func(*T, UpdateRequest),
	patchMapper func(*T, PatchRequest),
	toResponse func(*T) Response,
	validate func(context.Context, *T) error,
) (CRUDHandler, error) {
	return NewValidatedPublicMappedStringIDAuditCRUDDomainResource(
		repo,
		http,
		createMapper,
		updateMapper,
		patchMapper,
		toResponse,
		validate,
	)
}

// NewPublicMappedStringIDAuditCRUDDomainResourceWithHooks builds the standard
// base CRUD use case and HTTP resource for public resources that still need
// module-owned validation or lifecycle hooks beyond the narrower public helper
// variants.
func NewPublicMappedStringIDAuditCRUDDomainResourceWithHooks[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg PublicMappedCRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (*Resource[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	return NewMappedStringIDAuditCRUDDomainResource(MappedCRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo:                  cfg.Repo,
		HTTP:                  cfg.HTTP,
		CreateMapper:          cfg.CreateMapper,
		UpdateMapper:          cfg.UpdateMapper,
		PatchMapper:           cfg.PatchMapper,
		ToResponse:            cfg.ToResponse,
		ToResponseWithContext: cfg.ToResponseWithContext,
		BeforeCreateRequest:   cfg.BeforeCreateRequest,
		BeforeUpdateRequest:   cfg.BeforeUpdateRequest,
		BeforePatchRequest:    cfg.BeforePatchRequest,
		Validate:              cfg.Validate,
		BusinessRule:          cfg.BusinessRule,
		PrePatchCheck:         cfg.PrePatchCheck,
		PatchCheck:            cfg.PatchCheck,
		BeforeAdd:             cfg.BeforeAdd,
		BeforeWrite:           cfg.BeforeWrite,
		AfterAdd:              cfg.AfterAdd,
		AfterWrite:            cfg.AfterWrite,
		AfterPatch:            cfg.AfterPatch,
		Policy:                cfg.Policy,
		Public:                true,
	})
}

// NewPublicMappedStringIDAuditCRUDHandlerWithHooks builds the standard public
// mapped CRUD HTTP handler surface when metadata, mappers, and transport
// plumbing are already fixed and the module only needs to contribute business
// hooks or policy callbacks.
func NewPublicMappedStringIDAuditCRUDHandlerWithHooks[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	repo repository.BaseRepositoryPort[T, string, K],
	http DomainHTTPConfig[K, Response],
	createMapper func(CreateRequest) *T,
	updateMapper func(*T, UpdateRequest),
	patchMapper func(*T, PatchRequest),
	toResponse func(*T) Response,
	hooks PublicMappedCRUDHooks[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (CRUDHandler, error) {
	cfg := PublicMappedCRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo:                repo,
		HTTP:                http,
		CreateMapper:        createMapper,
		UpdateMapper:        updateMapper,
		PatchMapper:         patchMapper,
		ToResponse:          toResponse,
		BeforeCreateRequest: hooks.BeforeCreateRequest,
		BeforeUpdateRequest: hooks.BeforeUpdateRequest,
		BeforePatchRequest:  hooks.BeforePatchRequest,
		Validate:            hooks.Validate,
		BusinessRule:        hooks.BusinessRule,
		PrePatchCheck:       hooks.PrePatchCheck,
		PatchCheck:          hooks.PatchCheck,
		BeforeAdd:           hooks.BeforeAdd,
		BeforeWrite:         hooks.BeforeWrite,
		AfterAdd:            hooks.AfterAdd,
		AfterWrite:          hooks.AfterWrite,
		AfterPatch:          hooks.AfterPatch,
		Policy:              hooks.Policy,
	}
	if hooks.ToResponseWithContext != nil {
		cfg.ToResponseWithContext = hooks.ToResponseWithContext
	}
	return NewPublicMappedStringIDAuditCRUDDomainResourceWithHooks(cfg)
}

// NewPublicMappedStringIDAuditCRUDDomainResourceWithContextResponse builds the
// standard base CRUD use case and HTTP resource for the common handler case
// where response projection depends on request context but the rest of the
// resource still uses pure mapper functions and public access.
func NewPublicMappedStringIDAuditCRUDDomainResourceWithContextResponse[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	repo repository.BaseRepositoryPort[T, string, K],
	http DomainHTTPConfig[K, Response],
	createMapper func(CreateRequest) *T,
	updateMapper func(*T, UpdateRequest),
	patchMapper func(*T, PatchRequest),
	toResponse func(context.Context, *T) Response,
) (*Resource[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	return NewMappedStringIDAuditCRUDDomainResource(MappedCRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo:                  repo,
		HTTP:                  http,
		CreateMapper:          createMapper,
		UpdateMapper:          updateMapper,
		PatchMapper:           patchMapper,
		ToResponseWithContext: toResponse,
		Public:                true,
	})
}

// RegisterValidatedPublicMappedStringIDAuditCRUDResource builds and registers a
// public mapped CRUD resource for the common route case where a module owns
// only entity validation beyond the standard metadata-driven CRUD transport.
func RegisterValidatedPublicMappedStringIDAuditCRUDResource[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg ValidatedPublicMappedCRUDRouteConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) error {
	resource, err := NewValidatedPublicMappedStringIDAuditCRUDDomainResource(
		cfg.Repo,
		cfg.HTTP,
		cfg.CreateMapper,
		cfg.UpdateMapper,
		cfg.PatchMapper,
		cfg.ToResponse,
		cfg.Validate,
	)
	if err != nil {
		return err
	}
	resource.Register(cfg.Routes, cfg.Path)
	return nil
}

// RegisterPublicMappedStringIDAuditCRUDResourceWithHooks builds and registers a
// public mapped CRUD resource for the common route case where a module owns
// metadata, mapper functions, and a small set of lifecycle or validation hooks
// beyond the narrower validated helper.
func RegisterPublicMappedStringIDAuditCRUDResourceWithHooks[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg PublicMappedCRUDRouteConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) error {
	resource, err := NewPublicMappedStringIDAuditCRUDDomainResourceWithHooks(
		PublicMappedCRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
			Repo:                  cfg.Repo,
			HTTP:                  cfg.HTTP,
			CreateMapper:          cfg.CreateMapper,
			UpdateMapper:          cfg.UpdateMapper,
			PatchMapper:           cfg.PatchMapper,
			ToResponse:            cfg.ToResponse,
			ToResponseWithContext: cfg.ToResponseWithContext,
			BeforeCreateRequest:   cfg.BeforeCreateRequest,
			BeforeUpdateRequest:   cfg.BeforeUpdateRequest,
			BeforePatchRequest:    cfg.BeforePatchRequest,
			Validate:              cfg.Validate,
			BusinessRule:          cfg.BusinessRule,
			PrePatchCheck:         cfg.PrePatchCheck,
			PatchCheck:            cfg.PatchCheck,
			PatchFields:           cfg.PatchFields,
			PrepareAdd:            cfg.PrepareAdd,
			PrepareWrite:          cfg.PrepareWrite,
			BeforeAdd:             cfg.BeforeAdd,
			BeforeWrite:           cfg.BeforeWrite,
			AfterAdd:              cfg.AfterAdd,
			AfterWrite:            cfg.AfterWrite,
			AfterPatch:            cfg.AfterPatch,
			Policy:                cfg.Policy,
		},
	)
	if err != nil {
		return err
	}
	resource.Register(cfg.Routes, cfg.Path)
	return nil
}

// ResourceConfig wires a generic CRUD HTTP resource to a domain service.
//
// Resolvers are security boundaries: they decide which public fields may be
// filtered, selected, or patched before repository SQL is built.
//
// SECURITY-CONTRACT:
// Only resolver-approved fields may reach use cases or repositories. Raw request
// keys must never be passed through as SQL identifiers.
type ResourceConfig[T any, ID ~string, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Service                      baseusecase.CRUDUseCasePort[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]
	IDParam                      string
	PatchFieldResolver           func(string) (K, bool)
	RelationResolver             query.RelationFieldResolver[K]
	RelationValueResolver        query.RelationFilterValueResolver
	RootFilterResolver           func(string) (K, bool)
	RootSortResolver             func(string) (K, bool)
	RootValueResolver            query.FilterValueResolver
	RootFilterOp                 query.Op
	ParseQuery                   func(*http.Request) (query.Query[K], bool)
	ListResponse                 func([]Response, query.Query[K]) any
	Observability                Observability
	MaxBodyBytes                 int64
	QueryLimits                  query.Limits
	RequestValidationDefinition  basemetadata.ResourceDefinition
	ResponseValidationDefinition basemetadata.ResourceDefinition
}

// Resource exposes reusable Gin CRUD handlers.
//
// It performs request binding, strict PATCH field extraction, query parsing,
// error mapping, and list response shaping while delegating business behavior to
// the use-case service.
//
// ARCHITECTURE-CONTRACT:
// HTTP handlers may call services only. They must not call repositories,
// query builders, transactions, or database clients directly.
//
// AI-MAINTENANCE-NOTE:
// Keep response projection and validation here at the transport boundary. Moving
// projection into services makes business code depend on HTTP field syntax.
type Resource[T any, ID ~string, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	service               baseusecase.CRUDUseCasePort[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]
	idParam               string
	patchFieldResolver    func(string) (K, bool)
	relationResolver      query.RelationFieldResolver[K]
	relationValueResolver query.RelationFilterValueResolver
	rootFilterResolver    func(string) (K, bool)
	rootSortResolver      func(string) (K, bool)
	rootValueResolver     query.FilterValueResolver
	rootFilterOp          query.Op
	parseQuery            func(*http.Request) (query.Query[K], bool)
	listResponse          func([]Response, query.Query[K]) any
	logger                Logger
	metrics               Metrics
	tracer                Tracer
	maxBodyBytes          int64
	queryLimits           query.Limits
	requestDefinition     basemetadata.ResourceDefinition
	responseDefinition    basemetadata.ResourceDefinition
}

// NewResource creates a CRUD resource from explicit resolvers and callbacks.
func NewResource[T any, ID ~string, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg ResourceConfig[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (*Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	if err := validateResourceConfig(cfg); err != nil {
		return nil, err
	}
	idParam := cfg.IDParam
	if idParam == "" {
		idParam = "id"
	}
	obs := normalizeObservability(cfg.Observability)
	return &Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		service:               cfg.Service,
		idParam:               idParam,
		patchFieldResolver:    cfg.PatchFieldResolver,
		relationResolver:      cfg.RelationResolver,
		relationValueResolver: cfg.RelationValueResolver,
		rootFilterResolver:    cfg.RootFilterResolver,
		rootSortResolver:      cfg.RootSortResolver,
		rootValueResolver:     cfg.RootValueResolver,
		rootFilterOp:          cfg.RootFilterOp,
		parseQuery:            cfg.ParseQuery,
		listResponse:          cfg.ListResponse,
		logger:                normalizeLogger(obs.Logger),
		metrics:               normalizeMetrics(obs.Metrics),
		tracer:                normalizeTracer(obs.Tracer),
		maxBodyBytes:          cfg.MaxBodyBytes,
		queryLimits:           query.NormalizeLimits(cfg.QueryLimits),
		requestDefinition:     cfg.RequestValidationDefinition,
		responseDefinition:    firstResourceDefinition(cfg.ResponseValidationDefinition, cfg.RequestValidationDefinition),
	}, nil
}

func validateMappedCRUDDomainResourceConfig[T any, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg MappedCRUDDomainResourceConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) error {
	if cfg.Repo == nil {
		return baseerrors.New(baseerrors.KindValidation, "repository is required", nil)
	}
	if cfg.CreateMapper == nil {
		return baseerrors.New(baseerrors.KindValidation, "create mapper is required", nil)
	}
	if cfg.UpdateMapper == nil {
		return baseerrors.New(baseerrors.KindValidation, "update mapper is required", nil)
	}
	if cfg.PatchMapper == nil {
		return baseerrors.New(baseerrors.KindValidation, "patch mapper is required", nil)
	}
	if cfg.ToResponse == nil && cfg.ToResponseWithContext == nil {
		return baseerrors.New(baseerrors.KindValidation, "response mapper is required", nil)
	}
	return nil
}

// Register attaches the standard CRUD routes to router.
func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Register(router gin.IRoutes, path string) {
	router.POST(path, r.Create)
	router.GET(path, r.List)
	router.GET(path+"/:"+r.idParam, r.GetByID)
	router.PUT(path+"/:"+r.idParam, r.Update)
	router.PATCH(path+"/:"+r.idParam, r.Patch)
	router.DELETE(path+"/:"+r.idParam, r.Delete)
	if r.archiveRestoreService() != nil {
		router.POST(path+"/:"+r.idParam+"/archive", r.Archive)
		router.POST(path+"/:"+r.idParam+"/restore", r.Restore)
	}
}

// Create handles POST create requests.
func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Create(c *gin.Context) {
	start, span := r.startOperation(c, "create")
	defer r.finishOperation(c, "create", start, span)
	var req CreateRequest
	if err := BindJSONWithOptions(c, &req, r.bindOptions(OperationCreate)); err != nil {
		r.writeError(c, err)
		return
	}
	resp, err := r.service.Create(c.Request.Context(), req)
	if err != nil {
		r.writeError(c, err)
		return
	}
	if err := r.validateResponse(resp); err != nil {
		r.writeError(c, err)
		return
	}
	applyOptimisticLockETagHeader(resp, c.Header)
	WriteCreated(c, resp)
}

func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) pathID(c *gin.Context) (ID, bool) {
	raw := c.Param(r.idParam)
	if field, ok := r.requestDefinition.Fields[r.requestDefinition.PrimaryKey]; ok && field.DataType == basemetadata.UUID {
		if _, err := parseUUIDv7(raw); err != nil {
			r.writeError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "validation.uuid_v7_required", "id must be a canonical UUIDv7", err))
			var zero ID
			return zero, false
		}
	}
	return ID(raw), true
}

// GetByID handles GET-by-id requests.
func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) GetByID(c *gin.Context) {
	start, span := r.startOperation(c, "get")
	defer r.finishOperation(c, "get", start, span)
	id, ok := r.pathID(c)
	if !ok {
		return
	}
	resp, err := r.service.GetByID(c.Request.Context(), id)
	if err != nil {
		r.writeError(c, err)
		return
	}
	if err := r.validateResponse(resp); err != nil {
		r.writeError(c, err)
		return
	}
	applyOptimisticLockETagHeader(resp, c.Header)
	WriteOK(c, resp)
}

// List handles list requests and computes total only when count=true is
// requested.
func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) List(c *gin.Context) {
	start, span := r.startOperation(c, "list")
	defer r.finishOperation(c, "list", start, span)
	q, _ := r.parseQueryFromRequest(c.Request)
	items, err := r.service.List(c.Request.Context(), q)
	if err != nil {
		r.writeError(c, err)
		return
	}
	if q.Count {
		total, err := r.service.Count(c.Request.Context(), q)
		if err != nil {
			r.writeError(c, err)
			return
		}
		q.Total = &total
	}
	if r.listResponse != nil {
		WriteOK(c, r.listResponse(items, q))
		return
	}
	if err := r.validateResponses(items); err != nil {
		r.writeError(c, err)
		return
	}
	WriteOK(c, response.NewListEnvelope[Response](items, q))
}

// Update handles full update requests.
func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Update(c *gin.Context) {
	start, span := r.startOperation(c, "update")
	defer r.finishOperation(c, "update", start, span)
	id, ok := r.pathID(c)
	if !ok {
		return
	}
	var req UpdateRequest
	if err := BindJSONWithOptions(c, &req, r.bindOptions(OperationUpdate)); err != nil {
		r.writeError(c, err)
		return
	}
	ctx, err := withOptimisticLockHeader(c.Request.Context(), c.GetHeader(ifMatchHeader))
	if err != nil {
		r.writeError(c, err)
		return
	}
	resp, err := r.service.Update(ctx, id, req)
	if err != nil {
		r.writeError(c, err)
		return
	}
	if err := r.validateResponse(resp); err != nil {
		r.writeError(c, err)
		return
	}
	applyOptimisticLockETagHeader(resp, c.Header)
	WriteOK(c, resp)
}

// Patch handles partial update requests and derives patch fields from the JSON
// object keys.
func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Patch(c *gin.Context) {
	start, span := r.startOperation(c, "patch")
	defer r.finishOperation(c, "patch", start, span)
	id, ok := r.pathID(c)
	if !ok {
		return
	}
	var req PatchRequest
	raw, err := BindJSONBodyWithOptions(c, &req, r.bindOptions(OperationPatch))
	if err != nil {
		r.writeError(c, err)
		return
	}
	fields, err := r.patchFieldsFromBody(raw)
	if err != nil {
		r.writeError(c, err)
		return
	}
	ctx, err := withOptimisticLockHeader(c.Request.Context(), c.GetHeader(ifMatchHeader))
	if err != nil {
		r.writeError(c, err)
		return
	}
	resp, err := r.service.Patch(ctx, id, req, fields)
	if err != nil {
		r.writeError(c, err)
		return
	}
	if err := r.validateResponse(resp); err != nil {
		r.writeError(c, err)
		return
	}
	applyOptimisticLockETagHeader(resp, c.Header)
	WriteOK(c, resp)
}

// Delete handles delete requests by id.
func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Delete(c *gin.Context) {
	start, span := r.startOperation(c, "delete")
	defer r.finishOperation(c, "delete", start, span)
	id, ok := r.pathID(c)
	if !ok {
		return
	}
	if err := r.service.Delete(c.Request.Context(), id); err != nil {
		r.writeError(c, err)
		return
	}
	WriteNoContent(c)
}

// Archive handles archive requests by id when the bound service supports
// archive/restore lifecycle controls.
func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Archive(c *gin.Context) {
	start, span := r.startOperation(c, "archive")
	defer r.finishOperation(c, "archive", start, span)
	service := r.archiveRestoreService()
	if service == nil {
		r.writeError(c, baseerrors.New(baseerrors.KindValidation, "archive is not supported", nil))
		return
	}
	id, ok := r.pathID(c)
	if !ok {
		return
	}
	if err := service.Archive(c.Request.Context(), id); err != nil {
		r.writeError(c, err)
		return
	}
	WriteNoContent(c)
}

// Restore handles restore requests by id when the bound service supports
// archive/restore lifecycle controls.
func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Restore(c *gin.Context) {
	start, span := r.startOperation(c, "restore")
	defer r.finishOperation(c, "restore", start, span)
	service := r.archiveRestoreService()
	if service == nil {
		r.writeError(c, baseerrors.New(baseerrors.KindValidation, "restore is not supported", nil))
		return
	}
	id, ok := r.pathID(c)
	if !ok {
		return
	}
	if err := service.Restore(c.Request.Context(), id); err != nil {
		r.writeError(c, err)
		return
	}
	WriteNoContent(c)
}

func (r *Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) archiveRestoreService() baseusecase.ArchiveRestoreUseCasePort[ID] {
	service, ok := any(r.service).(baseusecase.ArchiveRestoreUseCasePort[ID])
	if !ok {
		return nil
	}
	return service
}

// NewResourceFromRegistry creates a Resource from an explicit relation registry
// plus metadata-derived field defaults.
func NewResourceFromRegistry[T any, ID ~string, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg ResourceFactoryConfig[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (*Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	if err := validateResourceFactoryConfig(cfg); err != nil {
		return nil, err
	}
	registry := cfg.Registry
	if len(registry.Relationships) == 0 && len(cfg.RelationResourceDefinitions) > 0 {
		registry = query.RelationRegistryFromDefinitions(cfg.ResourceDefinition, cfg.RelationResourceDefinitions)
	}
	fieldDefaults := fieldDefaultsConfig[K]{
		ResourceDefinition:          cfg.ResourceDefinition,
		RelationResourceDefinitions: cfg.RelationResourceDefinitions,
		RootFields:                  cfg.RootFields,
		SortFields:                  cfg.SortFields,
		PatchFields:                 cfg.PatchFields,
		FilterFields:                cfg.FilterFields,
		RelationFields:              cfg.RelationFields,
	}
	rootFields := rootFieldMap(fieldDefaults)
	sortFields := sortFieldMap(fieldDefaults)
	patchFields := patchFieldMap(fieldDefaults)
	relationFields := relationFilterFieldMap(fieldDefaults)
	relationResolver := relationFieldResolver[K](relationFields, registry)
	var rootValueResolver query.FilterValueResolver
	if len(cfg.ResourceDefinition.Fields) > 0 {
		rootValueResolver = query.ValueResolverFromDefinition(cfg.ResourceDefinition)
	}
	var relationValueResolver query.RelationFilterValueResolver
	if len(registry.ValueResolvers) > 0 {
		relationValueResolver = func(relation, field string, op query.Op, value any) (any, error) {
			return query.RelationFilterValueFromRegistry(relation, field, op, value, registry)
		}
	}
	return NewResource(ResourceConfig[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Service:                      cfg.Service,
		RelationResolver:             relationResolver,
		RelationValueResolver:        relationValueResolver,
		RootFilterResolver:           query.RootFilterResolverFromMap(rootFields),
		RootSortResolver:             query.RootFilterResolverFromMap(sortFields),
		RootValueResolver:            rootValueResolver,
		PatchFieldResolver:           query.RootFilterResolverFromMap(patchFields),
		ParseQuery:                   cfg.ParseQuery,
		ListResponse:                 cfg.ListResponse,
		Observability:                cfg.Observability,
		MaxBodyBytes:                 cfg.MaxBodyBytes,
		QueryLimits:                  cfg.QueryLimits,
		RequestValidationDefinition:  cfg.ResourceDefinition,
		ResponseValidationDefinition: cfg.ResourceDefinition,
	})
}

// NewResourceFromDomainConfig creates a Resource from generated domain basemetadata.
func NewResourceFromDomainConfig[T any, ID ~string, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	service baseusecase.CRUDUseCasePort[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response],
	cfg DomainHTTPConfig[K, Response],
) (*Resource[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	cfg = applyDomainPaginationDefaults(cfg)
	if err := validateDomainHTTPConfig(cfg); err != nil {
		return nil, err
	}
	fieldDefaults := fieldDefaultsConfig[K]{
		ResourceDefinition:          cfg.ResourceDefinition,
		RelationResourceDefinitions: cfg.RelationResourceDefinitions,
		RootFields:                  cfg.RootFields,
		SortFields:                  cfg.SortFields,
		PatchFields:                 cfg.PatchFields,
		FilterFields:                cfg.FilterFields,
		RelationFields:              cfg.RelationFields,
	}
	rootFields := rootFieldMap(fieldDefaults)
	sortFields := sortFieldMap(fieldDefaults)
	registry := cfg.Registry
	if len(registry.Relationships) == 0 && len(cfg.RelationResourceDefinitions) > 0 {
		registry = query.RelationRegistryFromDefinitions(cfg.ResourceDefinition, cfg.RelationResourceDefinitions)
	}
	relationFields := relationFilterFieldMap(fieldDefaults)
	relationResolver := relationFieldResolver[K](relationFields, registry)
	var rootValueResolver query.FilterValueResolver
	if len(cfg.ResourceDefinition.Fields) > 0 {
		rootValueResolver = query.ValueResolverFromDefinition(cfg.ResourceDefinition)
	}
	var relationValueResolver query.RelationFilterValueResolver
	if len(registry.ValueResolvers) > 0 {
		relationValueResolver = func(relation, field string, op query.Op, value any) (any, error) {
			return query.RelationFilterValueFromRegistry(relation, field, op, value, registry)
		}
	}
	return NewResourceFromRegistry(ResourceFactoryConfig[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Service:                      service,
		Registry:                     registry,
		ResourceDefinition:           cfg.ResourceDefinition,
		RelationResourceDefinitions:  cfg.RelationResourceDefinitions,
		RootFields:                   cfg.RootFields,
		PatchFields:                  cfg.PatchFields,
		FilterFields:                 cfg.FilterFields,
		RelationFields:               relationFields,
		Observability:                cfg.Observability,
		MaxBodyBytes:                 cfg.MaxBodyBytes,
		QueryLimits:                  cfg.QueryLimits,
		RequestValidationDefinition:  cfg.ResourceDefinition,
		ResponseValidationDefinition: cfg.ResourceDefinition,
		ParseQuery: func(r *http.Request) (query.Query[K], bool) {
			q, fieldsMode := query.ParseQuery[K](r, query.ParseOptions[K]{
				PaginationMode:        cfg.PaginationMode,
				CursorField:           cfg.CursorField,
				CursorColumn:          cfg.CursorColumn,
				CursorDesc:            cfg.CursorDesc,
				IncludeDeletedKey:     cfg.IncludeDeletedKey,
				DefaultIncludeDeleted: cfg.DefaultIncludeDeleted,
				RelationResolver:      relationResolver,
				RelationValueResolver: relationValueResolver,
				RootFilterResolver:    query.RootFilterResolverFromMap(rootFields),
				RootSortResolver:      query.RootFilterResolverFromMap(sortFields),
				RootValueResolver:     rootValueResolver,
				ForbiddenFilterFields: []string{"tenant_id"},
				Limits:                cfg.QueryLimits,
			})
			if len(cfg.ExcludeIncludes) > 0 {
				q.Includes = query.ExcludeIncludes(q.Includes, cfg.ExcludeIncludes)
			}
			return q, fieldsMode
		},
		ListResponse: cfg.ListResponse,
	})
}

func applyDomainPaginationDefaults[K ~string, Response any](cfg DomainHTTPConfig[K, Response]) DomainHTTPConfig[K, Response] {
	if cfg.ResourceDefinition.Pagination == nil {
		return cfg
	}
	pagination := cfg.ResourceDefinition.Pagination
	if cfg.PaginationMode == "" && pagination.Mode != "" {
		cfg.PaginationMode = query.PaginationMode(pagination.Mode)
	}
	if cfg.CursorColumn == "" && pagination.CursorCol != "" {
		cfg.CursorColumn = pagination.CursorCol
	}
	var zero K
	if cfg.CursorField == zero && pagination.CursorCol != "" {
		cfg.CursorField = K(pagination.CursorCol)
	}
	if !cfg.CursorDesc && pagination.CursorDesc {
		cfg.CursorDesc = true
	}
	return cfg
}
