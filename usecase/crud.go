package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/repository"
)

// CRUDUseCaseConfig wires the generic CRUD use case to domain-specific mapping,
// validation, and repository behavior.
//
// Architecture role:
//   - Keeps HTTP handlers independent from persistence concerns.
//   - Lets each module provide DTO mapping, business validation, lifecycle
//     hooks, and authorization while reusing the base CRUD workflow.
//
// Restrictions:
//   - Mappers must not write HTTP responses.
//   - Validation callbacks must return domain/base errors instead of panicking.
//   - PublicResource must be used only for intentionally unauthenticated
//     resources.
type CRUDUseCaseConfig[T any, ID comparable, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Repo                 repository.BaseRepositoryPort[T, ID, K]
	CreateMapper         func(context.Context, CreateRequest) (*T, error)
	UpdateMapper         func(context.Context, *T, UpdateRequest) error
	PatchMapper          func(context.Context, *T, PatchRequest) error
	ToResponse           func(context.Context, *T) Response
	Validate             func(context.Context, *T) error
	ValidateBusinessRule func(context.Context, *T) error
	PrePatchValidate     func(context.Context, *T, PatchRequest, []K) error
	PatchValidate        func(context.Context, *T, []K) error
	PatchFields          func(context.Context, *T, []K) ([]K, error)
	PrepareCreate        func(*T) error
	PrepareWrite         func(*T) error
	BeforeCreate         func(*T) error
	BeforeUpdate         func(*T) error
	AfterCreate          func(context.Context, *T) error
	AfterUpdate          func(context.Context, *T) error
	AfterPatch           func(context.Context, *T, []K) error
	PublicResource       bool
	Policy               CRUDPolicy[T, ID, K, CreateRequest, UpdateRequest, PatchRequest]
}

// DomainCRUDConfig wires standard string-ID CRUD resources from repository
// ports, DTO mappers, lifecycle hooks, validation hooks, and policy hooks.
//
// Architecture role:
//   - Provides the shared service factory for generated resource modules.
//   - Keeps modules from defining empty FooUseCase wrappers that only forward to
//     the base CRUD workflow.
//
// Extension:
//   - Business workflows may depend on the returned CRUDUseCasePort.
//   - Add module-specific behavior through validation, lifecycle, or policy
//     callbacks before introducing a custom use case.
type DomainCRUDConfig[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Repo          repository.BaseRepositoryPort[T, string, K]
	Create        func(context.Context, CreateRequest) (*T, error)
	Update        func(context.Context, *T, UpdateRequest) error
	Patch         func(context.Context, *T, PatchRequest) error
	Response      func(context.Context, *T) Response
	Validate      func(context.Context, *T) error
	BusinessRule  func(context.Context, *T) error
	PrePatchCheck func(context.Context, *T, PatchRequest, []K) error
	PatchCheck    func(context.Context, *T, []K) error
	PatchFields   func(context.Context, *T, []K) ([]K, error)
	PrepareAdd    func(*T) error
	PrepareWrite  func(*T) error
	BeforeAdd     func(*T) error
	BeforeWrite   func(*T) error
	AfterAdd      func(context.Context, *T) error
	AfterWrite    func(context.Context, *T) error
	AfterPatch    func(context.Context, *T, []K) error
	Policy        CRUDPolicy[T, string, K, CreateRequest, UpdateRequest, PatchRequest]
	Public        bool
}

// MappedDomainCRUDConfig wires standard string-ID CRUD resources from
// repository ports and pure mapper functions, while keeping lifecycle,
// validation, and policy hooks configurable.
//
// Architecture role:
//   - Removes repeated module-local wrapper closures that only adapt
//     CreateToDomain / UpdateToDomain / PatchToDomain / ToResponse functions
//     into the shared CRUD workflow.
//   - Keeps ordinary CRUD assembly in base instead of repeating the same glue
//     in module bootstrap and usecase packages.
type MappedDomainCRUDConfig[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Repo          repository.BaseRepositoryPort[T, string, K]
	CreateMapper  func(CreateRequest) *T
	UpdateMapper  func(*T, UpdateRequest)
	PatchMapper   func(*T, PatchRequest)
	ToResponse    func(*T) Response
	Validate      func(context.Context, *T) error
	BusinessRule  func(context.Context, *T) error
	PrePatchCheck func(context.Context, *T, PatchRequest, []K) error
	PatchCheck    func(context.Context, *T, []K) error
	PatchFields   func(context.Context, *T, []K) ([]K, error)
	PrepareAdd    func(*T) error
	PrepareWrite  func(*T) error
	BeforeAdd     func(*T) error
	BeforeWrite   func(*T) error
	AfterAdd      func(context.Context, *T) error
	AfterWrite    func(context.Context, *T) error
	AfterPatch    func(context.Context, *T, []K) error
	Policy        CRUDPolicy[T, string, K, CreateRequest, UpdateRequest, PatchRequest]
	Public        bool
}

