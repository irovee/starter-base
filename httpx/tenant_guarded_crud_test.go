package httpx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/query"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

type tenantGuardedTestField string

type tenantGuardedCreateRequest struct {
	Name string `json:"name"`
}

type tenantGuardedUpdateRequest struct {
	Name string `json:"name"`
}

type tenantGuardedPatchRequest struct {
	Name *string `json:"name,omitempty"`
}

type tenantGuardedEntity struct {
	ID   string
	Name string
}

type tenantGuardedResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type tenantGuardedService struct {
	createCtx   context.Context
	patchCtx    context.Context
	listUser    string
	listTenant  string
	patchID     string
	patchReq    tenantGuardedPatchRequest
	patchFields []tenantGuardedTestField
}

func (s *tenantGuardedService) Create(ctx context.Context, input tenantGuardedCreateRequest) (*tenantGuardedResponse, error) {
	s.createCtx = ctx
	return &tenantGuardedResponse{ID: "created", Name: input.Name}, nil
}

func (s *tenantGuardedService) GetByID(context.Context, string) (*tenantGuardedResponse, error) {
	return &tenantGuardedResponse{ID: "one", Name: "one"}, nil
}

func (s *tenantGuardedService) GetOne(context.Context, query.Query[tenantGuardedTestField]) (*tenantGuardedResponse, error) {
	return &tenantGuardedResponse{ID: "one", Name: "one"}, nil
}

func (s *tenantGuardedService) List(context.Context, query.Query[tenantGuardedTestField]) ([]tenantGuardedResponse, error) {
	return nil, nil
}

func (s *tenantGuardedService) ListByUser(ctx context.Context, userID, tenantID string, q query.Query[tenantGuardedTestField]) ([]tenantGuardedResponse, error) {
	s.listUser = userID
	s.listTenant = tenantID
	return []tenantGuardedResponse{{ID: "one", Name: "visible"}}, nil
}

func (s *tenantGuardedService) Count(context.Context, query.Query[tenantGuardedTestField]) (int64, error) {
	return 0, nil
}

func (s *tenantGuardedService) Update(context.Context, string, tenantGuardedUpdateRequest) (*tenantGuardedResponse, error) {
	return &tenantGuardedResponse{ID: "updated", Name: "updated"}, nil
}

func (s *tenantGuardedService) Patch(ctx context.Context, id string, input tenantGuardedPatchRequest, fields []tenantGuardedTestField) (*tenantGuardedResponse, error) {
	s.patchCtx = ctx
	s.patchID = id
	s.patchReq = input
	s.patchFields = append([]tenantGuardedTestField(nil), fields...)
	name := ""
	if input.Name != nil {
		name = *input.Name
	}
	return &tenantGuardedResponse{ID: id, Name: name}, nil
}

func (s *tenantGuardedService) Delete(context.Context, string) error { return nil }

type tenantGuardedAccessGuard struct {
	ensureTenant string
	ensureUser   string
	resolveTable string
	resolveID    string
	resolveUser  string
}

func (g *tenantGuardedAccessGuard) EnsureTenantMember(_ context.Context, tenantID, userID string) error {
	g.ensureTenant = tenantID
	g.ensureUser = userID
	return nil
}

func (g *tenantGuardedAccessGuard) ResolveTenantForRecord(_ context.Context, table, id, userID string) (string, error) {
	g.resolveTable = table
	g.resolveID = id
	g.resolveUser = userID
	return "01890f8e-7b6d-7cc0-88c4-dc0c0c073985", nil
}

