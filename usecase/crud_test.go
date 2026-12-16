package usecase

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/repository"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDefaultIDGeneratorProducesUUIDv7(t *testing.T) {
	id, err := uuid.Parse(DefaultIDGenerator())
	if err != nil {
		t.Fatalf("parse generated ID: %v", err)
	}
	if id.Version() != 7 {
		t.Fatalf("UUID version = %d, want 7", id.Version())
	}
	if id.Variant() != uuid.RFC4122 {
		t.Fatalf("UUID variant = %v, want RFC 4122", id.Variant())
	}
}

type crudTestEntity struct {
	ID string
}

type crudMappedAuditEntity struct {
	ID        string
	CreatedAt time.Time
	UpdatedAt time.Time
	CreatedBy string
	UpdatedBy string
	Name      string
}

var registerCRUDUseCaseTestDriver sync.Once

type crudMappedAuditRepo struct {
	created    *crudMappedAuditEntity
	archivedID string
	restoredID string
}

func (r *crudMappedAuditRepo) Create(_ context.Context, entity *crudMappedAuditEntity) error {
	copy := *entity
	r.created = &copy
	return nil
}

func (r *crudMappedAuditRepo) GetByID(context.Context, string) (*crudMappedAuditEntity, error) {
	return &crudMappedAuditEntity{}, nil
}

func (r *crudMappedAuditRepo) GetOne(context.Context, query.Query[string]) (*crudMappedAuditEntity, error) {
	return &crudMappedAuditEntity{}, nil
}

func (r *crudMappedAuditRepo) List(context.Context, query.Query[string]) ([]crudMappedAuditEntity, error) {
	return nil, nil
}

func (r *crudMappedAuditRepo) Count(context.Context, query.Query[string]) (int64, error) {
	return 0, nil
}

func (r *crudMappedAuditRepo) Update(context.Context, *crudMappedAuditEntity) error {
	return nil
}

func (r *crudMappedAuditRepo) Patch(context.Context, *crudMappedAuditEntity, []string) error {
	return nil
}

func (r *crudMappedAuditRepo) Delete(context.Context, string) error {
	return nil
}

func (r *crudMappedAuditRepo) Archive(_ context.Context, id string) error {
	r.archivedID = id
	return nil
}

func (r *crudMappedAuditRepo) Restore(_ context.Context, id string) error {
	r.restoredID = id
	return nil
}

type crudTestRepo struct {
	createCalls   int
	updateCalls   int
	getByIDCalls  int
	patchCalls    int
	getOneCalls   int
	listCalls     int
	countCalls    int
	deleteCalls   int
	archiveCalls  int
	restoreCalls  int
	getByIDEntity *crudTestEntity
	onCreate      func(*crudTestEntity)
	onUpdate      func(*crudTestEntity)
	onPatch       func(*crudTestEntity, []string)
	patchFields   []string
}

func (r *crudTestRepo) Create(_ context.Context, entity *crudTestEntity) error {
	r.createCalls++
	if r.onCreate != nil {
		r.onCreate(entity)
	}
	return nil
}
func (r *crudTestRepo) GetByID(context.Context, string) (*crudTestEntity, error) {
	r.getByIDCalls++
	if r.getByIDEntity != nil {
		entity := *r.getByIDEntity
		return &entity, nil
	}
	return &crudTestEntity{}, nil
}
func (r *crudTestRepo) GetOne(context.Context, query.Query[string]) (*crudTestEntity, error) {
	r.getOneCalls++
	return &crudTestEntity{}, nil
}
func (r *crudTestRepo) List(context.Context, query.Query[string]) ([]crudTestEntity, error) {
	r.listCalls++
	return nil, nil
}
func (r *crudTestRepo) Count(context.Context, query.Query[string]) (int64, error) {
	r.countCalls++
	return 0, nil
}
func (r *crudTestRepo) Update(_ context.Context, entity *crudTestEntity) error {
	r.updateCalls++
	if r.onUpdate != nil {
		r.onUpdate(entity)
	}
	return nil
}
func (r *crudTestRepo) Patch(_ context.Context, entity *crudTestEntity, fields []string) error {
	r.patchCalls++
	r.patchFields = append([]string(nil), fields...)
	if r.onPatch != nil {
		r.onPatch(entity, fields)
	}
	return nil
}
func (r *crudTestRepo) Delete(context.Context, string) error {
	r.deleteCalls++
	return nil
}

func (r *crudTestRepo) Archive(context.Context, string) error {
	r.archiveCalls++
	return nil
}

func (r *crudTestRepo) Restore(context.Context, string) error {
	r.restoreCalls++
	return nil
}