// PublicMappedDomainCRUDConfig narrows mapped CRUD use-case construction to
// the base string-ID audit lifecycle and public access while still allowing
// module-owned hooks where the simple public helper is not enough.
type PublicMappedDomainCRUDConfig[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Repo          repository.BaseRepositoryPort[T, string, K]
	CreateMapper  func(CreateRequest) *T
	UpdateMapper  func(*T, UpdateRequest)
	PatchMapper   func(*T, PatchRequest)
	ToResponse    func(*T) Response
	Validate      func(context.Context, *T) error
	BusinessRule  func(context.Context, *T) error
	PrePatchCheck func(context.Context, *T, PatchRequest, []K) error
	PatchCheck    func(context.Context, *T, []K) error
	PatchFields   func(context.Context, *T, []K) ([]K, error)
	PrepareAdd    func(*T) error
	PrepareWrite  func(*T) error
	BeforeAdd     func(*T) error
	BeforeWrite   func(*T) error
	AfterAdd      func(context.Context, *T) error
	AfterWrite    func(context.Context, *T) error
	AfterPatch    func(context.Context, *T, []K) error
}

// SpecCheckedCRUDResource bundles a spec-backed repository port with the CRUD
// use-case built on top of it.
type SpecCheckedCRUDResource[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	Repo    repository.BaseRepositoryPort[T, string, K]
	UseCase CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response]
}

// CRUDPolicy contains operation-level authorization hooks.
//
// Production resources must provide every hook unless the use case is explicitly
// configured as a public resource. Hooks should return a base error such as
// KindUnauthorized or KindForbidden when access is denied.
//
// SECURITY-CONTRACT:
// Policies check action-level access before repository calls. Field-level
// authorization is intentionally outside base and should be implemented by the
// product module when needed.
type CRUDPolicy[T any, ID comparable, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any] struct {
	CanCreate  func(context.Context, CreateRequest) error
	CanRead    func(context.Context, ID) error
	CanGetOne  func(context.Context, query.Query[K]) error
	CanList    func(context.Context, query.Query[K]) error
	CanCount   func(context.Context, query.Query[K]) error
	CanUpdate  func(context.Context, ID, UpdateRequest) error
	CanPatch   func(context.Context, ID, PatchRequest, []K) error
	CanDelete  func(context.Context, ID) error
	CanArchive func(context.Context, ID) error
	CanRestore func(context.Context, ID) error
}

// AllowAllCRUDPolicy returns an explicit public policy for open resources.
func AllowAllCRUDPolicy[T any, ID comparable, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any]() CRUDPolicy[T, ID, K, CreateRequest, UpdateRequest, PatchRequest] {
	return CRUDPolicy[T, ID, K, CreateRequest, UpdateRequest, PatchRequest]{
		CanCreate:  func(context.Context, CreateRequest) error { return nil },
		CanRead:    func(context.Context, ID) error { return nil },
		CanGetOne:  func(context.Context, query.Query[K]) error { return nil },
		CanList:    func(context.Context, query.Query[K]) error { return nil },
		CanCount:   func(context.Context, query.Query[K]) error { return nil },
		CanUpdate:  func(context.Context, ID, UpdateRequest) error { return nil },
		CanPatch:   func(context.Context, ID, PatchRequest, []K) error { return nil },
		CanDelete:  func(context.Context, ID) error { return nil },
		CanArchive: func(context.Context, ID) error { return nil },
		CanRestore: func(context.Context, ID) error { return nil },
	}
}

