package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/observability"
	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/repository"
)

type resourceContractField string

type resourceContractCreate struct {
	Name string `json:"name"`
}

type resourceContractUpdate struct {
	Name string `json:"name"`
}

type resourceContractPatch struct {
	Name string `json:"name,omitempty"`
}

type resourceContractResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

type resourceContractLeakyResponse struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

type resourceContractService struct {
	created     bool
	gotID       string
	updatedID   string
	archivedID  string
	restoredID  string
	updateLock  any
	patchLock   any
	listQuery   query.Query[resourceContractField]
	countCalled bool
	patchFields []resourceContractField
	deletedID   string
}

func (s *resourceContractService) Create(context.Context, resourceContractCreate) (*resourceContractResponse, error) {
	s.created = true
	return &resourceContractResponse{ID: "new", Name: "created", UpdatedAt: "2026-07-11T12:00:00Z"}, nil
}
func (s *resourceContractService) GetByID(context.Context, string) (*resourceContractResponse, error) {
	s.gotID = "one"
	return &resourceContractResponse{ID: "one", Name: "found", UpdatedAt: "2026-07-11T12:00:00Z"}, nil
}
func (s *resourceContractService) GetOne(context.Context, query.Query[resourceContractField]) (*resourceContractResponse, error) {
	return &resourceContractResponse{ID: "one", UpdatedAt: "2026-07-11T12:00:00Z"}, nil
}
func (s *resourceContractService) List(_ context.Context, q query.Query[resourceContractField]) ([]resourceContractResponse, error) {
	s.listQuery = q
	return []resourceContractResponse{{ID: "one", Name: "listed", UpdatedAt: "2026-07-11T12:00:00Z"}}, nil
}
func (s *resourceContractService) Count(context.Context, query.Query[resourceContractField]) (int64, error) {
	s.countCalled = true
	return 10, nil
}
func (s *resourceContractService) Update(ctx context.Context, _ string, _ resourceContractUpdate) (*resourceContractResponse, error) {
	s.updatedID = "one"
	s.updateLock, _ = repository.OptimisticLockValue(ctx)
	return &resourceContractResponse{ID: "one", Name: "updated", UpdatedAt: "2026-07-11T12:05:00Z"}, nil
}
func (s *resourceContractService) Patch(ctx context.Context, _ string, _ resourceContractPatch, fields []resourceContractField) (*resourceContractResponse, error) {
	s.patchFields = fields
	s.patchLock, _ = repository.OptimisticLockValue(ctx)
	return &resourceContractResponse{ID: "one", Name: "patched", UpdatedAt: "2026-07-11T12:06:00Z"}, nil
}
func (s *resourceContractService) Delete(_ context.Context, id string) error {
	s.deletedID = id
	return nil
}
func (s *resourceContractService) Archive(_ context.Context, id string) error {
	s.archivedID = id
	return nil
}
func (s *resourceContractService) Restore(_ context.Context, id string) error {
	s.restoredID = id
	return nil
}

func TestResourceContractListCountAndFieldsMode(t *testing.T) {
	router, service := newResourceContractRouter(t)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items?fields=id&count=true", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !service.countCalled || !service.listQuery.Count {
		t.Fatalf("expected count query, got service=%#v", service)
	}
	if !strings.Contains(rec.Body.String(), `"total":10`) {
		t.Fatalf("expected total in list response, got %s", rec.Body.String())
	}
}

func TestResourceContractDefaultListEnvelope(t *testing.T) {
	service := &resourceContractService{}
	router := newResourceContractRouterWithService(t, service, nil, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items?limit=25&offset=5&count=true", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	for _, want := range []string{`"items"`, `"limit":25`, `"offset":5`, `"total":10`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("expected %s in default list envelope, got %s", want, rec.Body.String())
		}
	}
}

