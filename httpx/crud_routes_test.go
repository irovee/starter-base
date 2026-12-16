package httpx

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/repository"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRegisterCRUDRoutesRegistersOptionalHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/v1")
	RegisterCRUDRoutes(group, "/items", CRUDHandlers[struct{}]{
		Create: func(struct{}) gin.HandlerFunc {
			return func(c *gin.Context) { c.Status(http.StatusCreated) }
		},
		List: func(struct{}) gin.HandlerFunc {
			return func(c *gin.Context) { c.Status(http.StatusOK) }
		},
		Patch: func(struct{}) gin.HandlerFunc {
			return func(c *gin.Context) { c.Status(http.StatusNoContent) }
		},
	}, CRUDRouteMiddlewares{})

	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{method: http.MethodPost, path: "/v1/items", want: http.StatusCreated},
		{method: http.MethodGet, path: "/v1/items", want: http.StatusOK},
		{method: http.MethodPatch, path: "/v1/items/1", want: http.StatusNoContent},
		{method: http.MethodPut, path: "/v1/items/1", want: http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, nil)
		router.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("%s %s status = %d want %d", tc.method, tc.path, rec.Code, tc.want)
		}
	}
}

func TestRegisterCRUDRoutesAppliesPerOperationMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/v1")
	RegisterCRUDRoutes(group, "/items", CRUDHandlers[struct{}]{
		Create: func(struct{}) gin.HandlerFunc {
			return func(c *gin.Context) { c.Status(http.StatusCreated) }
		},
		List: func(struct{}) gin.HandlerFunc {
			return func(c *gin.Context) { c.Status(http.StatusOK) }
		},
	}, CRUDRouteMiddlewares{
		Create: func(next gin.HandlerFunc) gin.HandlerFunc {
			return func(c *gin.Context) {
				c.Header("X-Create-Middleware", "on")
				next(c)
			}
		},
		List: func(next gin.HandlerFunc) gin.HandlerFunc {
			return func(c *gin.Context) {
				c.AbortWithStatus(http.StatusForbidden)
			}
		},
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST status = %d want %d", rec.Code, http.StatusCreated)
	}
	if rec.Header().Get("X-Create-Middleware") != "on" {
		t.Fatalf("create middleware did not run")
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("GET status = %d want %d", rec.Code, http.StatusForbidden)
	}
}

func TestRegisterCRUDRouteBindingsRegistersMixedCRUDSurfaces(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/v1")

	RegisterCRUDRouteBindings(group,
		CRUDRouteBinding{
			Path:     "/items",
			Handlers: AdaptCRUDHandler(specCheckedTestCRUDHandler{}),
		},
		CRUDRouteBinding{
			Path:     "/logs",
			Handlers: AdaptCRUDHandlerNoUpdate(specCheckedNoUpdateHandler{}),
		},
		CRUDRouteBinding{
			Path:     "/noop",
			Handlers: AdaptCRUDHandler(nil),
		},
	)

	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{method: http.MethodPut, path: "/v1/items/1", want: http.StatusOK},
		{method: http.MethodPut, path: "/v1/logs/1", want: http.StatusNotFound},
		{method: http.MethodPatch, path: "/v1/logs/1", want: http.StatusOK},
		{method: http.MethodGet, path: "/v1/noop", want: http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, nil)
		router.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("%s %s status = %d want %d", tc.method, tc.path, rec.Code, tc.want)
		}
	}
}

func TestOverrideCRUDRouteReplacesBoundOperation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/v1")

	RegisterCRUDRouteBindings(group, CRUDRouteBinding{
		Path: "/items",
		Handlers: CRUDHandlers[struct{}]{
			Create: func(struct{}) gin.HandlerFunc {
				return func(c *gin.Context) { c.Status(http.StatusCreated) }
			},
			List: func(struct{}) gin.HandlerFunc {
				return func(c *gin.Context) { c.Status(http.StatusOK) }
			},
		},
		Middlewares: CRUDRouteMiddlewares{
			Create: OverrideCRUDRoute(func(c *gin.Context) { c.Status(http.StatusForbidden) }),
		},
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /v1/items status = %d want %d", rec.Code, http.StatusForbidden)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/items status = %d want %d", rec.Code, http.StatusOK)
	}
}

func TestRegisterSpecCheckedCRUDRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/v1")
	called := false
	db := openSpecCheckedDryRunDB(t)

	err := RegisterSpecCheckedCRUDRoutes[specCheckedTestEntity, string, specCheckedTestField, specCheckedTestRepository](group, repository.NewSpecDatabase(db), SpecCheckedCRUDRouteConfig[specCheckedTestEntity, string, specCheckedTestField, specCheckedTestRepository]{
		Path: "/items",
		Spec: specCheckedTestRepositorySpec,
		NewHandler: func(repo specCheckedTestRepository) (CRUDHandler, error) {
			called = repo != nil
			return specCheckedTestCRUDHandler{}, nil
		},
	})
	if err != nil {
		t.Fatalf("RegisterSpecCheckedCRUDRoutes() error = %v", err)
	}
	if !called {
		t.Fatal("expected handler constructor to receive the spec-backed repository")
	}
	if got := len(router.Routes()); got != 6 {
		t.Fatalf("registered route count = %d want 6", got)
	}
}

func TestRegisterSpecCheckedCRUDRoutesRejectsMismatchedRepositoryType(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/v1")
	db := openSpecCheckedDryRunDB(t)

	err := RegisterSpecCheckedCRUDRoutes[specCheckedTestEntity, string, specCheckedTestField, interface{ MissingMethod() }](group, repository.NewSpecDatabase(db), SpecCheckedCRUDRouteConfig[specCheckedTestEntity, string, specCheckedTestField, interface{ MissingMethod() }]{
		Path: "/items",
		Spec: specCheckedTestRepositorySpec,
		NewHandler: func(interface{ MissingMethod() }) (CRUDHandler, error) {
			t.Fatal("unexpected constructor call")
			return specCheckedTestCRUDHandler{}, nil
		},
	})
	if err == nil {
		t.Fatal("expected mismatched repository type error")
	}
	if !strings.Contains(err.Error(), "does not implement requested repository type") {
		t.Fatalf("unexpected error = %v", err)
	}
}

func TestBuildCRUDRoutesEmitsStandardRouteSecurity(t *testing.T) {
	routes := BuildCRUDRoutes(CRUDRouteConfig[struct{}]{
		Tag:      "documents",
		BasePath: "/v1/documents",
		Handlers: CRUDHandlers[struct{}]{
			Create:  func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			List:    func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			GetByID: func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			Update:  func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			Patch:   func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
			Delete:  func(struct{}) gin.HandlerFunc { return func(*gin.Context) {} },
		},
		DocBuilder: RouteDocBuilder{ResponseImport: "github.com/gin-gonic/gin"},
		Security: CRUDRouteSecurityConfig{
			Module:   "example",
			Resource: "document",
		},
	})
	if got := routes[0].Security.Permission; got != "example.document.write" {
		t.Fatalf("create permission = %q", got)
	}
	if got := routes[1].Security.Permission; got != "example.document.read" {
		t.Fatalf("list permission = %q", got)
	}
	if got := routes[len(routes)-1].Security.Permission; got != "example.document.delete" {
		t.Fatalf("delete permission = %q", got)
	}
}

func TestStandardCRUDRouteMiddlewaresRequireMatchingPermission(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/v1")
	RegisterCRUDRoutes(group, "/documents", CRUDHandlers[struct{}]{
		Create: func(struct{}) gin.HandlerFunc {
			return func(c *gin.Context) { c.Status(http.StatusCreated) }
		},
		List: func(struct{}) gin.HandlerFunc {
			return func(c *gin.Context) { c.Status(http.StatusOK) }
		},
		Delete: func(struct{}) gin.HandlerFunc {
			return func(c *gin.Context) { c.Status(http.StatusNoContent) }
		},
	}, StandardCRUDRouteMiddlewares("example", "document"))

	req := httptest.NewRequest(http.MethodPost, "/v1/documents", nil)
	req = req.WithContext(mirrorLocalClaims(context.Background(), &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
		Permissions:      []string{"example.document.write"},
	}))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST status = %d want %d", rec.Code, http.StatusCreated)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/documents", nil)
	req = req.WithContext(mirrorLocalClaims(context.Background(), &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
		Permissions:      []string{"example.document.write"},
	}))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("GET status = %d want %d", rec.Code, http.StatusForbidden)
	}
}