// CRUDUseCase implements the shared CRUD workflow for generated resources.
//
// Architecture role:
//   - Executes policy, mapping, validation, repository persistence, and response
//     mapping in one consistent order.
//   - Keeps business modules from duplicating common CRUD control flow.
//
// AI-MAINTENANCE-NOTE:
// Do not move HTTP binding or GORM calls into this type. Handlers own transport
// concerns and repositories own persistence concerns.
type CRUDUseCase[T any, ID comparable, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] struct {
	repo                 repository.BaseRepositoryPort[T, ID, K]
	createMapper         func(context.Context, CreateRequest) (*T, error)
	updateMapper         func(context.Context, *T, UpdateRequest) error
	patchMapper          func(context.Context, *T, PatchRequest) error
	toResponse           func(context.Context, *T) Response
	validate             func(context.Context, *T) error
	validateBusinessRule func(context.Context, *T) error
	prePatchValidate     func(context.Context, *T, PatchRequest, []K) error
	patchValidate        func(context.Context, *T, []K) error
	patchFields          func(context.Context, *T, []K) ([]K, error)
	prepareCreate        func(*T) error
	prepareWrite         func(*T) error
	beforeCreate         func(*T) error
	beforeUpdate         func(*T) error
	afterCreate          func(context.Context, *T) error
	afterUpdate          func(context.Context, *T) error
	afterPatch           func(context.Context, *T, []K) error
	policy               CRUDPolicy[T, ID, K, CreateRequest, UpdateRequest, PatchRequest]
}

// CRUDUseCasePort defines a generic use-case contract for CRUD workflows.
type CRUDUseCasePort[T any, ID comparable, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any] interface {
	Create(ctx context.Context, input CreateRequest) (*Response, error)
	GetByID(ctx context.Context, id ID) (*Response, error)
	GetOne(ctx context.Context, query query.Query[K]) (*Response, error)
	List(ctx context.Context, query query.Query[K]) ([]Response, error)
	Count(ctx context.Context, query query.Query[K]) (int64, error)
	Update(ctx context.Context, id ID, input UpdateRequest) (*Response, error)
	Patch(ctx context.Context, id ID, input PatchRequest, fields []K) (*Response, error)
	Delete(ctx context.Context, id ID) error
}

// ArchiveRestoreUseCasePort exposes optional archive/restore controls for CRUD
// resources backed by soft-delete metadata.
type ArchiveRestoreUseCasePort[ID comparable] interface {
	Archive(ctx context.Context, id ID) error
	Restore(ctx context.Context, id ID) error
}

// IDGenerator defines a generator for canonical UUID strings.
type IDGenerator func() string

// DefaultIDGenerator produces UUIDv7 IDs. Production code must use this
// generator (or uuid.NewV7 directly) rather than UUIDv4/v5 generators.
var DefaultIDGenerator IDGenerator = func() string {
	id, err := uuid.NewV7()
	if err != nil {
		panic(fmt.Sprintf("generate UUIDv7: %v", err))
	}
	return id.String()
}

type actorSubjectContextKey struct{}

// WithSubject stores the audit actor subject in context. CRUD create paths
// stamp CreatedBy/UpdatedBy from this subject; enterprise callers bridge
// their authenticated subject into this context before invoking use cases so
// base does not import the dual-homed auth package.
func WithSubject(ctx context.Context, subject string) context.Context {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return ctx
	}
	return context.WithValue(ctx, actorSubjectContextKey{}, subject)
}

func subjectFromContext(ctx context.Context) string {
	subject, _ := ctx.Value(actorSubjectContextKey{}).(string)
	return strings.TrimSpace(subject)
}

var errCRUDUseCaseNotConfigured = errors.New("base CRUD use case not configured")