func TestResourceContractRejectsInvalidPatchField(t *testing.T) {
	router, _ := newResourceContractRouter(t)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/items/one", strings.NewReader(`{"unknown":"x"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestResourceContractPatchAndDelete(t *testing.T) {
	router, service := newResourceContractRouter(t)
	patch := httptest.NewRecorder()
	router.ServeHTTP(patch, httptest.NewRequest(http.MethodPatch, "/items/one", strings.NewReader(`{"name":"x"}`)))
	if patch.Code != http.StatusOK || len(service.patchFields) != 1 || service.patchFields[0] != "name" {
		t.Fatalf("unexpected patch result code=%d fields=%#v body=%s", patch.Code, service.patchFields, patch.Body.String())
	}
	del := httptest.NewRecorder()
	router.ServeHTTP(del, httptest.NewRequest(http.MethodDelete, "/items/one", nil))
	if del.Code != http.StatusNoContent || service.deletedID != "one" {
		t.Fatalf("unexpected delete result code=%d id=%q", del.Code, service.deletedID)
	}
}

func TestResourceContractArchiveAndRestore(t *testing.T) {
	router, service := newResourceContractRouter(t)

	archive := httptest.NewRecorder()
	router.ServeHTTP(archive, httptest.NewRequest(http.MethodPost, "/items/one/archive", nil))
	if archive.Code != http.StatusNoContent || service.archivedID != "one" {
		t.Fatalf("unexpected archive result code=%d id=%q body=%s", archive.Code, service.archivedID, archive.Body.String())
	}

	restore := httptest.NewRecorder()
	router.ServeHTTP(restore, httptest.NewRequest(http.MethodPost, "/items/one/restore", nil))
	if restore.Code != http.StatusNoContent || service.restoredID != "one" {
		t.Fatalf("unexpected restore result code=%d id=%q body=%s", restore.Code, service.restoredID, restore.Body.String())
	}
}

func TestResourceContractCRUDRouteMatrix(t *testing.T) {
	router, service := newResourceContractRouter(t)
	cases := []struct {
		name       string
		method     string
		target     string
		body       string
		wantStatus int
		wantBody   string
	}{
		{name: "create", method: http.MethodPost, target: "/items", body: `{"name":"created"}`, wantStatus: http.StatusCreated, wantBody: `"id":"new"`},
		{name: "get", method: http.MethodGet, target: "/items/one", wantStatus: http.StatusOK, wantBody: `"name":"found"`},
		{name: "get_one", method: http.MethodGet, target: "/items?limit=1", wantStatus: http.StatusOK, wantBody: `"items"`},
		{name: "update", method: http.MethodPut, target: "/items/one", body: `{"name":"updated"}`, wantStatus: http.StatusOK, wantBody: `"name":"updated"`},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		router.ServeHTTP(rec, req)
		if rec.Code != tc.wantStatus || !strings.Contains(rec.Body.String(), tc.wantBody) {
			t.Fatalf("%s: expected status=%d body containing %s, got status=%d body=%s", tc.name, tc.wantStatus, tc.wantBody, rec.Code, rec.Body.String())
		}
	}
	if !service.created || service.gotID != "one" || service.updatedID != "one" {
		t.Fatalf("expected service calls, got %#v", service)
	}
}

func TestResourceContractEmitsETagForSingleResourceResponses(t *testing.T) {
	router, _ := newResourceContractRouter(t)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/one", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("ETag"); got == "" {
		t.Fatalf("expected ETag header on single-resource response")
	}
}

func TestResourceContractUpdatePropagatesIfMatchOptimisticLock(t *testing.T) {
	router, service := newResourceContractRouter(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/items/one", strings.NewReader(`{"name":"updated"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", encodeOptimisticLockETag("2026-07-11T12:00:00Z"))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	got, ok := service.updateLock.(time.Time)
	if !ok || got.UTC().Format(time.RFC3339Nano) != "2026-07-11T12:00:00Z" {
		t.Fatalf("expected optimistic lock time from If-Match, got %#v", service.updateLock)
	}
	if rec.Header().Get("ETag") == "" {
		t.Fatalf("expected updated resource ETag")
	}
}