func TestStandardCRUDRouteMiddlewaresAllowSatisfiedUpstreamPermission(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		MarkPermissionSatisfied(c)
		c.Next()
	})
	group := router.Group("/v1")
	RegisterCRUDRoutes(group, "/documents", CRUDHandlers[struct{}]{
		List: func(struct{}) gin.HandlerFunc {
			return func(c *gin.Context) { c.Status(http.StatusOK) }
		},
	}, StandardCRUDRouteMiddlewares("example", "document"))

	req := httptest.NewRequest(http.MethodGet, "/v1/documents", nil)
	req = req.WithContext(mirrorLocalClaims(context.Background(), &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
	}))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d body=%s, want %d", rec.Code, rec.Body.String(), http.StatusOK)
	}
}

func TestExactStandardCRUDRouteMiddlewaresRejectWildcardAndUpstreamBypass(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		MarkPermissionSatisfied(c)
		c.Next()
	})
	RegisterCRUDRoutes(router.Group("/v1"), "/milestones", CRUDHandlers[struct{}]{
		GetByID: func(struct{}) gin.HandlerFunc {
			return func(c *gin.Context) { c.Status(http.StatusOK) }
		},
	}, ExactStandardCRUDRouteMiddlewares("project", "milestone"))

	for name, granted := range map[string][]string{
		"missing":            nil,
		"namespace wildcard": {"project.*"},
		"resource wildcard":  {"project.milestone.*"},
		"mixed wildcards":    {"project.*", "project.milestone.*"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/v1/milestones/one", nil)
		req = req.WithContext(mirrorLocalClaims(context.Background(), &Claims{
			RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
			Permissions:      granted,
		}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s status = %d body=%s, want %d", name, rec.Code, rec.Body.String(), http.StatusForbidden)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/milestones/one", nil)
	req = req.WithContext(mirrorLocalClaims(context.Background(), &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
		Permissions:      []string{"project.milestone.read"},
	}))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("exact permission status = %d body=%s, want %d", rec.Code, rec.Body.String(), http.StatusOK)
	}
}

func TestExactReadStandardCRUDRouteMiddlewaresRequireExactReadOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterCRUDRoutes(router.Group("/v1"), "/skills", CRUDHandlers[struct{}]{
		List:   func(struct{}) gin.HandlerFunc { return func(c *gin.Context) { c.Status(http.StatusOK) } },
		Create: func(struct{}) gin.HandlerFunc { return func(c *gin.Context) { c.Status(http.StatusCreated) } },
	}, ExactReadStandardCRUDRouteMiddlewares("hr", "skill"))

	for name, granted := range map[string][]string{
		"namespace wildcard": {"hr.*"},
		"resource wildcard":  {"hr.skill.*"},
		"mixed wildcards":    {"hr.*", "hr.skill.*"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/v1/skills", nil)
		req = req.WithContext(mirrorLocalClaims(context.Background(), &Claims{
			RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
			Permissions:      granted,
		}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s GET status = %d body=%s, want %d", name, rec.Code, rec.Body.String(), http.StatusForbidden)
		}
	}

	exactRead := httptest.NewRequest(http.MethodGet, "/v1/skills", nil)
	exactRead = exactRead.WithContext(mirrorLocalClaims(context.Background(), &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
		Permissions:      []string{"hr.skill.read"},
	}))
	exactReadRecorder := httptest.NewRecorder()
	router.ServeHTTP(exactReadRecorder, exactRead)
	if exactReadRecorder.Code != http.StatusOK {
		t.Fatalf("exact GET status = %d body=%s, want %d", exactReadRecorder.Code, exactReadRecorder.Body.String(), http.StatusOK)
	}

	compatibilityWrite := httptest.NewRequest(http.MethodPost, "/v1/skills", nil)
	compatibilityWrite = compatibilityWrite.WithContext(mirrorLocalClaims(context.Background(), &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
		Permissions:      []string{"hr.skill.*"},
	}))
	compatibilityWriteRecorder := httptest.NewRecorder()
	router.ServeHTTP(compatibilityWriteRecorder, compatibilityWrite)
	if compatibilityWriteRecorder.Code != http.StatusCreated {
		t.Fatalf("compatibility POST status = %d body=%s, want %d", compatibilityWriteRecorder.Code, compatibilityWriteRecorder.Body.String(), http.StatusCreated)
	}
}