func TestNewCRUDUseCaseReturnsErrorOnInvalidConfig(t *testing.T) {
	assertCRUDError(t, "repo is required", func() error {
		_, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}](
			CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}]{},
		)
		return err
	})

	assertCRUDError(t, "create mapper is required", func() error {
		_, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}](
			CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}]{
				Repo: &crudTestRepo{},
			},
		)
		return err
	})

	assertCRUDError(t, "authorization policy can_create is required", func() error {
		_, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}](
			CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}]{
				Repo:         &crudTestRepo{},
				CreateMapper: func(context.Context, struct{}) (*crudTestEntity, error) { return &crudTestEntity{}, nil },
				UpdateMapper: func(context.Context, *crudTestEntity, struct{}) error { return nil },
				PatchMapper:  func(context.Context, *crudTestEntity, struct{}) error { return nil },
				ToResponse:   func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			},
		)
		return err
	})
}

func TestNewCRUDUseCaseAcceptsCompleteConfig(t *testing.T) {
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}](
		CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}]{
			Repo:           &crudTestRepo{},
			CreateMapper:   func(context.Context, struct{}) (*crudTestEntity, error) { return &crudTestEntity{}, nil },
			UpdateMapper:   func(context.Context, *crudTestEntity, struct{}) error { return nil },
			PatchMapper:    func(context.Context, *crudTestEntity, struct{}) error { return nil },
			ToResponse:     func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			PublicResource: true,
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}
	if uc == nil {
		t.Fatal("expected use case")
	}
}

func TestNewMappedDomainCRUDUseCaseUsesMapperFunctions(t *testing.T) {
	repo := &crudTestRepo{}
	uc, err := NewMappedDomainCRUDUseCase(MappedDomainCRUDConfig[crudTestEntity, string, string, string, string, string]{
		Repo:         repo,
		CreateMapper: func(input string) *crudTestEntity { return &crudTestEntity{ID: input} },
		UpdateMapper: func(entity *crudTestEntity, input string) { entity.ID = input },
		PatchMapper:  func(entity *crudTestEntity, input string) { entity.ID = input + "-patched" },
		ToResponse:   func(entity *crudTestEntity) string { return entity.ID },
		Public:       true,
	})
	if err != nil {
		t.Fatalf("new mapped use case: %v", err)
	}

	resp, err := uc.Create(context.Background(), "created")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if repo.createCalls != 1 {
		t.Fatalf("create calls = %d, want 1", repo.createCalls)
	}
	if resp == nil || *resp != "created" {
		t.Fatalf("response = %#v, want created", resp)
	}
}

func TestNewMappedStringIDAuditDomainCRUDUseCaseAppliesLifecycle(t *testing.T) {
	repo := &crudMappedAuditRepo{}
	uc, err := NewMappedStringIDAuditDomainCRUDUseCase(MappedDomainCRUDConfig[crudMappedAuditEntity, string, string, string, string, string]{
		Repo:         repo,
		CreateMapper: func(input string) *crudMappedAuditEntity { return &crudMappedAuditEntity{Name: input} },
		UpdateMapper: func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		PatchMapper:  func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		ToResponse:   func(entity *crudMappedAuditEntity) string { return entity.Name },
		Public:       true,
	})
	if err != nil {
		t.Fatalf("new mapped string-id audit use case: %v", err)
	}

	resp, err := uc.Create(context.Background(), "alpha")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if resp == nil || *resp != "alpha" {
		t.Fatalf("response = %#v, want alpha", resp)
	}
	if repo.created == nil {
		t.Fatal("expected created entity")
	}
	if repo.created.ID == "" {
		t.Fatal("expected generated ID")
	}
	if repo.created.CreatedAt.IsZero() || repo.created.UpdatedAt.IsZero() {
		t.Fatalf("expected audit timestamps, got created_at=%v updated_at=%v", repo.created.CreatedAt, repo.created.UpdatedAt)
	}
}

func TestNewPublicMappedStringIDAuditDomainCRUDUseCaseAppliesLifecycle(t *testing.T) {
	repo := &crudMappedAuditRepo{}
	uc, err := NewPublicMappedStringIDAuditDomainCRUDUseCase(
		repo,
		func(input string) *crudMappedAuditEntity { return &crudMappedAuditEntity{Name: input} },
		func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		func(entity *crudMappedAuditEntity) string { return entity.Name },
	)
	if err != nil {
		t.Fatalf("new public mapped string-id audit use case: %v", err)
	}

	resp, err := uc.Create(context.Background(), "alpha")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if resp == nil || *resp != "alpha" {
		t.Fatalf("response = %#v, want alpha", resp)
	}
	if repo.created == nil {
		t.Fatal("expected created entity")
	}
	if repo.created.ID == "" {
		t.Fatal("expected generated ID")
	}
	if repo.created.CreatedAt.IsZero() || repo.created.UpdatedAt.IsZero() {
		t.Fatalf("expected audit timestamps, got created_at=%v updated_at=%v", repo.created.CreatedAt, repo.created.UpdatedAt)
	}
}

