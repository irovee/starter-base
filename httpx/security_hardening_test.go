package httpx

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/irovee/starter-base/swaggerparams"
)

func TestBindWorkflowJSONRequiresApplicationJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/command", func(c *gin.Context) {
		var request struct {
			Name string `json:"name"`
		}
		if BindWorkflowJSON(c, &request) {
			c.Status(http.StatusNoContent)
		}
	})
	for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/command", strings.NewReader(`{"name":"safe"}`))
		request.Header.Set("Content-Type", contentType)
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("content type %q status = %d, want 415; body=%s", contentType, recorder.Code, recorder.Body.String())
		}
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/command", strings.NewReader(`{"name":"safe"}`))
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("JSON status = %d, want 204; body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestRegisterRoutesRejectsUndeclaredTenantRequestSources(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	routes := []RouteDef[struct{}]{{
		Name: "Command", Method: http.MethodPost, Path: "/commands",
		Handler: func(struct{}) gin.HandlerFunc { return func(c *gin.Context) { c.Status(http.StatusNoContent) } },
		Doc:     swaggerparams.RouteDoc{Tag: "security", Summary: "Command", ResponseType: "string"},
	}}
	if err := RegisterRoutes(router, struct{}{}, routes); err != nil {
		t.Fatal(err)
	}
	for name, request := range map[string]*http.Request{
		"query": httptest.NewRequest(http.MethodPost, "/commands?tenantId=untrusted", nil),
		"form": func() *http.Request {
			req := httptest.NewRequest(http.MethodPost, "/commands", bytes.NewBufferString("tenant_id=untrusted"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			return req
		}(),
	} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400; body=%s", name, recorder.Code, recorder.Body.String())
		}
	}
	pathRouter := gin.New()
	pathRouter.POST("/path-commands/:tenant_id", enforceRouteRequestBoundary(nil, func(c *gin.Context) { c.Status(http.StatusNoContent) }))
	pathRecorder := httptest.NewRecorder()
	pathRouter.ServeHTTP(pathRecorder, httptest.NewRequest(http.MethodPost, "/path-commands/untrusted", nil))
	if pathRecorder.Code != http.StatusBadRequest {
		t.Fatalf("path status = %d, want 400; body=%s", pathRecorder.Code, pathRecorder.Body.String())
	}
}

type recordingDenialHook struct{ evidence []AuthorizationDenialEvidence }

func (h *recordingDenialHook) RecordAuthorizationDenial(_ context.Context, evidence AuthorizationDenialEvidence) error {
	h.evidence = append(h.evidence, evidence)
	return nil
}

func TestAuthorizationDenialHookRecordsDataMinimizedAudienceAndPermissionEvidence(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := []byte("secret")
	hook := &recordingDenialHook{}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{RegisteredClaims: jwt.RegisteredClaims{
		Subject: "actor", Audience: jwt.ClaimStrings{"wrong"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}, TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"})
	raw, err := token.SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(RequestIDGin(), JWTAuth(JWTConfig{KeyFunc: HMACKeyFunc(secret), SigningMethods: []string{"HS256"}, Required: true, Audiences: []string{"payment"}, ExpirationRequired: true, AuthorizationDenialHook: hook}))
	router.GET("/protected/:id", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	request := httptest.NewRequest(http.MethodGet, "/protected/customer-secret?tenant_id=leak", nil)
	request.Header.Set("Authorization", "Bearer "+raw)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized || len(hook.evidence) != 1 {
		t.Fatalf("status=%d evidence=%+v", recorder.Code, hook.evidence)
	}
	evidence := hook.evidence[0]
	if evidence.Reason != "audience_not_accepted" || evidence.Route != "/protected/:id" || len(evidence.RequiredAudience) != 1 || evidence.RequiredAudience[0] != "payment" {
		t.Fatalf("unexpected evidence: %+v", evidence)
	}
	if strings.Contains(evidence.Route, "customer-secret") || strings.Contains(evidence.Route, "tenant") {
		t.Fatalf("evidence leaked request values: %+v", evidence)
	}

	permissionHook := &recordingDenialHook{}
	contextRecorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(contextRecorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/replay", nil)
	claims := &Claims{RegisteredClaims: jwt.RegisteredClaims{Subject: "actor"}}
	c.Request = c.Request.WithContext(mirrorLocalClaims(c.Request.Context(), claims))
	if _, ok := RequirePermissionClaims(c, PermissionClaimsPolicy{RequiredPermission: "base.recovery.execute", AuthorizationDenialHook: permissionHook}); ok {
		t.Fatal("missing permission accepted")
	}
	if len(permissionHook.evidence) != 1 || permissionHook.evidence[0].RequiredPermission != "base.recovery.execute" {
		t.Fatalf("permission evidence=%+v", permissionHook.evidence)
	}
}

func TestAuthorizationDenialHookCanBeBoundToRequestContextWithoutReplacingAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := []byte("secret")
	hook := &recordingDenialHook{}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{RegisteredClaims: jwt.RegisteredClaims{
		Subject: "service", Audience: jwt.ClaimStrings{"wrong"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}}).SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(WithAuthorizationDenialHook(c.Request.Context(), hook))
		c.Next()
	}, JWTAuth(JWTConfig{KeyFunc: HMACKeyFunc(secret), SigningMethods: []string{"HS256"}, Required: true, Audiences: []string{"inventory-api"}, ExpirationRequired: true}))
	router.POST("/protected", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	request := httptest.NewRequest(http.MethodPost, "/protected", nil)
	request.Header.Set("Authorization", "Bearer "+raw)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized || len(hook.evidence) != 1 || hook.evidence[0].Reason != "audience_not_accepted" {
		t.Fatalf("status=%d evidence=%+v", response.Code, hook.evidence)
	}
}