func TestRegisterCRUDRoutesRejectsUndeclaredTenantQueryFormAndPath(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handlers := CRUDHandlers[struct{}]{
		List: func(struct{}) gin.HandlerFunc { return func(c *gin.Context) { c.Status(http.StatusOK) } },
	}
	RegisterCRUDRoutes(router, "/items", handlers, CRUDRouteMiddlewares{})
	RegisterCRUDRoutes(router, "/scoped/:tenant_id/items", handlers, CRUDRouteMiddlewares{})

	form := httptest.NewRequest(http.MethodGet, "/items", strings.NewReader("tenant_id=untrusted"))
	form.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for name, req := range map[string]*http.Request{
		"query": httptest.NewRequest(http.MethodGet, "/items?tenant_id=untrusted", nil),
		"form":  form,
		"path":  httptest.NewRequest(http.MethodGet, "/scoped/untrusted/items", nil),
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "tenant.request_source_forbidden") {
			t.Fatalf("%s status=%d body=%s, want tenant boundary denial", name, rec.Code, rec.Body.String())
		}
	}

	oversized := httptest.NewRequest(http.MethodGet, "/items", strings.NewReader("padding="+strings.Repeat("x", 1<<20)+"&tenant_id=untrusted"))
	oversized.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, oversized)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "request.body_too_large") {
		t.Fatalf("oversized form status=%d body=%s, want fail-closed size denial", rec.Code, rec.Body.String())
	}
}

func TestAdaptCRUDHandlerVariants(t *testing.T) {
	t.Run("read only", func(t *testing.T) {
		handlers := AdaptCRUDHandlerReadOnly(specCheckedCreateListGetHandler{})
		if handlers.List == nil || handlers.GetByID == nil {
			t.Fatal("expected read-only adapter to expose list/get")
		}
		if handlers.Create != nil || handlers.Update != nil || handlers.Patch != nil || handlers.Delete != nil || handlers.Archive != nil || handlers.Restore != nil {
			t.Fatal("expected read-only adapter to omit all mutation and lifecycle operations")
		}
	})

	t.Run("no delete", func(t *testing.T) {
		handlers := AdaptCRUDHandlerNoDelete(specCheckedNoDeleteHandler{})
		if handlers.Create == nil || handlers.List == nil || handlers.GetByID == nil || handlers.Update == nil || handlers.Patch == nil {
			t.Fatal("expected no-delete adapter to expose create/list/get/update/patch")
		}
		if handlers.Delete != nil {
			t.Fatal("expected no-delete adapter to omit delete")
		}
	})

	t.Run("no update", func(t *testing.T) {
		handlers := AdaptCRUDHandlerNoUpdate(specCheckedNoUpdateHandler{})
		if handlers.Create == nil || handlers.List == nil || handlers.GetByID == nil || handlers.Patch == nil || handlers.Delete == nil {
			t.Fatal("expected no-update adapter to expose create/list/get/patch/delete")
		}
		if handlers.Update != nil {
			t.Fatal("expected no-update adapter to omit update")
		}
	})

	t.Run("create list get", func(t *testing.T) {
		handlers := AdaptCRUDHandlerCreateListGetByID(specCheckedCreateListGetHandler{})
		if handlers.Create == nil || handlers.List == nil || handlers.GetByID == nil {
			t.Fatal("expected create-list-get adapter to expose create/list/get")
		}
		if handlers.Update != nil || handlers.Patch != nil || handlers.Delete != nil {
			t.Fatal("expected create-list-get adapter to omit update/patch/delete")
		}
	})
}

type specCheckedTestField string