func TestNewPublicMappedStringIDAuditDomainCRUDUseCaseFromSpecCheckedAppliesLifecycle(t *testing.T) {
	db := openCRUDUseCaseDryRunDB(t)
	repo, err := repository.NewRepositoryPortFromSpecChecked(
		db,
		repository.Spec[crudMappedAuditEntity, string, string]{
			Model:    &crudMappedAuditEntity{},
			Table:    "crud_mapped_audit_entities",
			IDColumn: "id",
			Fields:   query.FieldResolverFunc[string](func(f string) string { return f }),
			DefaultSort: []query.Sort[string]{
				{Field: "id"},
			},
		},
	)
	if err != nil {
		t.Fatalf("new repository from spec: %v", err)
	}
	uc, err := NewPublicMappedStringIDAuditDomainCRUDUseCase(
		repo,
		func(input string) *crudMappedAuditEntity { return &crudMappedAuditEntity{Name: input} },
		func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		func(entity *crudMappedAuditEntity) crudMappedAuditEntity { return *entity },
	)
	if err != nil {
		t.Fatalf("new public mapped string-id audit use case from spec: %v", err)
	}

	resp, err := uc.Create(context.Background(), "alpha")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if resp == nil || resp.Name != "alpha" {
		t.Fatalf("response = %#v, want alpha", resp)
	}
	if resp.ID == "" {
		t.Fatal("expected generated ID")
	}
	if resp.CreatedAt.IsZero() || resp.UpdatedAt.IsZero() {
		t.Fatalf("expected audit timestamps, got created_at=%v updated_at=%v", resp.CreatedAt, resp.UpdatedAt)
	}
}

func TestNewValidatedPublicMappedStringIDAuditDomainCRUDUseCaseRunsValidate(t *testing.T) {
	repo := &crudMappedAuditRepo{}
	validated := false
	uc, err := NewValidatedPublicMappedStringIDAuditDomainCRUDUseCase(
		repo,
		func(input string) *crudMappedAuditEntity { return &crudMappedAuditEntity{Name: input} },
		func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		func(entity *crudMappedAuditEntity) string { return entity.Name },
		func(_ context.Context, entity *crudMappedAuditEntity) error {
			validated = true
			entity.Name = strings.TrimSpace(entity.Name)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("new validated public mapped string-id audit use case: %v", err)
	}

	resp, err := uc.Create(context.Background(), " alpha ")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !validated {
		t.Fatal("expected validate hook to run")
	}
	if resp == nil || *resp != "alpha" {
		t.Fatalf("response = %#v, want alpha", resp)
	}
}

func TestNewPublicMappedStringIDAuditDomainCRUDUseCaseWithHooksRunsLifecycleAndPolicy(t *testing.T) {
	repo := &crudMappedAuditRepo{}
	beforeAdd := false
	uc, err := NewPublicMappedStringIDAuditDomainCRUDUseCaseWithHooks(PublicMappedDomainCRUDConfig[
		crudMappedAuditEntity,
		string,
		string,
		string,
		string,
		string,
	]{
		Repo:         repo,
		CreateMapper: func(input string) *crudMappedAuditEntity { return &crudMappedAuditEntity{Name: input} },
		UpdateMapper: func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		PatchMapper:  func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		ToResponse:   func(entity *crudMappedAuditEntity) string { return entity.Name },
		BeforeAdd: func(entity *crudMappedAuditEntity) error {
			beforeAdd = true
			if entity.Name == "" {
				entity.Name = "default"
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("new public mapped string-id audit use case with hooks: %v", err)
	}

	resp, err := uc.Create(context.Background(), "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !beforeAdd {
		t.Fatal("expected before-add hook to run")
	}
	if resp == nil || *resp != "default" {
		t.Fatalf("response = %#v, want default", resp)
	}
}

func TestNewMappedStringIDAuditDomainCRUDUseCaseWithContextResponseUsesProjection(t *testing.T) {
	repo := &crudMappedAuditRepo{}
	uc, err := NewMappedStringIDAuditDomainCRUDUseCaseWithContextResponse(MappedDomainCRUDConfig[crudMappedAuditEntity, string, string, string, string, string]{
		Repo:         repo,
		CreateMapper: func(input string) *crudMappedAuditEntity { return &crudMappedAuditEntity{Name: input} },
		UpdateMapper: func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		PatchMapper:  func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		ToResponse:   func(entity *crudMappedAuditEntity) string { return entity.Name },
		Public:       true,
	}, func(ctx context.Context, entity *crudMappedAuditEntity) string {
		prefix, _ := ctx.Value("prefix").(string)
		return prefix + entity.Name
	})
	if err != nil {
		t.Fatalf("new mapped string-id audit use case with context response: %v", err)
	}

	resp, err := uc.Create(context.WithValue(context.Background(), "prefix", "ctx:"), "alpha")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if resp == nil || *resp != "ctx:alpha" {
		t.Fatalf("response = %#v, want ctx:alpha", resp)
	}
}

func TestCreateReturnsInternalErrorWhenMapperReturnsNilEntity(t *testing.T) {
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}](
		CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}]{
			Repo:           &crudTestRepo{},
			CreateMapper:   func(context.Context, struct{}) (*crudTestEntity, error) { return nil, nil },
			UpdateMapper:   func(context.Context, *crudTestEntity, struct{}) error { return nil },
			PatchMapper:    func(context.Context, *crudTestEntity, struct{}) error { return nil },
			ToResponse:     func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			PublicResource: true,
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}

	_, err = uc.Create(context.Background(), struct{}{})
	if err == nil {
		t.Fatal("expected mapper error")
	}
	var appErr *baseerrors.AppError
	if !errors.As(err, &appErr) || appErr.Kind != baseerrors.KindInternal {
		t.Fatalf("expected internal app error, got %#v", err)
	}
}

func TestCRUDPolicyDeniesCreateBeforeRepositoryCall(t *testing.T) {
	repo := &crudTestRepo{}
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}](
		CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}]{
			Repo:         repo,
			CreateMapper: func(context.Context, struct{}) (*crudTestEntity, error) { return &crudTestEntity{}, nil },
			UpdateMapper: func(context.Context, *crudTestEntity, struct{}) error { return nil },
			PatchMapper:  func(context.Context, *crudTestEntity, struct{}) error { return nil },
			ToResponse:   func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			Policy:       denyCreatePolicy(),
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}

	_, err = uc.Create(context.Background(), struct{}{})
	assertAppErrorCode(t, err, baseerrors.CodeAuthForbidden)
	if repo.createCalls != 0 {
		t.Fatalf("expected create policy to stop repository call, got %d calls", repo.createCalls)
	}
}