// NewCRUDUseCase creates a CRUD use case from domain-specific callbacks.
//
// Failure scenarios:
//   - Missing repository, mapper, response mapper, or required authorization
//     policy hook.
//   - Inconsistent public/private resource configuration.
//
// Returns:
//   - A configured use case that enforces operation policies before repository
//     calls.
//   - A validation error when the workflow contract is incomplete.
func NewCRUDUseCase[T any, ID comparable, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg CRUDUseCaseConfig[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (*CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	if err := validateCRUDUseCaseConfig(cfg); err != nil {
		return nil, err
	}
	policy := cfg.Policy
	if cfg.PublicResource {
		policy = AllowAllCRUDPolicy[T, ID, K, CreateRequest, UpdateRequest, PatchRequest]()
	}
	return &CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		repo:                 cfg.Repo,
		createMapper:         cfg.CreateMapper,
		updateMapper:         cfg.UpdateMapper,
		patchMapper:          cfg.PatchMapper,
		toResponse:           cfg.ToResponse,
		validate:             cfg.Validate,
		validateBusinessRule: cfg.ValidateBusinessRule,
		prePatchValidate:     cfg.PrePatchValidate,
		patchValidate:        cfg.PatchValidate,
		patchFields:          cfg.PatchFields,
		prepareCreate:        cfg.PrepareCreate,
		prepareWrite:         cfg.PrepareWrite,
		beforeCreate:         cfg.BeforeCreate,
		beforeUpdate:         cfg.BeforeUpdate,
		afterCreate:          cfg.AfterCreate,
		afterUpdate:          cfg.AfterUpdate,
		afterPatch:           cfg.AfterPatch,
		policy:               policy,
	}, nil
}

// NewDomainCRUDUseCase creates the standard CRUD use-case port for generated
// string-ID domain resources.
//
// AI-MAINTENANCE-NOTE:
// Keep this as the module-facing factory for normal generated CRUD. Replacing it
// with per-module wrapper structs recreates drift and weakens contract checks.
func NewDomainCRUDUseCase[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	return NewCRUDUseCase(CRUDUseCaseConfig[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo:                 cfg.Repo,
		CreateMapper:         cfg.Create,
		UpdateMapper:         cfg.Update,
		PatchMapper:          cfg.Patch,
		ToResponse:           cfg.Response,
		Validate:             cfg.Validate,
		ValidateBusinessRule: cfg.BusinessRule,
		PrePatchValidate:     cfg.PrePatchCheck,
		PatchValidate:        cfg.PatchCheck,
		PatchFields:          cfg.PatchFields,
		PrepareCreate:        cfg.PrepareAdd,
		PrepareWrite:         cfg.PrepareWrite,
		BeforeCreate:         cfg.BeforeAdd,
		BeforeUpdate:         cfg.BeforeWrite,
		AfterCreate:          cfg.AfterAdd,
		AfterUpdate:          cfg.AfterWrite,
		AfterPatch:           cfg.AfterPatch,
		PublicResource:       cfg.Public,
		Policy:               cfg.Policy,
	})
}

// NewMappedDomainCRUDUseCase creates the standard CRUD use-case port for
// domain resources that already expose pure create/update/patch/response
// mapper functions.
func NewMappedDomainCRUDUseCase[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg MappedDomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	if err := validateMappedDomainCRUDConfig(cfg); err != nil {
		return nil, err
	}
	return NewDomainCRUDUseCase(DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo: cfg.Repo,
		Create: func(_ context.Context, req CreateRequest) (*T, error) {
			return cfg.CreateMapper(req), nil
		},
		Update: func(_ context.Context, entity *T, req UpdateRequest) error {
			cfg.UpdateMapper(entity, req)
			return nil
		},
		Patch: func(_ context.Context, entity *T, req PatchRequest) error {
			cfg.PatchMapper(entity, req)
			return nil
		},
		Response: func(_ context.Context, entity *T) Response {
			return cfg.ToResponse(entity)
		},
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
		Policy:        cfg.Policy,
		Public:        cfg.Public,
	})
}

// NewMappedDomainCRUDUseCaseWithContextResponse creates the standard CRUD
// use-case port for domain resources that use pure create/update/patch mapper
// functions and a context-aware response projector.
func NewMappedDomainCRUDUseCaseWithContextResponse[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg MappedDomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
	toResponse func(context.Context, *T) Response,
) (CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	if err := validateMappedDomainCRUDConfig(cfg); err != nil {
		return nil, err
	}
	if toResponse == nil {
		return nil, fmt.Errorf("response mapper is required")
	}
	return NewDomainCRUDUseCase(DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo: cfg.Repo,
		Create: func(_ context.Context, req CreateRequest) (*T, error) {
			return cfg.CreateMapper(req), nil
		},
		Update: func(_ context.Context, entity *T, req UpdateRequest) error {
			cfg.UpdateMapper(entity, req)
			return nil
		},
		Patch: func(_ context.Context, entity *T, req PatchRequest) error {
			cfg.PatchMapper(entity, req)
			return nil
		},
		Response:      toResponse,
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
		Policy:        cfg.Policy,
		Public:        cfg.Public,
	})
}

