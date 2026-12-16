package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	baseerrors "github.com/irovee/starter-base/errors"
)

func TestMatchExactRoutePermission(t *testing.T) {
	rules := []RoutePermission{
		{Method: http.MethodGet, Path: "/v1/items", Permission: "item.read"},
	}
	permission, ok := MatchExactRoutePermission(http.MethodGet, "/v1/items", rules)
	if !ok || permission != "item.read" {
		t.Fatalf("MatchExactRoutePermission() = %q, %v", permission, ok)
	}
}

func TestAppendReadWriteCRUDRoutePermissions(t *testing.T) {
	rules := AppendReadWriteCRUDRoutePermissions(nil, "/v1/items", "item.read", "item.write", ReadWriteCRUDRouteOptions{
		IncludePatch: true,
	})
	if len(rules) != 4 {
		t.Fatalf("len(rules) = %d, want 4", len(rules))
	}
	want := []RoutePermission{
		{Method: "POST", Path: "/v1/items", Permission: "item.write"},
		{Method: "GET", Path: "/v1/items", Permission: "item.read"},
		{Method: "GET", Path: "/v1/items/:id", Permission: "item.read"},
		{Method: "PATCH", Path: "/v1/items/:id", Permission: "item.write"},
	}
	for i, rule := range rules {
		if rule != want[i] {
			t.Fatalf("rules[%d] = %+v, want %+v", i, rule, want[i])
		}
	}
}

func TestAppendExactRoutePermission(t *testing.T) {
	rules := AppendExactRoutePermission(nil, http.MethodPost, "/v1/items/:id/activate", "item.activate")
	if len(rules) != 1 {
		t.Fatalf("len(rules) = %d, want 1", len(rules))
	}
	if rules[0] != (RoutePermission{Method: http.MethodPost, Path: "/v1/items/:id/activate", Permission: "item.activate"}) {
		t.Fatalf("rule = %+v", rules[0])
	}
}

func TestReadWritePermission(t *testing.T) {
	if got := ReadWritePermission(http.MethodGet, "item.read", "item.write"); got != "item.read" {
		t.Fatalf("GET permission = %q", got)
	}
	if got := ReadWritePermission(http.MethodPatch, "item.read", "item.write"); got != "item.write" {
		t.Fatalf("PATCH permission = %q", got)
	}
}

func TestPrefixReadWritePermissionRule(t *testing.T) {
	rule := PrefixReadWritePermissionRule([]string{"/v1/items", "/v1/other-items"}, "item.read", "item.write")
	if got, ok := rule.Match(http.MethodGet, "/v1/items/:id"); !ok || got != "item.read" {
		t.Fatalf("GET match = %q, %v", got, ok)
	}
	if got, ok := rule.Match(http.MethodPost, "/v1/other-items"); !ok || got != "item.write" {
		t.Fatalf("POST match = %q, %v", got, ok)
	}
	if _, ok := rule.Match(http.MethodGet, "/v1/unknown"); ok {
		t.Fatal("unexpected match")
	}
}

func TestPrefixSuffixPermissionRule(t *testing.T) {
	rule := PrefixSuffixPermissionRule([]string{"/v1/items/"}, []string{":publish", ":archive"}, "item.publish", http.MethodPost)
	if got, ok := rule.Match(http.MethodPost, "/v1/items/item-1:publish"); !ok || got != "item.publish" {
		t.Fatalf("POST match = %q, %v", got, ok)
	}
	if _, ok := rule.Match(http.MethodGet, "/v1/items/item-1:publish"); ok {
		t.Fatal("unexpected method match")
	}
}

func TestAppendExactReadWriteCRUDRouteRules(t *testing.T) {
	rules := AppendExactReadWriteCRUDRouteRules(nil, "/v1/items", 1, 2, ReadWriteCRUDRouteOptions{
		IncludePut:    true,
		IncludePatch:  true,
		IncludeDelete: true,
	})
	if len(rules) != 6 {
		t.Fatalf("len(rules) = %d, want 6", len(rules))
	}
	if rules[0].Method != http.MethodPost || rules[0].Path != "/v1/items" || rules[0].Value != 2 {
		t.Fatalf("unexpected create rule: %+v", rules[0])
	}
	if rules[5].Method != http.MethodDelete || rules[5].Path != "/v1/items/:id" || rules[5].Value != 2 {
		t.Fatalf("unexpected delete rule: %+v", rules[5])
	}
}

func TestAppendExactRouteRule(t *testing.T) {
	rules := AppendExactRouteRule(nil, http.MethodGet, "/v1/items/:id/audit", 42)
	if len(rules) != 1 {
		t.Fatalf("len(rules) = %d, want 1", len(rules))
	}
	if rules[0].Method != http.MethodGet || rules[0].Path != "/v1/items/:id/audit" || rules[0].Value != 42 {
		t.Fatalf("rule = %+v", rules[0])
	}
}