func TestCRUDPolicyDeniesListBeforeRepositoryCall(t *testing.T) {
	repo := &crudTestRepo{}
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}](
		CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}]{
			Repo:         repo,
			CreateMapper: func(context.Context, struct{}) (*crudTestEntity, error) { return &crudTestEntity{}, nil },
			UpdateMapper: func(context.Context, *crudTestEntity, struct{}) error { return nil },
			PatchMapper:  func(context.Context, *crudTestEntity, struct{}) error { return nil },
			ToResponse:   func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			Policy:       denyListPolicy(),
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}

	_, err = uc.List(context.Background(), query.Query[string]{})
	assertAppErrorCode(t, err, baseerrors.CodeAuthForbidden)
	if repo.listCalls != 0 {
		t.Fatalf("expected list policy to stop repository call, got %d calls", repo.listCalls)
	}
}

func TestCRUDPolicyDeniesDeleteBeforeRepositoryCall(t *testing.T) {
	repo := &crudTestRepo{}
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}](
		CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}]{
			Repo:         repo,
			CreateMapper: func(context.Context, struct{}) (*crudTestEntity, error) { return &crudTestEntity{}, nil },
			UpdateMapper: func(context.Context, *crudTestEntity, struct{}) error { return nil },
			PatchMapper:  func(context.Context, *crudTestEntity, struct{}) error { return nil },
			ToResponse:   func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			Policy:       denyDeletePolicy(),
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}

	err = uc.Delete(context.Background(), "id-1")
	assertAppErrorCode(t, err, baseerrors.CodeAuthForbidden)
	if repo.deleteCalls != 0 {
		t.Fatalf("expected delete policy to stop repository call, got %d calls", repo.deleteCalls)
	}
}

func TestCRUDArchiveAndRestoreUseOptionalRepositoryLifecycle(t *testing.T) {
	repo := &crudTestRepo{}
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}](
		CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}]{
			Repo:           repo,
			CreateMapper:   func(context.Context, struct{}) (*crudTestEntity, error) { return &crudTestEntity{}, nil },
			UpdateMapper:   func(context.Context, *crudTestEntity, struct{}) error { return nil },
			PatchMapper:    func(context.Context, *crudTestEntity, struct{}) error { return nil },
			ToResponse:     func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			PublicResource: true,
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}

	if err := uc.Archive(context.Background(), "id-1"); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if err := uc.Restore(context.Background(), "id-1"); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if repo.archiveCalls != 1 || repo.restoreCalls != 1 {
		t.Fatalf("archive=%d restore=%d, want 1/1", repo.archiveCalls, repo.restoreCalls)
	}
}