func TestResourceContractPatchRejectsMalformedIfMatch(t *testing.T) {
	router, _ := newResourceContractRouter(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/items/one", strings.NewReader(`{"name":"patched"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", `"@@@"`)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestResourceContractObservabilityUsesStableFields(t *testing.T) {
	var countName string
	var durationName string
	var fields map[string]any
	router, _ := newResourceContractRouter(t, Observability{
		Metrics: MetricsFunc{
			CountFunc: func(_ context.Context, name string, _ int64, got map[string]any) {
				countName = name
				fields = got
			},
			ObserveDurationFunc: func(_ context.Context, name string, _ time.Duration, _ map[string]any) {
				durationName = name
			},
		},
	})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/one", nil))

	if countName != observability.MetricHTTPResourceOperations || durationName != observability.MetricHTTPResourceOperationDur {
		t.Fatalf("expected resource metric names, got count=%q duration=%q", countName, durationName)
	}
	for _, key := range []string{
		observability.FieldOperation,
		observability.FieldMethod,
		observability.FieldPath,
		observability.FieldStatus,
		observability.FieldDuration,
	} {
		if _, ok := fields[key]; !ok {
			t.Fatalf("expected observability field %q in %#v", key, fields)
		}
	}
}

func TestResourceContractRejectsLeakyResponseProjection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := resourceContractLeakyService{}
	resource, err := NewResource[struct{}, string, resourceContractField, resourceContractCreate, resourceContractUpdate, resourceContractPatch, resourceContractLeakyResponse](ResourceConfig[struct{}, string, resourceContractField, resourceContractCreate, resourceContractUpdate, resourceContractPatch, resourceContractLeakyResponse]{
		Service:            service,
		RootFilterResolver: query.RootFilterResolverFromMap(map[string]resourceContractField{"id": "id"}),
		RootSortResolver:   query.RootFilterResolverFromMap(map[string]resourceContractField{"id": "id"}),
		PatchFieldResolver: query.RootFilterResolverFromMap(map[string]resourceContractField{"id": "id"}),
		ResponseValidationDefinition: basemetadata.ResourceDefinition{
			Fields: map[string]basemetadata.FieldDefinition{
				"id":     {JSONName: "id", Selectable: true, Responseable: true},
				"secret": {JSONName: "secret", Selectable: false, Responseable: false, Sensitive: true},
			},
		},
	})
	if err != nil {
		t.Fatalf("new resource: %v", err)
	}
	router := gin.New()
	resource.Register(router, "/items")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/one", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":"validation.failed"`) {
		t.Fatalf("expected projection validation error, got code=%d body=%s", rec.Code, rec.Body.String())
	}
}

type mappedResourceEntity struct {
	ID        string
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type mappedResourceRepo struct {
	items map[string]*mappedResourceEntity
}

func (r *mappedResourceRepo) Create(_ context.Context, entity *mappedResourceEntity) error {
	if r.items == nil {
		r.items = map[string]*mappedResourceEntity{}
	}
	cloned := *entity
	r.items[entity.ID] = &cloned
	return nil
}

func (r *mappedResourceRepo) GetByID(_ context.Context, id string) (*mappedResourceEntity, error) {
	entity, ok := r.items[id]
	if !ok {
		return nil, nil
	}
	cloned := *entity
	return &cloned, nil
}

func (*mappedResourceRepo) GetOne(context.Context, query.Query[resourceContractField]) (*mappedResourceEntity, error) {
	return nil, nil
}

func (*mappedResourceRepo) List(context.Context, query.Query[resourceContractField]) ([]mappedResourceEntity, error) {
	return nil, nil
}
func (*mappedResourceRepo) Count(context.Context, query.Query[resourceContractField]) (int64, error) {
	return 0, nil
}
func (r *mappedResourceRepo) Update(_ context.Context, entity *mappedResourceEntity) error {
	cloned := *entity
	r.items[entity.ID] = &cloned
	return nil
}

func (r *mappedResourceRepo) Patch(_ context.Context, entity *mappedResourceEntity, _ []resourceContractField) error {
	cloned := *entity
	r.items[entity.ID] = &cloned
	return nil
}

func (r *mappedResourceRepo) Delete(_ context.Context, id string) error {
	delete(r.items, id)
	return nil
}

func TestNewMappedStringIDAuditCRUDDomainResourceAppliesRequestHooks(t *testing.T) {
	created := false
	updated := false
	patched := false
	repo := &mappedResourceRepo{items: map[string]*mappedResourceEntity{}}
	resource, err := NewMappedStringIDAuditCRUDDomainResource(MappedCRUDDomainResourceConfig[
		mappedResourceEntity,
		resourceContractField,
		resourceContractCreate,
		resourceContractUpdate,
		resourceContractPatch,
		resourceContractResponse,
	]{
		Repo:         repo,
		CreateMapper: func(req resourceContractCreate) *mappedResourceEntity { return &mappedResourceEntity{Name: req.Name} },
		UpdateMapper: func(entity *mappedResourceEntity, req resourceContractUpdate) { entity.Name = req.Name },
		PatchMapper: func(entity *mappedResourceEntity, req resourceContractPatch) {
			entity.Name = req.Name
		},
		ToResponse: func(entity *mappedResourceEntity) resourceContractResponse {
			return resourceContractResponse{ID: entity.ID, Name: entity.Name}
		},
		BeforeCreateRequest: func(context.Context, resourceContractCreate) error {
			created = true
			return nil
		},
		BeforeUpdateRequest: func(context.Context, *mappedResourceEntity, resourceContractUpdate) error {
			updated = true
			return nil
		},
		BeforePatchRequest: func(context.Context, *mappedResourceEntity, resourceContractPatch) error {
			patched = true
			return nil
		},
		Public: true,
		HTTP: DomainHTTPConfig[resourceContractField, resourceContractResponse]{
			ResourceDefinition: basemetadata.ResourceDefinition{
				Name:       "mapped_item",
				TableName:  "mapped_items",
				PrimaryKey: "id",
				Fields: map[string]basemetadata.FieldDefinition{
					"id": {
						Name:         "ID",
						JSONName:     "id",
						DBColumn:     "id",
						DataType:     basemetadata.STRING,
						Selectable:   true,
						Responseable: true,
						Patchable:    false,
					},
					"name": {
						Name:         "Name",
						JSONName:     "name",
						DBColumn:     "name",
						DataType:     basemetadata.STRING,
						Requestable:  true,
						Selectable:   true,
						Responseable: true,
						Creatable:    true,
						Updatable:    true,
						Patchable:    true,
					},
				},
			},
			ListResponse: func(items []resourceContractResponse, q query.Query[resourceContractField]) any {
				return items
			},
			RootFields:  map[string]resourceContractField{"id": "id", "name": "name"},
			SortFields:  map[string]resourceContractField{"id": "id", "name": "name"},
			PatchFields: map[string]resourceContractField{"name": "name"},
			FilterFields: []resourceContractField{
				"id", "name",
			},
		},
	})
	if err != nil {
		t.Fatalf("new mapped resource: %v", err)
	}
	ctx := context.Background()
	createdResp, err := resource.service.Create(ctx, resourceContractCreate{Name: "created"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := resource.service.Update(ctx, createdResp.ID, resourceContractUpdate{Name: "updated"}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err := resource.service.Patch(ctx, createdResp.ID, resourceContractPatch{Name: "patched"}, []resourceContractField{"name"}); err != nil {
		t.Fatalf("patch: %v", err)
	}
	if !created || !updated || !patched {
		t.Fatalf("request hooks were not applied create=%v update=%v patch=%v", created, updated, patched)
	}
}

func TestNewPublicMappedStringIDAuditCRUDDomainResource(t *testing.T) {
	repo := &mappedResourceRepo{items: map[string]*mappedResourceEntity{}}
	resource, err := NewPublicMappedStringIDAuditCRUDDomainResource(
		repo,
		mappedResourceHTTPConfig(),
		func(req resourceContractCreate) *mappedResourceEntity { return &mappedResourceEntity{Name: req.Name} },
		func(entity *mappedResourceEntity, req resourceContractUpdate) { entity.Name = req.Name },
		func(entity *mappedResourceEntity, req resourceContractPatch) { entity.Name = req.Name },
		func(entity *mappedResourceEntity) resourceContractResponse {
			return resourceContractResponse{ID: entity.ID, Name: entity.Name}
		},
	)
	if err != nil {
		t.Fatalf("new public mapped resource: %v", err)
	}

	router := gin.New()
	resource.Register(router, "/items")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(`{"name":"alpha"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /items status = %d, want %d body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"name":"alpha"`) {
		t.Fatalf("expected created response body, got %s", rec.Body.String())
	}
}

func TestNewPublicMappedStringIDAuditCRUDDomainResourceWithContextResponse(t *testing.T) {
	type projectionKey struct{}

	repo := &mappedResourceRepo{items: map[string]*mappedResourceEntity{
		"one": {ID: "one", Name: "alpha"},
	}}
	resource, err := NewPublicMappedStringIDAuditCRUDDomainResourceWithContextResponse(
		repo,
		mappedResourceHTTPConfig(),
		func(req resourceContractCreate) *mappedResourceEntity { return &mappedResourceEntity{Name: req.Name} },
		func(entity *mappedResourceEntity, req resourceContractUpdate) { entity.Name = req.Name },
		func(entity *mappedResourceEntity, req resourceContractPatch) { entity.Name = req.Name },
		func(ctx context.Context, entity *mappedResourceEntity) resourceContractResponse {
			name := entity.Name
			if value, _ := ctx.Value(projectionKey{}).(string); value != "" {
				name = value + ":" + name
			}
			return resourceContractResponse{ID: entity.ID, Name: name}
		},
	)
	if err != nil {
		t.Fatalf("new public mapped context resource: %v", err)
	}

	router := gin.New()
	router.GET("/items/:id", func(c *gin.Context) {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), projectionKey{}, "ctx"))
		resource.GetByID(c)
	})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/one", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /items/one status = %d, want %d body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"name":"ctx:alpha"`) {
		t.Fatalf("expected context-aware projection, got %s", rec.Body.String())
	}
}