// NewStringIDAuditDomainCRUDUseCase creates the standard CRUD use-case port
// for resources that use the base string ID / created_at / updated_at
// lifecycle.
func NewStringIDAuditDomainCRUDUseCase[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	return NewDomainCRUDUseCase(WithStringIDAuditLifecycle(cfg))
}

// NewMappedStringIDAuditDomainCRUDUseCase creates the standard CRUD use-case
// port for resources that use pure mapper functions plus the base string ID /
// created_at / updated_at lifecycle.
func NewMappedStringIDAuditDomainCRUDUseCase[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg MappedDomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	if err := validateMappedDomainCRUDConfig(cfg); err != nil {
		return nil, err
	}
	return NewDomainCRUDUseCase(WithStringIDAuditLifecycle(DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo: cfg.Repo,
		Create: func(_ context.Context, req CreateRequest) (*T, error) {
			return cfg.CreateMapper(req), nil
		},
		Update: func(_ context.Context, entity *T, req UpdateRequest) error {
			cfg.UpdateMapper(entity, req)
			return nil
		},
		Patch: func(_ context.Context, entity *T, req PatchRequest) error {
			cfg.PatchMapper(entity, req)
			return nil
		},
		Response: func(_ context.Context, entity *T) Response {
			return cfg.ToResponse(entity)
		},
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
		Policy:        cfg.Policy,
		Public:        cfg.Public,
	}))
}

// NewPublicMappedStringIDAuditDomainCRUDUseCase creates the standard CRUD
// use-case port for the common bootstrap case where a resource uses pure
// mapper functions, the base string ID / created_at / updated_at lifecycle,
// and no module-specific hooks or policy overrides beyond public access.
//
// Architecture role:
//   - Removes repeated bootstrap-side config literals that only restate
//     Repo/CreateMapper/UpdateMapper/PatchMapper/ToResponse/Public: true.
//   - Keeps ordinary public CRUD assembly in base instead of repeating the
//     same glue across module bootstraps.
func NewPublicMappedStringIDAuditDomainCRUDUseCase[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	repo repository.BaseRepositoryPort[T, string, K],
	createMapper func(CreateRequest) *T,
	updateMapper func(*T, UpdateRequest),
	patchMapper func(*T, PatchRequest),
	toResponse func(*T) Response,
) (CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	return NewMappedStringIDAuditDomainCRUDUseCase(MappedDomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo:         repo,
		CreateMapper: createMapper,
		UpdateMapper: updateMapper,
		PatchMapper:  patchMapper,
		ToResponse:   toResponse,
		Public:       true,
	})
}

// NewValidatedPublicMappedStringIDAuditDomainCRUDUseCase creates the standard
// CRUD use-case port for the common case where a public mapped resource only
// adds entity validation on top of the base string-ID audit lifecycle.
func NewValidatedPublicMappedStringIDAuditDomainCRUDUseCase[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	repo repository.BaseRepositoryPort[T, string, K],
	createMapper func(CreateRequest) *T,
	updateMapper func(*T, UpdateRequest),
	patchMapper func(*T, PatchRequest),
	toResponse func(*T) Response,
	validate func(context.Context, *T) error,
) (CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	return NewMappedStringIDAuditDomainCRUDUseCase(MappedDomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo:         repo,
		CreateMapper: createMapper,
		UpdateMapper: updateMapper,
		PatchMapper:  patchMapper,
		ToResponse:   toResponse,
		Validate:     validate,
		Public:       true,
	})
}

// NewPublicMappedStringIDAuditDomainCRUDUseCaseWithHooks creates the standard
// CRUD use-case port for public resources that still need module-owned
// validation, lifecycle, or policy hooks beyond the narrower public helper
// variants.
func NewPublicMappedStringIDAuditDomainCRUDUseCaseWithHooks[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg PublicMappedDomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) (CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	return NewMappedStringIDAuditDomainCRUDUseCase(MappedDomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo:          cfg.Repo,
		CreateMapper:  cfg.CreateMapper,
		UpdateMapper:  cfg.UpdateMapper,
		PatchMapper:   cfg.PatchMapper,
		ToResponse:    cfg.ToResponse,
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
		Public:        true,
	})
}