func TestCRUDPolicyDeniesArchiveBeforeRepositoryCall(t *testing.T) {
	repo := &crudTestRepo{}
	policy := AllowAllCRUDPolicy[crudTestEntity, string, string, struct{}, struct{}, struct{}]()
	policy.CanArchive = func(context.Context, string) error {
		return baseerrors.NewWithCode(baseerrors.KindForbidden, baseerrors.CodeAuthForbidden, "forbidden", nil)
	}
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}](
		CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}]{
			Repo:         repo,
			CreateMapper: func(context.Context, struct{}) (*crudTestEntity, error) { return &crudTestEntity{}, nil },
			UpdateMapper: func(context.Context, *crudTestEntity, struct{}) error { return nil },
			PatchMapper:  func(context.Context, *crudTestEntity, struct{}) error { return nil },
			ToResponse:   func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			Policy:       policy,
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}

	err = uc.Archive(context.Background(), "id-1")
	assertAppErrorCode(t, err, baseerrors.CodeAuthForbidden)
	if repo.archiveCalls != 0 {
		t.Fatalf("expected archive policy to stop repository call, got %d calls", repo.archiveCalls)
	}
}

func TestPrePatchValidateRunsBeforePatchMapper(t *testing.T) {
	repo := &crudTestRepo{getByIDEntity: &crudTestEntity{ID: "existing"}}
	var mapperCalls int
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, string, string, string, struct{}](
		CRUDUseCaseConfig[crudTestEntity, string, string, string, string, string, struct{}]{
			Repo:         repo,
			CreateMapper: func(context.Context, string) (*crudTestEntity, error) { return &crudTestEntity{}, nil },
			UpdateMapper: func(context.Context, *crudTestEntity, string) error { return nil },
			PatchMapper: func(_ context.Context, entity *crudTestEntity, _ string) error {
				mapperCalls++
				entity.ID = "patched"
				return nil
			},
			ToResponse: func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			PrePatchValidate: func(_ context.Context, entity *crudTestEntity, input string, fields []string) error {
				if entity.ID != "existing" {
					t.Fatalf("pre-patch saw entity ID %q, want existing", entity.ID)
				}
				if input != "archive" || len(fields) != 1 || fields[0] != "status" {
					t.Fatalf("pre-patch input=%q fields=%v, want archive/status", input, fields)
				}
				return baseerrors.NewWithCode(baseerrors.KindConflict, "blocked", "blocked", nil)
			},
			PublicResource: true,
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}

	_, err = uc.Patch(context.Background(), "entity-1", "archive", []string{"status"})
	assertAppErrorCode(t, err, "blocked")
	if repo.getByIDCalls != 1 {
		t.Fatalf("get by id calls = %d, want 1", repo.getByIDCalls)
	}
	if mapperCalls != 0 {
		t.Fatalf("patch mapper calls = %d, want 0", mapperCalls)
	}
	if repo.patchCalls != 0 {
		t.Fatalf("repo patch calls = %d, want 0", repo.patchCalls)
	}
}

func TestReadQueryParseErrorStopsBeforePolicyAndRepository(t *testing.T) {
	repo := &crudTestRepo{}
	policy := AllowAllCRUDPolicy[crudTestEntity, string, string, struct{}, struct{}, struct{}]()
	var getOnePolicyCalls int
	var listPolicyCalls int
	var countPolicyCalls int
	policy.CanGetOne = func(context.Context, query.Query[string]) error {
		getOnePolicyCalls++
		return nil
	}
	policy.CanList = func(context.Context, query.Query[string]) error {
		listPolicyCalls++
		return nil
	}
	policy.CanCount = func(context.Context, query.Query[string]) error {
		countPolicyCalls++
		return nil
	}
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}](
		CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}]{
			Repo:         repo,
			CreateMapper: func(context.Context, struct{}) (*crudTestEntity, error) { return &crudTestEntity{}, nil },
			UpdateMapper: func(context.Context, *crudTestEntity, struct{}) error { return nil },
			PatchMapper:  func(context.Context, *crudTestEntity, struct{}) error { return nil },
			ToResponse:   func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			Policy:       policy,
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}

	badQuery := query.Query[string]{ParseError: errors.New("bad query")}
	_, err = uc.GetOne(context.Background(), badQuery)
	assertAppErrorCode(t, err, baseerrors.CodeQueryInvalid)
	_, err = uc.List(context.Background(), badQuery)
	assertAppErrorCode(t, err, baseerrors.CodeQueryInvalid)
	_, err = uc.Count(context.Background(), badQuery)
	assertAppErrorCode(t, err, baseerrors.CodeQueryInvalid)

	if getOnePolicyCalls != 0 || listPolicyCalls != 0 || countPolicyCalls != 0 {
		t.Fatalf("expected parse errors to stop before policy, got get_one=%d list=%d count=%d", getOnePolicyCalls, listPolicyCalls, countPolicyCalls)
	}
	if repo.getOneCalls != 0 || repo.listCalls != 0 || repo.countCalls != 0 {
		t.Fatalf("expected parse errors to stop before repository, got get_one=%d list=%d count=%d", repo.getOneCalls, repo.listCalls, repo.countCalls)
	}
}

