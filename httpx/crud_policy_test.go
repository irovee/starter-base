package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

func TestDisabledCRUDWriteReturnsConflictEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestIDGin())
	router.POST("/orders", DisabledCRUDWrite("order_generated_write_disabled", "generated order writes are disabled in M1"))

	req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(`{}`))
	req.Header.Set(HeaderRequestID, "req-1")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"order_generated_write_disabled"`) {
		t.Fatalf("response body missing accepted error code: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"request_id":"req-1"`) {
		t.Fatalf("response body missing request id: %s", rec.Body.String())
	}
}

func TestRejectForbiddenPatchFieldsRejectsReservedAndCommitted(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "reserved", body: `{"reserved":1}`},
		{name: "committed", body: `{"committed":1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.PATCH("/inventory-levels/:id", RejectForbiddenPatchFields(func(c *gin.Context) {
				c.Status(http.StatusNoContent)
			}, ForbiddenBodyFieldPolicy{
				InvalidBodyCode: "invalid_request_body",
				ForbiddenKind:   baseerrors.KindConflict,
				ForbiddenCode:   "inventory_level_direct_quantity_forbidden",
				ForbiddenMessage: func(field string) string {
					return "inventory_levels." + field + " must be changed through inventory reservation commands"
				},
			}, "reserved", "committed"))

			req := httptest.NewRequest(http.MethodPatch, "/inventory-levels/level-1", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()

			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusConflict {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusConflict, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"code":"inventory_level_direct_quantity_forbidden"`) {
				t.Fatalf("response body missing accepted error code: %s", rec.Body.String())
			}
		})
	}
}

func TestRejectForbiddenPatchFieldsAllowsOtherFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.PATCH("/inventory-levels/:id", RejectForbiddenPatchFields(func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	}, ForbiddenBodyFieldPolicy{
		InvalidBodyCode: "invalid_request_body",
		ForbiddenKind:   baseerrors.KindConflict,
		ForbiddenCode:   "inventory_level_direct_quantity_forbidden",
		ForbiddenMessage: func(field string) string {
			return "inventory_levels." + field + " must be changed through inventory reservation commands"
		},
	}, "reserved", "committed"))

	req := httptest.NewRequest(http.MethodPatch, "/inventory-levels/level-1", strings.NewReader(`{"incoming":3}`))
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
}