// NewMappedStringIDAuditDomainCRUDUseCaseWithContextResponse creates the
// standard CRUD use-case port for resources that use pure mapper functions,
// context-aware response projection, and the base string ID / created_at /
// updated_at lifecycle.
func NewMappedStringIDAuditDomainCRUDUseCaseWithContextResponse[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg MappedDomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
	toResponse func(context.Context, *T) Response,
) (CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	if err := validateMappedDomainCRUDConfig(cfg); err != nil {
		return nil, err
	}
	if toResponse == nil {
		return nil, fmt.Errorf("response mapper is required")
	}
	return NewDomainCRUDUseCase(WithStringIDAuditLifecycle(DomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{
		Repo: cfg.Repo,
		Create: func(_ context.Context, req CreateRequest) (*T, error) {
			return cfg.CreateMapper(req), nil
		},
		Update: func(_ context.Context, entity *T, req UpdateRequest) error {
			cfg.UpdateMapper(entity, req)
			return nil
		},
		Patch: func(_ context.Context, entity *T, req PatchRequest) error {
			cfg.PatchMapper(entity, req)
			return nil
		},
		Response:      toResponse,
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
	}))
}

func validateCRUDUseCaseConfig[T any, ID comparable, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg CRUDUseCaseConfig[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) error {
	if cfg.Repo == nil {
		return fmt.Errorf("repo is required")
	}
	if cfg.CreateMapper == nil {
		return fmt.Errorf("create mapper is required")
	}
	if cfg.UpdateMapper == nil {
		return fmt.Errorf("update mapper is required")
	}
	if cfg.PatchMapper == nil {
		return fmt.Errorf("patch mapper is required")
	}
	if cfg.ToResponse == nil {
		return fmt.Errorf("response mapper is required")
	}
	if cfg.PublicResource {
		return nil
	}
	if err := validateCRUDPolicy(cfg.Policy); err != nil {
		return err
	}
	return nil
}

func validateMappedDomainCRUDConfig[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg MappedDomainCRUDConfig[T, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) error {
	if cfg.Repo == nil {
		return fmt.Errorf("repo is required")
	}
	if cfg.CreateMapper == nil {
		return fmt.Errorf("create mapper is required")
	}
	if cfg.UpdateMapper == nil {
		return fmt.Errorf("update mapper is required")
	}
	if cfg.PatchMapper == nil {
		return fmt.Errorf("patch mapper is required")
	}
	if cfg.ToResponse == nil {
		return fmt.Errorf("response mapper is required")
	}
	return nil
}

func validateCRUDPolicy[T any, ID comparable, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any](
	policy CRUDPolicy[T, ID, K, CreateRequest, UpdateRequest, PatchRequest],
) error {
	if policy.CanCreate == nil {
		return fmt.Errorf("authorization policy can_create is required")
	}
	if policy.CanRead == nil {
		return fmt.Errorf("authorization policy can_read is required")
	}
	if policy.CanGetOne == nil {
		return fmt.Errorf("authorization policy can_get_one is required")
	}
	if policy.CanList == nil {
		return fmt.Errorf("authorization policy can_list is required")
	}
	if policy.CanCount == nil {
		return fmt.Errorf("authorization policy can_count is required")
	}
	if policy.CanUpdate == nil {
		return fmt.Errorf("authorization policy can_update is required")
	}
	if policy.CanPatch == nil {
		return fmt.Errorf("authorization policy can_patch is required")
	}
	if policy.CanDelete == nil {
		return fmt.Errorf("authorization policy can_delete is required")
	}
	return nil
}

func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) ensureReadable() error {
	if s.repo == nil || s.toResponse == nil {
		return errCRUDUseCaseNotConfigured
	}
	return nil
}

func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) ensureCreatable() error {
	if err := s.ensureReadable(); err != nil {
		return err
	}
	if s.createMapper == nil {
		return errCRUDUseCaseNotConfigured
	}
	return nil
}

func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) ensureUpdatable() error {
	if err := s.ensureReadable(); err != nil {
		return err
	}
	if s.updateMapper == nil {
		return errCRUDUseCaseNotConfigured
	}
	return nil
}

func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) ensurePatchable() error {
	if err := s.ensureReadable(); err != nil {
		return err
	}
	if s.patchMapper == nil {
		return errCRUDUseCaseNotConfigured
	}
	return nil
}