func TestReadQueryLimitErrorUsesLimitExceededCode(t *testing.T) {
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}](
		CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, struct{}, struct{}, struct{}]{
			Repo:           &crudTestRepo{},
			CreateMapper:   func(context.Context, struct{}) (*crudTestEntity, error) { return &crudTestEntity{}, nil },
			UpdateMapper:   func(context.Context, *crudTestEntity, struct{}) error { return nil },
			PatchMapper:    func(context.Context, *crudTestEntity, struct{}) error { return nil },
			ToResponse:     func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			PublicResource: true,
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}

	_, err = uc.List(context.Background(), query.Query[string]{
		ParseError: query.LimitError{Message: "limit must be <= 100"},
	})
	assertAppErrorCode(t, err, baseerrors.CodeQueryLimitExceeded)
}

func TestCreateRunsBusinessRuleAndAfterCreateInOrder(t *testing.T) {
	var order []string
	repo := &crudTestRepo{
		onCreate: func(entity *crudTestEntity) {
			order = append(order, "repo_create:"+entity.ID)
		},
	}
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, string, struct{}, struct{}, string](
		CRUDUseCaseConfig[crudTestEntity, string, string, string, struct{}, struct{}, string]{
			Repo: repo,
			CreateMapper: func(context.Context, string) (*crudTestEntity, error) {
				order = append(order, "map")
				return &crudTestEntity{ID: "created"}, nil
			},
			UpdateMapper: func(context.Context, *crudTestEntity, struct{}) error { return nil },
			PatchMapper:  func(context.Context, *crudTestEntity, struct{}) error { return nil },
			ToResponse: func(_ context.Context, entity *crudTestEntity) string {
				order = append(order, "response:"+entity.ID)
				return entity.ID
			},
			Validate: func(_ context.Context, entity *crudTestEntity) error {
				order = append(order, "validate:"+entity.ID)
				return nil
			},
			ValidateBusinessRule: func(_ context.Context, entity *crudTestEntity) error {
				order = append(order, "business:"+entity.ID)
				return nil
			},
			BeforeCreate: func(entity *crudTestEntity) error {
				order = append(order, "before:"+entity.ID)
				return nil
			},
			AfterCreate: func(_ context.Context, entity *crudTestEntity) error {
				order = append(order, "after:"+entity.ID)
				return nil
			},
			PublicResource: true,
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}

	resp, err := uc.Create(context.Background(), "input")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if resp == nil || *resp != "created" {
		t.Fatalf("response = %#v, want created", resp)
	}
	assertOrder(t, order, []string{
		"map",
		"validate:created",
		"business:created",
		"before:created",
		"repo_create:created",
		"after:created",
		"response:created",
	})
}

func TestUpdateAndPatchRunAfterHooksAfterRepositoryWrite(t *testing.T) {
	var order []string
	repo := &crudTestRepo{
		getByIDEntity: &crudTestEntity{ID: "existing"},
		onUpdate: func(entity *crudTestEntity) {
			order = append(order, "repo_update:"+entity.ID)
		},
		onPatch: func(entity *crudTestEntity, fields []string) {
			order = append(order, "repo_patch:"+entity.ID+":"+strings.Join(fields, ","))
		},
	}
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, string, string, struct{}](
		CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, string, string, struct{}]{
			Repo:         repo,
			CreateMapper: func(context.Context, struct{}) (*crudTestEntity, error) { return &crudTestEntity{}, nil },
			UpdateMapper: func(_ context.Context, entity *crudTestEntity, input string) error {
				entity.ID = input
				order = append(order, "map_update:"+entity.ID)
				return nil
			},
			PatchMapper: func(_ context.Context, entity *crudTestEntity, input string) error {
				entity.ID = input
				order = append(order, "map_patch:"+entity.ID)
				return nil
			},
			ToResponse: func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			ValidateBusinessRule: func(_ context.Context, entity *crudTestEntity) error {
				order = append(order, "business:"+entity.ID)
				return nil
			},
			AfterUpdate: func(_ context.Context, entity *crudTestEntity) error {
				order = append(order, "after_update:"+entity.ID)
				return nil
			},
			AfterPatch: func(_ context.Context, entity *crudTestEntity, fields []string) error {
				order = append(order, "after_patch:"+entity.ID+":"+strings.Join(fields, ","))
				return nil
			},
			PublicResource: true,
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}

	if _, err := uc.Update(context.Background(), "id-1", "updated"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err := uc.Patch(context.Background(), "id-1", "patched", []string{"status"}); err != nil {
		t.Fatalf("patch: %v", err)
	}
	assertOrder(t, order, []string{
		"map_update:updated",
		"business:updated",
		"repo_update:updated",
		"after_update:updated",
		"map_patch:patched",
		"business:patched",
		"repo_patch:patched:status",
		"after_patch:patched:status",
	})
}

