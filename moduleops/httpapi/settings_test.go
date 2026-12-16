package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
)

type settingsStoreStub struct {
	values          map[string]moduleops.ScopedSettingValue
	expectedVersion int64
	conflict        bool
	deactivated     bool
}

func (store *settingsStoreStub) ListValues(_ context.Context, _, key string, _ moduleops.SettingSubject) ([]moduleops.ScopedSettingValue, error) {
	value, ok := store.values[key]
	if !ok {
		return nil, nil
	}
	return []moduleops.ScopedSettingValue{value}, nil
}

func (store *settingsStoreStub) UpsertValue(_ context.Context, _, key string, value moduleops.ScopedSettingValue, expectedVersion int64, _ string) (moduleops.ScopedSettingValue, error) {
	store.expectedVersion = expectedVersion
	if store.conflict {
		return moduleops.ScopedSettingValue{}, moduleops.ErrSettingVersionConflict
	}
	value.Version = expectedVersion + 1
	store.values[key] = value
	return value, nil
}

func (store *settingsStoreStub) DeactivateValue(_ context.Context, _, key string, _ moduleops.SettingScope, _ string, expectedVersion int64, _ string) error {
	store.expectedVersion = expectedVersion
	if store.conflict {
		return moduleops.ErrSettingVersionConflict
	}
	store.deactivated = true
	delete(store.values, key)
	return nil
}

func (store *settingsStoreStub) WithinSettingsTransaction(ctx context.Context, operation func(context.Context) error) error {
	return operation(ctx)
}

func TestSettingsRoutesUseClaimsTenantAndRedactSecretReferences(t *testing.T) {
	store := &settingsStoreStub{values: map[string]moduleops.ScopedSettingValue{
		"attendance.provider": {
			Scope: moduleops.SettingScopeTenant, ScopeID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f",
			SecretRef: "vault://attendance/device", Version: 4,
		},
	}}
	controller := testController(t, store, []moduleops.SettingDefinition{{
		Key: "attendance.provider", Type: moduleops.SettingTypeString, SecretReference: true,
		AllowedScopes: []moduleops.SettingScope{moduleops.SettingScopeTenant},
		Precedence:    []moduleops.SettingScope{moduleops.SettingScopeTenant},
		Presentation:  moduleops.SettingPresentation{Category: "Integrations", Label: "Provider", Control: moduleops.SettingControlSecretReference},
	}})
	router := testRouter(t, controller, "attendance.settings.read")

	request := httptest.NewRequest(http.MethodGet, "/v1/module-settings", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET status = %d body=%s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "vault://attendance/device") {
		t.Fatalf("GET exposed secret reference: %s", response.Body.String())
	}
	var payload SettingsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(payload.Settings) != 1 || payload.Settings[0].TenantOverride == nil || !payload.Settings[0].TenantOverride.Configured {
		t.Fatalf("unexpected response: %+v", payload)
	}
	if payload.Settings[0].Presentation.Label != "Provider" {
		t.Fatalf("presentation was not serialized: %+v", payload.Settings[0].Presentation)
	}
}

func TestSettingsPatchPassesExpectedVersionAndRejectsPayloadTenant(t *testing.T) {
	store := &settingsStoreStub{values: map[string]moduleops.ScopedSettingValue{
		"attendance.enabled": {
			Scope: moduleops.SettingScopeTenant, ScopeID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", Value: json.RawMessage(`false`), Version: 3,
		},
	}}
	controller := testController(t, store, []moduleops.SettingDefinition{{
		Key: "attendance.enabled", Type: moduleops.SettingTypeBoolean,
		AllowedScopes: []moduleops.SettingScope{moduleops.SettingScopeTenant},
		Precedence:    []moduleops.SettingScope{moduleops.SettingScopeTenant},
	}})
	router := testRouter(t, controller, "attendance.settings.write")

	body := `{"tenant_id":"foreign","changes":[{"key":"attendance.enabled","value":true,"expected_version":3}]}`
	request := httptest.NewRequest(http.MethodPatch, "/v1/module-settings", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("PATCH with tenant_id status = %d body=%s", response.Code, response.Body.String())
	}

	body = `{"changes":[{"key":"attendance.enabled","value":true,"expected_version":3}]}`
	request = httptest.NewRequest(http.MethodPatch, "/v1/module-settings", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("PATCH status = %d body=%s", response.Code, response.Body.String())
	}
	if store.expectedVersion != 3 {
		t.Fatalf("expected version = %d", store.expectedVersion)
	}
	if saved := store.values["attendance.enabled"]; saved.ScopeID != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f" {
		t.Fatalf("saved scope = %+v", saved)
	}
}