func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Create(
	ctx context.Context,
	input CreateRequest,
) (*Response, error) {
	if err := s.ensureCreatable(); err != nil {
		return nil, err
	}
	if s.policy.CanCreate != nil {
		if err := s.policy.CanCreate(ctx, input); err != nil {
			return nil, err
		}
	}
	entity, err := s.createMapper(ctx, input)
	if err != nil {
		return nil, err
	}
	if entity == nil {
		return nil, baseerrors.New(baseerrors.KindInternal, "create mapper returned nil entity", nil)
	}
	assignAuditActors(entity, subjectFromContext(ctx))
	if s.prepareCreate != nil {
		if err := s.prepareCreate(entity); err != nil {
			return nil, err
		}
	}
	if s.validate != nil {
		if err := s.validate(ctx, entity); err != nil {
			return nil, err
		}
	}
	if s.validateBusinessRule != nil {
		if err := s.validateBusinessRule(ctx, entity); err != nil {
			return nil, err
		}
	}
	if s.beforeCreate != nil {
		if err := s.beforeCreate(entity); err != nil {
			return nil, err
		}
	}
	if err := s.repo.Create(ctx, entity); err != nil {
		return nil, err
	}
	if s.afterCreate != nil {
		if err := s.afterCreate(ctx, entity); err != nil {
			return nil, err
		}
	}
	resp := s.toResponse(ctx, entity)
	return &resp, nil
}

func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) GetByID(
	ctx context.Context,
	id ID,
) (*Response, error) {
	if err := s.ensureReadable(); err != nil {
		return nil, err
	}
	if s.policy.CanRead != nil {
		if err := s.policy.CanRead(ctx, id); err != nil {
			return nil, err
		}
	}
	entity, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	resp := s.toResponse(ctx, entity)
	return &resp, nil
}

func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) GetOne(
	ctx context.Context,
	q query.Query[K],
) (*Response, error) {
	if err := s.ensureReadable(); err != nil {
		return nil, err
	}
	if err := invalidUseCaseQueryError(q.ParseError); err != nil {
		return nil, err
	}
	if s.policy.CanGetOne != nil {
		if err := s.policy.CanGetOne(ctx, q); err != nil {
			return nil, err
		}
	}
	entity, err := s.repo.GetOne(ctx, q)
	if err != nil {
		return nil, err
	}
	resp := s.toResponse(ctx, entity)
	return &resp, nil
}

func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) List(
	ctx context.Context,
	q query.Query[K],
) ([]Response, error) {
	if err := s.ensureReadable(); err != nil {
		return nil, err
	}
	if err := invalidUseCaseQueryError(q.ParseError); err != nil {
		return nil, err
	}
	if s.policy.CanList != nil {
		if err := s.policy.CanList(ctx, q); err != nil {
			return nil, err
		}
	}
	entities, err := s.repo.List(ctx, q)
	if err != nil {
		return nil, err
	}
	responses := make([]Response, 0, len(entities))
	for i := range entities {
		entity := entities[i]
		responses = append(responses, s.toResponse(ctx, &entity))
	}
	return responses, nil
}

func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Count(
	ctx context.Context,
	q query.Query[K],
) (int64, error) {
	if err := s.ensureReadable(); err != nil {
		return 0, err
	}
	if err := invalidUseCaseQueryError(q.ParseError); err != nil {
		return 0, err
	}
	if s.policy.CanCount != nil {
		if err := s.policy.CanCount(ctx, q); err != nil {
			return 0, err
		}
	}
	return s.repo.Count(ctx, q)
}

func invalidUseCaseQueryError(err error) error {
	if err == nil {
		return nil
	}
	var limitErr query.LimitError
	if errors.As(err, &limitErr) {
		return baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeQueryLimitExceeded, "query limit exceeded", err)
	}
	return baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeQueryInvalid, "invalid query", err)
}

