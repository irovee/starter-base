package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestBindStrictJSONRequestRejectsTenantBodyField(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"tenant_id":"t1","name":"Rahul"}`))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req

	var payload struct {
		Name string `json:"name" binding:"required"`
	}
	if BindStrictJSONRequest(c, &payload, map[string]string{"tenant_id": "tenant.body_tenant_forbidden"}) {
		t.Fatal("BindStrictJSONRequest accepted tenant_id")
	}
	if !strings.Contains(rec.Body.String(), `"code":"tenant.body_tenant_forbidden"`) {
		t.Fatalf("response body %s does not contain tenant code", rec.Body.String())
	}
}

func TestBindStrictJSONRequestMapsFieldValidationCodes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(`{"priority":"immediate"}`))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req

	var payload struct {
		Priority string `json:"priority" binding:"oneof=low medium high"`
	}
	if BindStrictJSONRequest(c, &payload, nil, map[string]string{"priority": "application.invalid_priority"}) {
		t.Fatal("BindStrictJSONRequest accepted invalid priority")
	}
	if !strings.Contains(rec.Body.String(), `"code":"application.invalid_priority"`) {
		t.Fatalf("response body %s does not contain field code", rec.Body.String())
	}
}