type specCheckedTestEntity struct {
	ID        string    `gorm:"column:id;primaryKey"`
	Name      string    `gorm:"column:name"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

type specCheckedTestRepository interface {
	repository.BaseRepositoryPort[specCheckedTestEntity, string, specCheckedTestField]
}

type specCheckedTestCRUDHandler struct{}

func (specCheckedTestCRUDHandler) Create(c *gin.Context)  { c.Status(http.StatusCreated) }
func (specCheckedTestCRUDHandler) List(c *gin.Context)    { c.Status(http.StatusOK) }
func (specCheckedTestCRUDHandler) GetByID(c *gin.Context) { c.Status(http.StatusOK) }
func (specCheckedTestCRUDHandler) Update(c *gin.Context)  { c.Status(http.StatusOK) }
func (specCheckedTestCRUDHandler) Patch(c *gin.Context)   { c.Status(http.StatusOK) }
func (specCheckedTestCRUDHandler) Delete(c *gin.Context)  { c.Status(http.StatusNoContent) }

type specCheckedNoDeleteHandler struct{}

func (specCheckedNoDeleteHandler) Create(c *gin.Context)  { c.Status(http.StatusCreated) }
func (specCheckedNoDeleteHandler) List(c *gin.Context)    { c.Status(http.StatusOK) }
func (specCheckedNoDeleteHandler) GetByID(c *gin.Context) { c.Status(http.StatusOK) }
func (specCheckedNoDeleteHandler) Update(c *gin.Context)  { c.Status(http.StatusOK) }
func (specCheckedNoDeleteHandler) Patch(c *gin.Context)   { c.Status(http.StatusOK) }

type specCheckedNoUpdateHandler struct{}

func (specCheckedNoUpdateHandler) Create(c *gin.Context)  { c.Status(http.StatusCreated) }
func (specCheckedNoUpdateHandler) List(c *gin.Context)    { c.Status(http.StatusOK) }
func (specCheckedNoUpdateHandler) GetByID(c *gin.Context) { c.Status(http.StatusOK) }
func (specCheckedNoUpdateHandler) Patch(c *gin.Context)   { c.Status(http.StatusOK) }
func (specCheckedNoUpdateHandler) Delete(c *gin.Context)  { c.Status(http.StatusNoContent) }

type specCheckedCreateListGetHandler struct{}

func (specCheckedCreateListGetHandler) Create(c *gin.Context)  { c.Status(http.StatusCreated) }
func (specCheckedCreateListGetHandler) List(c *gin.Context)    { c.Status(http.StatusOK) }
func (specCheckedCreateListGetHandler) GetByID(c *gin.Context) { c.Status(http.StatusOK) }

var specCheckedTestRepositorySpec = repository.Spec[specCheckedTestEntity, string, specCheckedTestField]{
	Model:    &specCheckedTestEntity{},
	Table:    "spec_checked_test_entities",
	IDColumn: "id",
	Fields: query.FieldResolverFunc[specCheckedTestField](func(field specCheckedTestField) string {
		return string(field)
	}),
	DefaultSort: []query.Sort[specCheckedTestField]{
		{Field: specCheckedTestField("created_at"), Desc: true},
		{Field: specCheckedTestField("id"), Desc: true},
	},
}

func openSpecCheckedDryRunDB(t *testing.T) *gorm.DB {
	t.Helper()
	specCheckedDriverOnce.Do(func() {
		sql.Register("httpx_spec_checked_test", specCheckedDriver{})
	})
	sqlDB, err := sql.Open("httpx_spec_checked_test", "")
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

type specCheckedDriver struct{}

var specCheckedDriverOnce sync.Once

func (specCheckedDriver) Open(string) (driver.Conn, error) {
	return specCheckedConn{}, nil
}

type specCheckedConn struct{}

func (specCheckedConn) Prepare(string) (driver.Stmt, error) { return specCheckedStmt{}, nil }
func (specCheckedConn) Close() error                        { return nil }
func (specCheckedConn) Begin() (driver.Tx, error)           { return specCheckedTx{}, nil }

type specCheckedStmt struct{}

func (specCheckedStmt) Close() error                               { return nil }
func (specCheckedStmt) NumInput() int                              { return -1 }
func (specCheckedStmt) Exec([]driver.Value) (driver.Result, error) { return specCheckedResult(0), nil }
func (specCheckedStmt) Query([]driver.Value) (driver.Rows, error)  { return specCheckedRows{}, nil }

type specCheckedTx struct{}

func (specCheckedTx) Commit() error   { return nil }
func (specCheckedTx) Rollback() error { return nil }

type specCheckedResult int64

func (r specCheckedResult) LastInsertId() (int64, error) { return int64(r), nil }
func (r specCheckedResult) RowsAffected() (int64, error) { return int64(r), nil }

type specCheckedRows struct{}

func (specCheckedRows) Columns() []string         { return nil }
func (specCheckedRows) Close() error              { return nil }
func (specCheckedRows) Next([]driver.Value) error { return driver.ErrBadConn }