func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Update(
	ctx context.Context,
	id ID,
	input UpdateRequest,
) (*Response, error) {
	if err := s.ensureUpdatable(); err != nil {
		return nil, err
	}
	if s.policy.CanUpdate != nil {
		if err := s.policy.CanUpdate(ctx, id, input); err != nil {
			return nil, err
		}
	}
	entity, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.updateMapper(ctx, entity, input); err != nil {
		return nil, err
	}
	if s.prepareWrite != nil {
		if err := s.prepareWrite(entity); err != nil {
			return nil, err
		}
	}
	if s.validate != nil {
		if err := s.validate(ctx, entity); err != nil {
			return nil, err
		}
	}
	if s.validateBusinessRule != nil {
		if err := s.validateBusinessRule(ctx, entity); err != nil {
			return nil, err
		}
	}
	if s.beforeUpdate != nil {
		if err := s.beforeUpdate(entity); err != nil {
			return nil, err
		}
	}
	if err := s.repo.Update(ctx, entity); err != nil {
		return nil, err
	}
	if s.afterUpdate != nil {
		if err := s.afterUpdate(ctx, entity); err != nil {
			return nil, err
		}
	}
	resp := s.toResponse(ctx, entity)
	return &resp, nil
}

func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Patch(
	ctx context.Context,
	id ID,
	input PatchRequest,
	fields []K,
) (*Response, error) {
	if err := s.ensurePatchable(); err != nil {
		return nil, err
	}
	if s.policy.CanPatch != nil {
		if err := s.policy.CanPatch(ctx, id, input, fields); err != nil {
			return nil, err
		}
	}
	entity, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if s.prePatchValidate != nil {
		if err := s.prePatchValidate(ctx, entity, input, fields); err != nil {
			return nil, err
		}
	}
	if err := s.patchMapper(ctx, entity, input); err != nil {
		return nil, err
	}
	if s.prepareWrite != nil {
		if err := s.prepareWrite(entity); err != nil {
			return nil, err
		}
	}
	if s.patchValidate != nil {
		if err := s.patchValidate(ctx, entity, fields); err != nil {
			return nil, err
		}
	} else if s.validate != nil {
		if err := s.validate(ctx, entity); err != nil {
			return nil, err
		}
	}
	if s.validateBusinessRule != nil {
		if err := s.validateBusinessRule(ctx, entity); err != nil {
			return nil, err
		}
	}
	if s.beforeUpdate != nil {
		if err := s.beforeUpdate(entity); err != nil {
			return nil, err
		}
	}
	patchFields := fields
	if s.patchFields != nil {
		patchFields, err = s.patchFields(ctx, entity, fields)
		if err != nil {
			return nil, err
		}
	}
	if err := s.repo.Patch(ctx, entity, patchFields); err != nil {
		return nil, err
	}
	if s.afterPatch != nil {
		if err := s.afterPatch(ctx, entity, patchFields); err != nil {
			return nil, err
		}
	}
	resp := s.toResponse(ctx, entity)
	return &resp, nil
}

func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Delete(
	ctx context.Context,
	id ID,
) error {
	if s.repo == nil {
		return errCRUDUseCaseNotConfigured
	}
	if s.policy.CanDelete != nil {
		if err := s.policy.CanDelete(ctx, id); err != nil {
			return err
		}
	}
	return s.repo.Delete(ctx, id)
}

// Archive marks one entity as archived when the underlying repository supports
// soft-delete lifecycle controls.
func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Archive(
	ctx context.Context,
	id ID,
) error {
	if s.policy.CanArchive != nil {
		if err := s.policy.CanArchive(ctx, id); err != nil {
			return err
		}
	} else if s.policy.CanDelete != nil {
		if err := s.policy.CanDelete(ctx, id); err != nil {
			return err
		}
	}
	repo, ok := any(s.repo).(repository.ArchiveRestoreRepositoryPort[ID])
	if !ok {
		return baseerrors.New(baseerrors.KindValidation, "archive is not supported", nil)
	}
	return repo.Archive(ctx, id)
}

// Restore clears the archived/deleted marker when the underlying repository
// supports soft-delete lifecycle controls.
func (s *CRUDUseCase[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response]) Restore(
	ctx context.Context,
	id ID,
) error {
	if s.policy.CanRestore != nil {
		if err := s.policy.CanRestore(ctx, id); err != nil {
			return err
		}
	} else if s.policy.CanUpdate != nil {
		var zero UpdateRequest
		if err := s.policy.CanUpdate(ctx, id, zero); err != nil {
			return err
		}
	}
	repo, ok := any(s.repo).(repository.ArchiveRestoreRepositoryPort[ID])
	if !ok {
		return baseerrors.New(baseerrors.KindValidation, "restore is not supported", nil)
	}
	return repo.Restore(ctx, id)
}