func TestPatchCanExtendPersistedPatchFields(t *testing.T) {
	repo := &crudTestRepo{
		getByIDEntity: &crudTestEntity{ID: "existing"},
	}
	uc, err := NewCRUDUseCase[crudTestEntity, string, string, struct{}, string, string, struct{}](
		CRUDUseCaseConfig[crudTestEntity, string, string, struct{}, string, string, struct{}]{
			Repo:         repo,
			CreateMapper: func(context.Context, struct{}) (*crudTestEntity, error) { return &crudTestEntity{}, nil },
			UpdateMapper: func(_ context.Context, entity *crudTestEntity, input string) error { entity.ID = input; return nil },
			PatchMapper:  func(_ context.Context, entity *crudTestEntity, input string) error { entity.ID = input; return nil },
			ToResponse:   func(context.Context, *crudTestEntity) struct{} { return struct{}{} },
			PatchFields: func(_ context.Context, _ *crudTestEntity, fields []string) ([]string, error) {
				return append(append([]string{}, fields...), "updated_at"), nil
			},
			PublicResource: true,
		},
	)
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}

	if _, err := uc.Patch(context.Background(), "id-1", "patched", []string{"status"}); err != nil {
		t.Fatalf("patch: %v", err)
	}
	if got, want := repo.patchFields, []string{"status", "updated_at"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("patch fields = %#v, want %#v", got, want)
	}
}

func denyCreatePolicy() CRUDPolicy[crudTestEntity, string, string, struct{}, struct{}, struct{}] {
	policy := AllowAllCRUDPolicy[crudTestEntity, string, string, struct{}, struct{}, struct{}]()
	policy.CanCreate = func(context.Context, struct{}) error {
		return baseerrors.NewWithCode(baseerrors.KindForbidden, baseerrors.CodeAuthForbidden, "forbidden", nil)
	}
	return policy
}

func denyListPolicy() CRUDPolicy[crudTestEntity, string, string, struct{}, struct{}, struct{}] {
	policy := AllowAllCRUDPolicy[crudTestEntity, string, string, struct{}, struct{}, struct{}]()
	policy.CanList = func(context.Context, query.Query[string]) error {
		return baseerrors.NewWithCode(baseerrors.KindForbidden, baseerrors.CodeAuthForbidden, "forbidden", nil)
	}
	return policy
}

func denyDeletePolicy() CRUDPolicy[crudTestEntity, string, string, struct{}, struct{}, struct{}] {
	policy := AllowAllCRUDPolicy[crudTestEntity, string, string, struct{}, struct{}, struct{}]()
	policy.CanDelete = func(context.Context, string) error {
		return baseerrors.NewWithCode(baseerrors.KindForbidden, baseerrors.CodeAuthForbidden, "forbidden", nil)
	}
	return policy
}

func assertAppErrorCode(t *testing.T, err error, code string) {
	t.Helper()
	var appErr *baseerrors.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected app error, got %T: %v", err, err)
	}
	if appErr.Code != code {
		t.Fatalf("expected app error code %q, got %#v", code, appErr)
	}
}

func openCRUDUseCaseDryRunDB(t *testing.T) *gorm.DB {
	t.Helper()
	registerCRUDUseCaseTestDriver.Do(func() {
		sql.Register("crud_usecase_test", crudUseCaseTestDriver{})
	})
	sqlDB, err := sql.Open("crud_usecase_test", "")
	if err != nil {
		t.Fatalf("open fake sql db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		DryRun:               true,
		DisableAutomaticPing: true,
	})
	if err != nil {
		t.Fatalf("open dry-run db: %v", err)
	}
	return db
}

type crudUseCaseTestDriver struct{}

func (crudUseCaseTestDriver) Open(string) (driver.Conn, error) {
	return crudUseCaseTestConn{}, nil
}

type crudUseCaseTestConn struct{}

func (crudUseCaseTestConn) Prepare(string) (driver.Stmt, error) { return crudUseCaseTestStmt{}, nil }
func (crudUseCaseTestConn) Close() error                        { return nil }
func (crudUseCaseTestConn) Begin() (driver.Tx, error)           { return crudUseCaseTestTx{}, nil }

type crudUseCaseTestStmt struct{}