func TestNewValidatedPublicMappedStringIDAuditCRUDDomainResource(t *testing.T) {
	repo := &mappedResourceRepo{items: map[string]*mappedResourceEntity{}}
	validated := false
	resource, err := NewValidatedPublicMappedStringIDAuditCRUDDomainResource(
		repo,
		mappedResourceHTTPConfig(),
		func(req resourceContractCreate) *mappedResourceEntity { return &mappedResourceEntity{Name: req.Name} },
		func(entity *mappedResourceEntity, req resourceContractUpdate) { entity.Name = req.Name },
		func(entity *mappedResourceEntity, req resourceContractPatch) { entity.Name = req.Name },
		func(entity *mappedResourceEntity) resourceContractResponse {
			return resourceContractResponse{ID: entity.ID, Name: entity.Name}
		},
		func(_ context.Context, entity *mappedResourceEntity) error {
			validated = true
			entity.Name = strings.TrimSpace(entity.Name)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("new validated public mapped resource: %v", err)
	}

	router := gin.New()
	resource.Register(router, "/items")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(`{"name":" alpha "}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /items status = %d, want %d body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if !validated {
		t.Fatalf("expected validate hook to run")
	}
	if !strings.Contains(rec.Body.String(), `"name":"alpha"`) {
		t.Fatalf("expected validated response body, got %s", rec.Body.String())
	}
}

func TestNewValidatedPublicMappedStringIDAuditCRUDHandler(t *testing.T) {
	t.Parallel()

	handler, err := NewValidatedPublicMappedStringIDAuditCRUDHandler(
		&mappedResourceRepo{items: map[string]*mappedResourceEntity{}},
		mappedResourceHTTPConfig(),
		func(req resourceContractCreate) *mappedResourceEntity { return &mappedResourceEntity{Name: req.Name} },
		func(entity *mappedResourceEntity, req resourceContractUpdate) { entity.Name = req.Name },
		func(entity *mappedResourceEntity, req resourceContractPatch) { entity.Name = req.Name },
		func(entity *mappedResourceEntity) resourceContractResponse {
			return resourceContractResponse{ID: entity.ID, Name: entity.Name}
		},
		func(context.Context, *mappedResourceEntity) error { return nil },
	)
	if err != nil {
		t.Fatalf("NewValidatedPublicMappedStringIDAuditCRUDHandler() error = %v", err)
	}
	if handler == nil {
		t.Fatal("expected handler")
	}
}

func TestNewPublicMappedStringIDAuditCRUDDomainResourceWithHooks(t *testing.T) {
	repo := &mappedResourceRepo{items: map[string]*mappedResourceEntity{
		"one": {ID: "one", Name: "alpha"},
	}}
	beforeCreate := false
	beforePatch := false
	resource, err := NewPublicMappedStringIDAuditCRUDDomainResourceWithHooks(PublicMappedCRUDDomainResourceConfig[
		mappedResourceEntity,
		resourceContractField,
		resourceContractCreate,
		resourceContractUpdate,
		resourceContractPatch,
		resourceContractResponse,
	]{
		Repo: repo,
		HTTP: mappedResourceHTTPConfig(),
		CreateMapper: func(req resourceContractCreate) *mappedResourceEntity {
			return &mappedResourceEntity{Name: req.Name}
		},
		UpdateMapper: func(entity *mappedResourceEntity, req resourceContractUpdate) {
			entity.Name = req.Name
		},
		PatchMapper: func(entity *mappedResourceEntity, req resourceContractPatch) {
			entity.Name = req.Name
		},
		ToResponse: func(entity *mappedResourceEntity) resourceContractResponse {
			return resourceContractResponse{ID: entity.ID, Name: entity.Name}
		},
		BeforeCreateRequest: func(_ context.Context, req resourceContractCreate) error {
			beforeCreate = req.Name == "alpha"
			return nil
		},
		BeforePatchRequest: func(_ context.Context, entity *mappedResourceEntity, req resourceContractPatch) error {
			beforePatch = entity.ID == "one" && req.Name == "patched"
			return nil
		},
	})
	if err != nil {
		t.Fatalf("new public mapped resource with hooks: %v", err)
	}

	router := gin.New()
	router.POST("/items", resource.Create)
	router.PATCH("/items/:id", resource.Patch)

	createRec := httptest.NewRecorder()
	createReq := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(`{"name":"alpha"}`))
	createReq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated || !beforeCreate {
		t.Fatalf("expected create hook to run code=%d beforeCreate=%v body=%s", createRec.Code, beforeCreate, createRec.Body.String())
	}

	patchRec := httptest.NewRecorder()
	patchReq := httptest.NewRequest(http.MethodPatch, "/items/one", strings.NewReader(`{"name":"patched"}`))
	patchReq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK || !beforePatch {
		t.Fatalf("expected patch hook to run code=%d beforePatch=%v body=%s", patchRec.Code, beforePatch, patchRec.Body.String())
	}
}

func TestRegisterValidatedPublicMappedStringIDAuditCRUDResource(t *testing.T) {
	repo := &mappedResourceRepo{items: map[string]*mappedResourceEntity{}}
	validated := false
	router := gin.New()

	err := RegisterValidatedPublicMappedStringIDAuditCRUDResource(ValidatedPublicMappedCRUDRouteConfig[
		mappedResourceEntity,
		resourceContractField,
		resourceContractCreate,
		resourceContractUpdate,
		resourceContractPatch,
		resourceContractResponse,
	]{
		Routes: router,
		Path:   "/items",
		Repo:   repo,
		HTTP:   mappedResourceHTTPConfig(),
		CreateMapper: func(req resourceContractCreate) *mappedResourceEntity {
			return &mappedResourceEntity{Name: req.Name}
		},
		UpdateMapper: func(entity *mappedResourceEntity, req resourceContractUpdate) {
			entity.Name = req.Name
		},
		PatchMapper: func(entity *mappedResourceEntity, req resourceContractPatch) {
			entity.Name = req.Name
		},
		ToResponse: func(entity *mappedResourceEntity) resourceContractResponse {
			return resourceContractResponse{ID: entity.ID, Name: entity.Name}
		},
		Validate: func(_ context.Context, entity *mappedResourceEntity) error {
			validated = true
			entity.Name = strings.TrimSpace(entity.Name)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("register validated public mapped resource: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(`{"name":" alpha "}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /items status = %d, want %d body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if !validated {
		t.Fatalf("expected validate hook to run")
	}
	if !strings.Contains(rec.Body.String(), `"name":"alpha"`) {
		t.Fatalf("expected validated response body, got %s", rec.Body.String())
	}
}

func TestRegisterPublicMappedStringIDAuditCRUDResourceWithHooks(t *testing.T) {
	repo := &mappedResourceRepo{items: map[string]*mappedResourceEntity{}}
	validated := false
	beforeAdd := false
	router := gin.New()

	err := RegisterPublicMappedStringIDAuditCRUDResourceWithHooks(PublicMappedCRUDRouteConfig[
		mappedResourceEntity,
		resourceContractField,
		resourceContractCreate,
		resourceContractUpdate,
		resourceContractPatch,
		resourceContractResponse,
	]{
		Routes: router,
		Path:   "/items",
		Repo:   repo,
		HTTP:   mappedResourceHTTPConfig(),
		CreateMapper: func(req resourceContractCreate) *mappedResourceEntity {
			return &mappedResourceEntity{Name: req.Name}
		},
		UpdateMapper: func(entity *mappedResourceEntity, req resourceContractUpdate) {
			entity.Name = req.Name
		},
		PatchMapper: func(entity *mappedResourceEntity, req resourceContractPatch) {
			entity.Name = req.Name
		},
		ToResponse: func(entity *mappedResourceEntity) resourceContractResponse {
			return resourceContractResponse{ID: entity.ID, Name: entity.Name}
		},
		Validate: func(_ context.Context, entity *mappedResourceEntity) error {
			validated = true
			entity.Name = strings.TrimSpace(entity.Name)
			return nil
		},
		BeforeAdd: func(entity *mappedResourceEntity) error {
			beforeAdd = entity.Name == "alpha"
			return nil
		},
	})
	if err != nil {
		t.Fatalf("register public mapped resource with hooks: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(`{"name":" alpha "}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /items status = %d, want %d body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if !validated || !beforeAdd {
		t.Fatalf("expected hooks to run validated=%v beforeAdd=%v", validated, beforeAdd)
	}
	if !strings.Contains(rec.Body.String(), `"name":"alpha"`) {
		t.Fatalf("expected validated response body, got %s", rec.Body.String())
	}
}

func TestNewPublicMappedStringIDAuditCRUDHandlerWithHooks(t *testing.T) {
	t.Parallel()

	repo := &mappedResourceRepo{items: map[string]*mappedResourceEntity{}}
	beforeAdd := false
	handler, err := NewPublicMappedStringIDAuditCRUDHandlerWithHooks(
		repo,
		mappedResourceHTTPConfig(),
		func(req resourceContractCreate) *mappedResourceEntity { return &mappedResourceEntity{Name: req.Name} },
		func(entity *mappedResourceEntity, req resourceContractUpdate) { entity.Name = req.Name },
		func(entity *mappedResourceEntity, req resourceContractPatch) { entity.Name = req.Name },
		func(entity *mappedResourceEntity) resourceContractResponse {
			return resourceContractResponse{ID: entity.ID, Name: entity.Name}
		},
		PublicMappedCRUDHooks[
			mappedResourceEntity,
			resourceContractField,
			resourceContractCreate,
			resourceContractUpdate,
			resourceContractPatch,
			resourceContractResponse,
		]{
			BeforeAdd: func(entity *mappedResourceEntity) error {
				beforeAdd = entity.Name == "alpha"
				return nil
			},
		},
	)
	if err != nil {
		t.Fatalf("NewPublicMappedStringIDAuditCRUDHandlerWithHooks() error = %v", err)
	}
	if handler == nil {
		t.Fatal("expected handler")
	}

	router := gin.New()
	router.POST("/items", handler.Create)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(`{"name":"alpha"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /items status = %d, want %d body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if !beforeAdd {
		t.Fatal("expected beforeAdd hook to run")
	}
}

func mappedResourceHTTPConfig() DomainHTTPConfig[resourceContractField, resourceContractResponse] {
	return DomainHTTPConfig[resourceContractField, resourceContractResponse]{
		ResourceDefinition: basemetadata.ResourceDefinition{
			Name:       "mapped_item",
			TableName:  "mapped_items",
			PrimaryKey: "id",
			Fields: map[string]basemetadata.FieldDefinition{
				"id": {
					Name:         "ID",
					JSONName:     "id",
					DBColumn:     "id",
					DataType:     basemetadata.STRING,
					Selectable:   true,
					Responseable: true,
					Patchable:    false,
				},
				"name": {
					Name:         "Name",
					JSONName:     "name",
					DBColumn:     "name",
					DataType:     basemetadata.STRING,
					Requestable:  true,
					Selectable:   true,
					Responseable: true,
					Creatable:    true,
					Updatable:    true,
					Patchable:    true,
				},
				"updated_at": {
					Name:         "Updated At",
					JSONName:     "updated_at",
					DBColumn:     "updated_at",
					DataType:     basemetadata.DATETIME,
					Selectable:   true,
					Responseable: true,
				},
			},
		},
		ListResponse: func(items []resourceContractResponse, q query.Query[resourceContractField]) any {
			return items
		},
		RootFields:  map[string]resourceContractField{"id": "id", "name": "name"},
		SortFields:  map[string]resourceContractField{"id": "id", "name": "name"},
		PatchFields: map[string]resourceContractField{"name": "name"},
		FilterFields: []resourceContractField{
			"id", "name",
		},
	}
}

func newResourceContractRouter(t *testing.T, obs ...Observability) (*gin.Engine, *resourceContractService) {
	t.Helper()
	service := &resourceContractService{}
	var observabilityConfig Observability
	if len(obs) > 0 {
		observabilityConfig = obs[0]
	}
	return newResourceContractRouterWithService(t, service, &observabilityConfig, func(items []resourceContractResponse, q query.Query[resourceContractField]) any {
		body := map[string]any{"items": items}
		if q.Total != nil {
			body["total"] = *q.Total
		}
		return body
	}), service
}

func newResourceContractRouterWithService(
	t *testing.T,
	service *resourceContractService,
	obs *Observability,
	listResponse func([]resourceContractResponse, query.Query[resourceContractField]) any,
) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	var observabilityConfig Observability
	if obs != nil {
		observabilityConfig = *obs
	}
	resource, err := NewResource[struct{}, string, resourceContractField, resourceContractCreate, resourceContractUpdate, resourceContractPatch, resourceContractResponse](ResourceConfig[struct{}, string, resourceContractField, resourceContractCreate, resourceContractUpdate, resourceContractPatch, resourceContractResponse]{
		Service:            service,
		RootFilterResolver: query.RootFilterResolverFromMap(map[string]resourceContractField{"id": "id", "name": "name"}),
		RootSortResolver:   query.RootFilterResolverFromMap(map[string]resourceContractField{"id": "id", "name": "name"}),
		PatchFieldResolver: query.RootFilterResolverFromMap(map[string]resourceContractField{"name": "name"}),
		Observability:      observabilityConfig,
		ListResponse:       listResponse,
	})
	if err != nil {
		t.Fatalf("new resource: %v", err)
	}
	router := gin.New()
	resource.Register(router, "/items")
	return router
}

type resourceContractLeakyService struct{}

func (resourceContractLeakyService) Create(context.Context, resourceContractCreate) (*resourceContractLeakyResponse, error) {
	return &resourceContractLeakyResponse{ID: "new", Secret: "secret"}, nil
}
func (resourceContractLeakyService) GetByID(context.Context, string) (*resourceContractLeakyResponse, error) {
	return &resourceContractLeakyResponse{ID: "one", Secret: "secret"}, nil
}
func (resourceContractLeakyService) GetOne(context.Context, query.Query[resourceContractField]) (*resourceContractLeakyResponse, error) {
	return &resourceContractLeakyResponse{ID: "one", Secret: "secret"}, nil
}
func (resourceContractLeakyService) List(context.Context, query.Query[resourceContractField]) ([]resourceContractLeakyResponse, error) {
	return []resourceContractLeakyResponse{{ID: "one", Secret: "secret"}}, nil
}
func (resourceContractLeakyService) Count(context.Context, query.Query[resourceContractField]) (int64, error) {
	return 0, nil
}
func (resourceContractLeakyService) Update(context.Context, string, resourceContractUpdate) (*resourceContractLeakyResponse, error) {
	return &resourceContractLeakyResponse{ID: "one", Secret: "secret"}, nil
}
func (resourceContractLeakyService) Patch(context.Context, string, resourceContractPatch, []resourceContractField) (*resourceContractLeakyResponse, error) {
	return &resourceContractLeakyResponse{ID: "one", Secret: "secret"}, nil
}
func (resourceContractLeakyService) Delete(context.Context, string) error { return nil }