func TestSettingsRoutesRequireAuthenticationAndPermission(t *testing.T) {
	store := &settingsStoreStub{values: map[string]moduleops.ScopedSettingValue{}}
	controller := testController(t, store, booleanSettingDefinitions())

	request := httptest.NewRequest(http.MethodGet, "/v1/module-settings", nil)
	response := httptest.NewRecorder()
	testRouterWithClaims(t, controller, nil).ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET status = %d body=%s", response.Code, response.Body.String())
	}

	claims := &httpx.Claims{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1"}
	claims.Subject = "user-1"
	request = httptest.NewRequest(http.MethodGet, "/v1/module-settings", nil)
	response = httptest.NewRecorder()
	testRouterWithClaims(t, controller, claims).ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("unauthorized GET status = %d body=%s", response.Code, response.Body.String())
	}
}

func TestSettingsPatchReturnsVersionConflict(t *testing.T) {
	store := &settingsStoreStub{
		values:   map[string]moduleops.ScopedSettingValue{},
		conflict: true,
	}
	controller := testController(t, store, booleanSettingDefinitions())
	router := testRouter(t, controller, "attendance.settings.write")

	request := httptest.NewRequest(http.MethodPatch, "/v1/module-settings", strings.NewReader(`{"changes":[{"key":"attendance.enabled","value":true,"expected_version":2}]}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("conflicting PATCH status = %d body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "module_settings.version_conflict") {
		t.Fatalf("conflicting PATCH body = %s", response.Body.String())
	}
}

func TestSettingsPatchClearsTenantOverride(t *testing.T) {
	store := &settingsStoreStub{values: map[string]moduleops.ScopedSettingValue{
		"attendance.enabled": {
			Scope: moduleops.SettingScopeTenant, ScopeID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", Value: json.RawMessage(`true`), Version: 5,
		},
	}}
	controller := testController(t, store, booleanSettingDefinitions())
	router := testRouter(t, controller, "attendance.settings.write")

	request := httptest.NewRequest(http.MethodPatch, "/v1/module-settings", strings.NewReader(`{"changes":[{"key":"attendance.enabled","clear":true,"expected_version":5}]}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("clear PATCH status = %d body=%s", response.Code, response.Body.String())
	}
	if !store.deactivated || store.expectedVersion != 5 {
		t.Fatalf("clear state: deactivated=%v expectedVersion=%d", store.deactivated, store.expectedVersion)
	}
	if _, exists := store.values["attendance.enabled"]; exists {
		t.Fatal("clear PATCH retained tenant override")
	}
}

func booleanSettingDefinitions() []moduleops.SettingDefinition {
	return []moduleops.SettingDefinition{{
		Key: "attendance.enabled", Type: moduleops.SettingTypeBoolean,
		AllowedScopes: []moduleops.SettingScope{moduleops.SettingScopeTenant},
		Precedence:    []moduleops.SettingScope{moduleops.SettingScopeTenant},
	}}
}

func testController(t *testing.T, store *settingsStoreStub, definitions []moduleops.SettingDefinition) *Controller {
	t.Helper()
	reader, err := moduleops.NewSettingsReader("attendance", definitions, store)
	if err != nil {
		t.Fatalf("NewSettingsReader() error = %v", err)
	}
	manager, err := moduleops.NewSettingsManager("attendance", definitions, store)
	if err != nil {
		t.Fatalf("NewSettingsManager() error = %v", err)
	}
	return &Controller{module: "attendance", reader: reader, manager: manager}
}

func testRouter(t *testing.T, controller *Controller, granted string) *gin.Engine {
	t.Helper()
	permissions := []string(nil)
	if strings.TrimSpace(granted) != "" {
		permissions = []string{granted}
	}
	claims := &httpx.Claims{TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", Permissions: permissions}
	claims.Subject = "user-1"
	return testRouterWithClaims(t, controller, claims)
}

func testRouterWithClaims(t *testing.T, controller *Controller, claims *httpx.Claims) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	if claims != nil {
		router.Use(func(c *gin.Context) {
			ctx := httpx.WithClaims(c.Request.Context(), claims)
			if parsed, err := httpx.ParseTenantID(claims.TenantID); err == nil {
				ctx = httpx.WithTenantID(ctx, parsed)
			}
			c.Request = c.Request.WithContext(ctx)
			c.Next()
		})
	}
	if err := RegisterRoutes(router.Group("/v1"), controller); err != nil {
		t.Fatalf("RegisterRoutes() error = %v", err)
	}
	return router
}

func TestSettingsRoutesDeclareOwnedPermissions(t *testing.T) {
	routes := Routes("attendance")
	if len(routes) != 2 {
		t.Fatalf("route count = %d", len(routes))
	}
	want := map[string]bool{
		"attendance.settings.read":  false,
		"attendance.settings.write": false,
	}
	for _, route := range routes {
		if _, ok := want[string(route.Security.Permission)]; !ok {
			t.Fatalf("unexpected permission %q", route.Security.Permission)
		}
		want[string(route.Security.Permission)] = true
	}
	for permission, found := range want {
		if !found {
			t.Fatalf("permission %q not declared", permission)
		}
	}
}