func TestNewTenantGuardedListCRUDHandlerCreateSetsTenantContextAfterMembershipCheck(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := &tenantGuardedService{}
	guard := &tenantGuardedAccessGuard{}
	handler := mustTenantGuardedHandler(t, service, guard)

	req := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(`{"name":"created"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(mirrorLocalClaims(mirrorTenantID(context.Background(), "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a"), &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-a"},
	}))
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = req

	handler.Create(c)

	if rec.Code != http.StatusCreated {
		t.Fatalf("Create() status = %d, want %d", rec.Code, http.StatusCreated)
	}
	if guard.ensureTenant != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a" || guard.ensureUser != "user-a" {
		t.Fatalf("EnsureTenantMember() = tenant %q user %q", guard.ensureTenant, guard.ensureUser)
	}
	tenantID, _ := TenantIDFromContext(service.createCtx)
	if tenantID.String() != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a" {
		t.Fatalf("Create() tenant context = %q, want 01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", tenantID)
	}
}

func TestNewTenantGuardedListCRUDHandlerPatchUsesQueryPatchFieldsAndResolvedTenant(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := &tenantGuardedService{}
	guard := &tenantGuardedAccessGuard{}
	handler := mustTenantGuardedHandler(t, service, guard)
	name := "patched"

	req := httptest.NewRequest(http.MethodPatch, "/items/item-1?patch_fields=name", strings.NewReader(`{"name":"patched"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(mirrorLocalClaims(context.Background(), &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-b"},
	}))
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Params = gin.Params{{Key: "id", Value: "item-1"}}
	c.Request = req

	handler.Patch(c)

	if rec.Code != http.StatusOK {
		t.Fatalf("Patch() status = %d, want %d", rec.Code, http.StatusOK)
	}
	if guard.resolveTable != "items" || guard.resolveID != "item-1" || guard.resolveUser != "user-b" {
		t.Fatalf("ResolveTenantForRecord() = table %q id %q user %q", guard.resolveTable, guard.resolveID, guard.resolveUser)
	}
	if service.patchID != "item-1" {
		t.Fatalf("Patch() id = %q, want item-1", service.patchID)
	}
	if len(service.patchFields) != 1 || service.patchFields[0] != "name" {
		t.Fatalf("Patch() fields = %#v, want [name]", service.patchFields)
	}
	if service.patchReq.Name == nil || *service.patchReq.Name != name {
		t.Fatalf("Patch() request name = %#v, want %q", service.patchReq.Name, name)
	}
	tenantID, _ := TenantIDFromContext(service.patchCtx)
	if tenantID.String() != "01890f8e-7b6d-7cc0-88c4-dc0c0c073985" {
		t.Fatalf("Patch() tenant context = %q, want 01890f8e-7b6d-7cc0-88c4-dc0c0c073985", tenantID)
	}
}

func TestParseRequiredPatchFieldsQueryRequiresFieldValues(t *testing.T) {
	req := httptest.NewRequest(http.MethodPatch, "/items", nil)
	_, err := ParseRequiredPatchFieldsQuery(req, "patch_fields", func(raw string) (tenantGuardedTestField, bool) {
		return tenantGuardedTestField(raw), true
	})
	if err == nil || !strings.Contains(err.Error(), "patch_fields is required") {
		t.Fatalf("ParseRequiredPatchFieldsQuery() err = %v", err)
	}
}

func mustTenantGuardedHandler(t *testing.T, service *tenantGuardedService, guard *tenantGuardedAccessGuard) *TenantGuardedListCRUDHandler[
	tenantGuardedEntity,
	tenantGuardedTestField,
	tenantGuardedCreateRequest,
	tenantGuardedUpdateRequest,
	tenantGuardedPatchRequest,
	tenantGuardedResponse,
] {
	t.Helper()
	handler, err := NewTenantGuardedListCRUDHandler(TenantGuardedListCRUDHandlerConfig[
		tenantGuardedEntity,
		tenantGuardedTestField,
		tenantGuardedCreateRequest,
		tenantGuardedUpdateRequest,
		tenantGuardedPatchRequest,
		tenantGuardedResponse,
	]{
		Service: service,
		Guard:   guard,
		Table:   "items",
		HTTP: DomainHTTPConfig[tenantGuardedTestField, tenantGuardedResponse]{
			ResourceDefinition: tenantGuardedResourceDefinition(),
			RootFields: map[string]tenantGuardedTestField{
				"id":   "id",
				"name": "name",
			},
			PatchFields: map[string]tenantGuardedTestField{
				"name": "name",
			},
			FilterFields: []tenantGuardedTestField{"id", "name"},
			ListResponse: func(items []tenantGuardedResponse, q query.Query[tenantGuardedTestField]) any {
				return items
			},
		},
	})
	if err != nil {
		t.Fatalf("NewTenantGuardedListCRUDHandler() error = %v", err)
	}
	return handler
}

func tenantGuardedResourceDefinition() basemetadata.ResourceDefinition {
	return basemetadata.ResourceDefinition{
		Name:       "Item",
		TableName:  "items",
		PrimaryKey: "id",
		Fields: map[string]basemetadata.FieldDefinition{
			"id": {
				Name:         "ID",
				JSONName:     "id",
				DBColumn:     "id",
				DataType:     basemetadata.STRING,
				Responseable: true,
				Selectable:   true,
			},
			"name": {
				Name:         "Name",
				JSONName:     "name",
				DBColumn:     "name",
				DataType:     basemetadata.STRING,
				Requestable:  true,
				Responseable: true,
				Creatable:    true,
				Updatable:    true,
				Patchable:    true,
				Filterable:   true,
				Sortable:     true,
				Selectable:   true,
			},
		},
		Relationships: map[string]basemetadata.RelationshipDefinition{},
		AllowedPaths:  map[string]basemetadata.PathDefinition{},
	}
}

func TestNewTenantGuardedListCRUDHandlerListUsesSubjectScopedService(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := &tenantGuardedService{}
	guard := &tenantGuardedAccessGuard{}
	handler := mustTenantGuardedHandler(t, service, guard)

	req := httptest.NewRequest(http.MethodGet, "/items?limit=10", nil)
	req = req.WithContext(mirrorLocalClaims(mirrorTenantID(context.Background(), "01890f8e-7b6d-7cc0-88c4-dc0c0c073986"), &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-list"},
	}))
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = req

	handler.List(c)

	if rec.Code != http.StatusOK {
		t.Fatalf("List() status = %d, want %d", rec.Code, http.StatusOK)
	}
	if service.listUser != "user-list" || service.listTenant != "01890f8e-7b6d-7cc0-88c4-dc0c0c073986" {
		t.Fatalf("ListByUser() = user %q tenant %q", service.listUser, service.listTenant)
	}
	var payload []tenantGuardedResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("List() decode error = %v", err)
	}
	if len(payload) != 1 || payload[0].Name != "visible" {
		t.Fatalf("List() payload = %#v", payload)
	}
}
