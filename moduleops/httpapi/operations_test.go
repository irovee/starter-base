package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/scope"
)

type operationsStoreStub struct {
	query   moduleops.OperationQuery
	command moduleops.OperationCommand
	calls   int
}

func (s *operationsStoreStub) ListOperations(_ context.Context, q moduleops.OperationQuery) ([]moduleops.JobSummary, error) {
	s.query = q
	s.calls++
	return []moduleops.JobSummary{}, nil
}
func (s *operationsStoreStub) ListOperationAttempts(_ context.Context, q moduleops.OperationQuery) ([]moduleops.JobAttempt, error) {
	s.query = q
	s.calls++
	return []moduleops.JobAttempt{}, nil
}
func (s *operationsStoreStub) InspectWorkerOwner(context.Context) ([]moduleops.WorkerOwner, error) {
	s.calls++
	return []moduleops.WorkerOwner{}, nil
}
func (s *operationsStoreStub) ExecuteOperation(_ context.Context, c moduleops.OperationCommand) (moduleops.OperationReceipt, error) {
	s.command = c
	s.calls++
	return moduleops.OperationReceipt{CommandID: c.ID}, nil
}
func operationRouter(t *testing.T, store *operationsStoreStub, grants ...string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	service, err := moduleops.NewOperationsService(store)
	if err != nil {
		t.Fatal(err)
	}
	controller, err := NewOperationsController("inventory", service, func() OperationsInventory { return OperationsInventory{Module: "inventory"} })
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		tenantID := httpx.MustParseTenantID("01890f8e-7b6d-7cc0-88c4-dc0c0c07398f")
		claims := &httpx.Claims{TenantID: tenantID.String(), Permissions: grants}
		claims.Subject = "operator"
		ctx := httpx.WithClaims(c.Request.Context(), claims)
		ctx = httpx.WithTenantID(ctx, tenantID)
		ctx = scope.WithID(ctx, tenantID.String())
		c.Request = c.Request.WithContext(ctx)
	})
	if err := RegisterOperationsRoutes(r.Group("/v1"), controller); err != nil {
		t.Fatal(err)
	}
	return r
}
func TestOperationsPermissionsAndTenantAuthority(t *testing.T) {
	for _, tc := range []struct {
		name, path, permission string
		status                 int
	}{
		{"read", "/jobs", "inventory.operations.read", 200},
		{"wildcard denied", "/jobs", "inventory.*", 403},
		{"health needs separate permission", "/workers", "inventory.operations.read", 403},
		{"health allowed", "/workers", "inventory.runtime.read", 200},
		{"tenant selector denied", "/jobs?tenant_id=other", "inventory.operations.read", 400},
		{"unknown query denied", "/jobs?unexpected=true", "inventory.operations.read", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &operationsStoreStub{}
			r := operationRouter(t, store, tc.permission)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/module-operations"+tc.path, nil))
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if tc.status != 200 && store.calls != 0 {
				t.Fatal("denied request reached persistence")
			}
			if store.query.TenantID != "" && store.query.TenantID != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f" {
				t.Fatal("wrong tenant")
			}
		})
	}
}
func TestOperationCommandRejectsInjectedAuthority(t *testing.T) {
	store := &operationsStoreStub{}
	r := operationRouter(t, store, "inventory.operations.execute")
	body := `{"command_id":"019946a0-935e-7b1b-bb40-3d7ab6351388","action":"pause","expected_revision":1,"reason":"maintenance","tenant_id":"injected"}`
	request := httptest.NewRequest(http.MethodPost, "/v1/module-operations/jobs/019946a0-935e-7b1b-bb40-3d7ab6351388/commands", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, request)
	if w.Code != 400 || store.calls != 0 {
		t.Fatalf("status=%d calls=%d body=%s", w.Code, store.calls, w.Body.String())
	}
}
