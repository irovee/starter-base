package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

func TestResolveTrustedActorContextFromHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(DefaultTenantHeader, "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f")
	req.Header.Set(HeaderActorID, "user-1")
	req.Header.Set(HeaderActorType, "user")
	req.Header.Set(HeaderCallerModule, "education")
	req.Header.Set(HeaderPermissions, "perm.read,perm.write")
	req = req.WithContext(WithRequestID(req.Context(), "req-1"))
	c.Request = req

	trusted := ResolveTrustedActorContext(c)
	if trusted.TenantID.String() != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f" || trusted.ActorID != "user-1" || trusted.ActorType != "user" || trusted.CallerModule != "education" || trusted.RequestID != "req-1" {
		t.Fatalf("trusted = %#v", trusted)
	}
	if len(trusted.Permissions) != 2 || trusted.Permissions[1] != "perm.write" {
		t.Fatalf("permissions = %#v", trusted.Permissions)
	}
}

func TestResolveTrustedActorContextFallsBackToClaims(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(mirrorLocalClaims(req.Context(), &Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
		TenantID:         "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f",
		ClientID:         "client-1",
		Azp:              "education",
		Permissions:      []string{"perm.read"},
	}))
	c.Request = req

	trusted := ResolveTrustedActorContext(c)
	if trusted.TenantID.String() != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f" || trusted.ActorID != "user-1" || trusted.ActorType != "service" || trusted.CallerModule != "education" {
		t.Fatalf("trusted = %#v", trusted)
	}
	if len(trusted.Permissions) != 1 || trusted.Permissions[0] != "perm.read" {
		t.Fatalf("permissions = %#v", trusted.Permissions)
	}
}

func mustParseTenantID(v string) TenantID {
	id, err := ParseTenantID(v)
	if err != nil {
		panic(err)
	}
	return id
}

func TestWithTrustedActorContextRoundTrip(t *testing.T) {
	ctx := WithTrustedActorContext(httptest.NewRequest(http.MethodGet, "/", nil).Context(), TrustedActorContext{
		TenantID: mustParseTenantID("01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"),
		ActorID:  "user-1",
	})
	trusted, ok := TrustedActorContextFromContext(ctx)
	if !ok || trusted.ActorID != "user-1" {
		t.Fatalf("TrustedActorContextFromContext() = %#v, %v", trusted, ok)
	}
}

func TestSplitHeaderList(t *testing.T) {
	items := SplitHeaderList("perm.read, perm.write perm.admin")
	if len(items) != 3 || items[0] != "perm.read" || items[2] != "perm.admin" {
		t.Fatalf("SplitHeaderList() = %#v", items)
	}
}