func (crudUseCaseTestStmt) Close() error { return nil }
func (crudUseCaseTestStmt) NumInput() int {
	return -1
}
func (crudUseCaseTestStmt) Exec([]driver.Value) (driver.Result, error) {
	return crudUseCaseTestResult{}, nil
}
func (crudUseCaseTestStmt) Query([]driver.Value) (driver.Rows, error) {
	return crudUseCaseTestRows{}, nil
}

type crudUseCaseTestTx struct{}

func (crudUseCaseTestTx) Commit() error   { return nil }
func (crudUseCaseTestTx) Rollback() error { return nil }

type crudUseCaseTestResult struct{}

func (crudUseCaseTestResult) LastInsertId() (int64, error) { return 0, nil }
func (crudUseCaseTestResult) RowsAffected() (int64, error) { return 1, nil }

type crudUseCaseTestRows struct{}

func (crudUseCaseTestRows) Columns() []string         { return []string{} }
func (crudUseCaseTestRows) Close() error              { return nil }
func (crudUseCaseTestRows) Next([]driver.Value) error { return driver.ErrBadConn }

func assertCRUDError(t *testing.T, want string, fn func() error) {
	t.Helper()
	err := fn()
	if err == nil {
		t.Fatalf("expected error containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("expected error containing %q, got %v", want, err)
	}
}

func assertOrder(t *testing.T, got []string, want []string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("order = %#v, want %#v", got, want)
	}
}

func actorContext(subject string) context.Context {
	return WithSubject(context.Background(), subject)
}

func TestCRUDUseCaseCreateStampsAuditActors(t *testing.T) {
	repo := &crudMappedAuditRepo{}
	uc, err := NewMappedStringIDAuditDomainCRUDUseCase(MappedDomainCRUDConfig[crudMappedAuditEntity, string, string, string, string, string]{
		Repo:         repo,
		CreateMapper: func(input string) *crudMappedAuditEntity { return &crudMappedAuditEntity{Name: input} },
		UpdateMapper: func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		PatchMapper:  func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		ToResponse:   func(entity *crudMappedAuditEntity) string { return entity.Name },
		Public:       true,
	})
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}
	if _, err := uc.Create(actorContext("actor-1"), "alpha"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if repo.created == nil {
		t.Fatal("expected created entity")
	}
	if repo.created.CreatedBy != "actor-1" || repo.created.UpdatedBy != "actor-1" {
		t.Fatalf("audit actors = %q/%q, want actor-1/actor-1", repo.created.CreatedBy, repo.created.UpdatedBy)
	}
}

func TestCRUDUseCaseCreateLeavesActorsUntouchedWithoutSubject(t *testing.T) {
	repo := &crudMappedAuditRepo{}
	uc, err := NewMappedStringIDAuditDomainCRUDUseCase(MappedDomainCRUDConfig[crudMappedAuditEntity, string, string, string, string, string]{
		Repo:         repo,
		CreateMapper: func(input string) *crudMappedAuditEntity { return &crudMappedAuditEntity{Name: input} },
		UpdateMapper: func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		PatchMapper:  func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		ToResponse:   func(entity *crudMappedAuditEntity) string { return entity.Name },
		Public:       true,
	})
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}
	if _, err := uc.Create(context.Background(), "alpha"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if repo.created == nil {
		t.Fatal("expected created entity")
	}
	if repo.created.CreatedBy != "" || repo.created.UpdatedBy != "" {
		t.Fatalf("audit actors = %q/%q, want empty without subject", repo.created.CreatedBy, repo.created.UpdatedBy)
	}
}

func TestCRUDUseCaseCreateNeverOverwritesExplicitActors(t *testing.T) {
	repo := &crudMappedAuditRepo{}
	uc, err := NewMappedStringIDAuditDomainCRUDUseCase(MappedDomainCRUDConfig[crudMappedAuditEntity, string, string, string, string, string]{
		Repo: repo,
		CreateMapper: func(input string) *crudMappedAuditEntity {
			return &crudMappedAuditEntity{Name: input, CreatedBy: "seed", UpdatedBy: "seed"}
		},
		UpdateMapper: func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		PatchMapper:  func(entity *crudMappedAuditEntity, input string) { entity.Name = input },
		ToResponse:   func(entity *crudMappedAuditEntity) string { return entity.Name },
		Public:       true,
	})
	if err != nil {
		t.Fatalf("new use case: %v", err)
	}
	if _, err := uc.Create(actorContext("actor-1"), "alpha"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if repo.created == nil {
		t.Fatal("expected created entity")
	}
	if repo.created.CreatedBy != "seed" || repo.created.UpdatedBy != "seed" {
		t.Fatalf("audit actors = %q/%q, want seed/seed", repo.created.CreatedBy, repo.created.UpdatedBy)
	}
}