func TestMatchRouteRule(t *testing.T) {
	rules := []RouteRule[int]{
		{
			Match: func(method string, path string) (int, bool) {
				if method == http.MethodPatch && path == "/v1/items/:id" {
					return 99, true
				}
				return 0, false
			},
		},
	}
	value, ok := MatchRouteRule(http.MethodPatch, "/v1/items/:id", rules)
	if !ok || value != 99 {
		t.Fatalf("MatchRouteRule() = %v, %v", value, ok)
	}
}

func TestMatchExactRouteRule(t *testing.T) {
	rules := []ExactRouteRule[int]{
		{Method: http.MethodPost, Path: "/v1/items", Value: 42},
	}
	value, ok := MatchExactRouteRule(http.MethodPost, "/v1/items", rules)
	if !ok || value != 42 {
		t.Fatalf("MatchExactRouteRule() = %v, %v", value, ok)
	}
}

func TestRequireExactRoutePermissionSkipsUnmatchedRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequireExactRoutePermission(ExactRoutePermissionConfig{
		Rules: []RoutePermission{{Method: http.MethodGet, Path: "/v1/items", Permission: "item.read"}},
		Authorize: func(c *gin.Context, permission string) bool {
			t.Fatalf("Authorize called for unmatched route: %q", permission)
			return false
		},
	}))
	router.GET("/v1/other", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/other", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestRequireRouteRuleRequiresAuthorization(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequireRouteRule(RouteRuleConfig[int]{
		Rules: []RouteRule[int]{
			{
				Match: func(method string, path string) (int, bool) {
					if method == http.MethodGet && path == "/v1/items" {
						return 5, true
					}
					return 0, false
				},
			},
		},
		Authorize: func(c *gin.Context, value int) bool {
			if value != 5 {
				t.Fatalf("value = %d", value)
			}
			c.Status(http.StatusForbidden)
			return false
		},
	}))
	router.GET("/v1/items", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

func TestRequireRouteRuleMissingRouteRequiresHandling(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequireRouteRule(RouteRuleConfig[int]{
		Rules: []RouteRule[int]{
			{
				Match: func(method string, path string) (int, bool) {
					if method == http.MethodGet && path == "/v1/items" {
						return 5, true
					}
					return 0, false
				},
			},
		},
		WhenMissing: func(c *gin.Context) bool {
			c.Status(http.StatusForbidden)
			return false
		},
		Authorize: func(c *gin.Context, value int) bool {
			t.Fatalf("Authorize called for missing route")
			return false
		},
	}))
	router.GET("/v1/other", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/other", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

func TestRequireExactRouteRuleRequiresAuthorization(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequireExactRouteRule(ExactRouteRuleConfig[int]{
		Rules: []ExactRouteRule[int]{{Method: http.MethodGet, Path: "/v1/items", Value: 7}},
		Authorize: func(c *gin.Context, value int) bool {
			if value != 7 {
				t.Fatalf("value = %d", value)
			}
			c.Status(http.StatusForbidden)
			return false
		},
	}))
	router.GET("/v1/items", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

func TestRequireExactRoutePermissionRequiresAuthorization(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequireExactRoutePermission(ExactRoutePermissionConfig{
		Rules: []RoutePermission{{Method: http.MethodGet, Path: "/v1/items", Permission: "item.read"}},
		Authorize: func(c *gin.Context, permission string) bool {
			if permission != "item.read" {
				t.Fatalf("permission = %q", permission)
			}
			c.Status(http.StatusForbidden)
			return false
		},
	}))
	router.GET("/v1/items", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

func TestPermissionsFromContextOrHeaderPrefersContext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	req.Header.Set("X-Permissions", "item.read")
	req = req.WithContext(mirrorLocalClaims(req.Context(), &Claims{Permissions: []string{"item.write"}}))
	c.Request = req

	got := PermissionsFromContextOrHeader(c, "X-Permissions")
	if len(got) != 1 || got[0] != "item.write" {
		t.Fatalf("PermissionsFromContextOrHeader() = %#v", got)
	}
}

func TestRequireExactRoutePermissionListAllowsHeaderPermissionAndAdminOverride(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequireExactRoutePermissionList(ExactRoutePermissionListConfig{
		Rules: []RoutePermission{
			{Method: http.MethodGet, Path: "/v1/items", Permission: "item.read"},
		},
		HeaderName:       "X-Permissions",
		AdminPermissions: []string{"item.admin"},
	}))
	router.GET("/v1/items", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	req.Header.Set("X-Permissions", "item.read")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status with route permission = %d, want %d", rec.Code, http.StatusNoContent)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	req.Header.Set("X-Permissions", "item.admin")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status with admin override = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestRequireRoutePermissionListAllowsHeaderPermissionAndValidator(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequireRoutePermissionList(RoutePermissionListConfig{
		Rules: []RouteRule[string]{
			{
				Match: func(method string, path string) (string, bool) {
					if method == http.MethodGet && path == "/v1/items" {
						return "item.read", true
					}
					return "", false
				},
			},
		},
		HeaderName: "X-Permissions",
		Validate: func(c *gin.Context, required string) error {
			if required != "item.read" {
				t.Fatalf("required = %q", required)
			}
			if c.GetHeader("X-User-ID") == "" {
				return baseerrors.NewWithCode(baseerrors.KindUnauthorized, baseerrors.CodeAuthUnauthorized, "authenticated user is required", nil)
			}
			return nil
		},
	}))
	router.GET("/v1/items", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	req.Header.Set("X-Permissions", "item.read")
	req.Header.Set("X-User-ID", "user-1")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status with route permission = %d, want %d", rec.Code, http.StatusNoContent)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	req.Header.Set("X-Permissions", "item.read")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status with missing user = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestRequireExactRoutePermissionClaimsRunsValidator(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(mirrorLocalClaims(c.Request.Context(), &Claims{
			RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
			Permissions:      []string{"item.read"},
		}))
		c.Next()
	})
	router.Use(RequireExactRoutePermissionClaims(ExactRoutePermissionClaimsConfig[string]{
		Rules: []ExactRouteRule[string]{{Method: http.MethodGet, Path: "/v1/items", Value: "item.read"}},
		Permission: func(rule string) string {
			return rule
		},
		Validate: func(c *gin.Context, claims *Claims, rule string) error {
			if claims.Subject != "user-1" || rule != "item.read" {
				t.Fatalf("unexpected validator inputs: %#v %q", claims, rule)
			}
			return nil
		},
	}))
	router.GET("/v1/items", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestRequireExactRouteAnyPermissionRunsGrantedAndDeniedHooks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	denied := ""
	granted := ""
	router.Use(RequireExactRouteAnyPermission(ExactRouteAnyPermissionConfig[[]string]{
		Rules: []ExactRouteRule[[]string]{
			{Method: http.MethodGet, Path: "/v1/items", Value: []string{"item.read", "item.admin"}},
		},
		Permissions: func(rule []string) []string {
			return rule
		},
		HasPermission: func(c *gin.Context, permission string) bool {
			return permission == "item.admin"
		},
		OnGranted: func(c *gin.Context, permission string) {
			granted = permission
		},
		OnDenied: func(c *gin.Context, missing string) {
			denied = missing
			c.Status(http.StatusForbidden)
		},
	}))
	router.GET("/v1/items", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if granted != "item.admin" {
		t.Fatalf("granted permission = %q, want item.admin", granted)
	}
	if denied != "" {
		t.Fatalf("denied hook should not run, got %q", denied)
	}

	denied = ""
	granted = ""
	router = gin.New()
	router.Use(RequireExactRouteAnyPermission(ExactRouteAnyPermissionConfig[[]string]{
		Rules: []ExactRouteRule[[]string]{
			{Method: http.MethodGet, Path: "/v1/items", Value: []string{"item.read", "item.admin"}},
		},
		Permissions: func(rule []string) []string {
			return rule
		},
		HasPermission: func(c *gin.Context, permission string) bool {
			return false
		},
		OnDenied: func(c *gin.Context, missing string) {
			denied = missing
			c.Status(http.StatusForbidden)
		},
	}))
	router.GET("/v1/items", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if denied != "item.read|item.admin" {
		t.Fatalf("denied permission = %q, want item.read|item.admin", denied)
	}
}

func TestRequireRoutePermissionClaimsRunsValidator(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(mirrorLocalClaims(c.Request.Context(), &Claims{
			RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
			Permissions:      []string{"item.read"},
		}))
		c.Next()
	})
	router.Use(RequireRoutePermissionClaims(RoutePermissionClaimsConfig[string]{
		Rules: []RouteRule[string]{
			{
				Match: func(method string, path string) (string, bool) {
					if method == http.MethodGet && path == "/v1/items" {
						return "item.read", true
					}
					return "", false
				},
			},
		},
		Permission: func(rule string) string {
			return rule
		},
		Validate: func(c *gin.Context, claims *Claims, rule string) error {
			if claims.Subject != "user-1" || rule != "item.read" {
				t.Fatalf("unexpected validator inputs: %#v %q", claims, rule)
			}
			return nil
		},
	}))
	router.GET("/v1/items", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}
