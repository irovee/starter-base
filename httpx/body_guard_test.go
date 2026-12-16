package httpx

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

func TestForbiddenJSONFieldInBodyFindsFieldAndRestoresBody(t *testing.T) {
	c := bodyGuardContext(`{"tenant_id":"t1","name":"demo"}`)

	field, found, err := ForbiddenJSONFieldInBody(c, "tenant_id", "actor_id")
	if err != nil {
		t.Fatalf("ForbiddenJSONFieldInBody() error = %v", err)
	}
	if !found || field != "tenant_id" {
		t.Fatalf("field/found = %q/%v, want tenant_id/true", field, found)
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		t.Fatalf("ReadAll restored body: %v", err)
	}
	if string(raw) != `{"tenant_id":"t1","name":"demo"}` {
		t.Fatalf("restored body = %q", string(raw))
	}
}

func TestForbiddenJSONFieldInBodyIgnoresInvalidJSON(t *testing.T) {
	c := bodyGuardContext(`{"tenant_id":`)

	field, found, err := ForbiddenJSONFieldInBody(c, "tenant_id")
	if err != nil {
		t.Fatalf("ForbiddenJSONFieldInBody() error = %v", err)
	}
	if found || field != "" {
		t.Fatalf("field/found = %q/%v, want empty/false", field, found)
	}
}

func TestRejectForbiddenJSONFieldsWritesConfiguredValidationError(t *testing.T) {
	c := bodyGuardContext(`{"tenant_id":"t1","name":"demo"}`)

	ok := RejectForbiddenJSONFields(c, ForbiddenBodyFieldPolicy{
		InvalidBodyCode: "validation.failed",
		InvalidBodyMessage: func(err error) string {
			return err.Error()
		},
		ForbiddenCode: "validation.protected_field",
		ForbiddenMessage: func(field string) string {
			return "protected field " + field + " is not allowed"
		},
	}, "tenant_id")
	if ok {
		t.Fatal("expected forbidden field rejection")
	}
}

func TestRejectForbiddenJSONFieldsWritesConfiguredConflictError(t *testing.T) {
	c := bodyGuardContext(`{"reserved":1}`)

	ok := RejectForbiddenJSONFields(c, ForbiddenBodyFieldPolicy{
		InvalidBodyCode: "invalid_request_body",
		ForbiddenKind:   baseerrors.KindConflict,
		ForbiddenCode:   "inventory_level_direct_quantity_forbidden",
		ForbiddenMessage: func(field string) string {
			return "inventory_levels." + field + " must be changed through inventory reservation commands"
		},
	}, "reserved", "committed")
	if ok {
		t.Fatal("expected forbidden field rejection")
	}
}

func TestRejectProtectedMutationJSONFieldsRejectsTenantID(t *testing.T) {
	c := bodyGuardContext(`{"name":"demo","tenant_id":"client-tenant"}`)

	ok := RejectProtectedMutationJSONFields(c)
	if ok {
		t.Fatal("expected protected mutation field rejection")
	}
}

func bodyGuardContext(body string) *gin.Context {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c
}
