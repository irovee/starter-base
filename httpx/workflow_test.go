package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

func TestBindWorkflowJSONRejectsUnknownFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"Ada","extra":true}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var req struct {
		Name string `json:"name"`
	}
	if BindWorkflowJSON(c, &req) {
		t.Fatal("BindWorkflowJSON() = true, want false")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestRequireWorkflowJSONContentTypeRejectsNonJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"Ada"}`))
	c.Request.Header.Set("Content-Type", "text/plain")
	if RequireWorkflowJSONContentType(c) {
		t.Fatal("non-JSON workflow content type accepted")
	}
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status=%d want=%d body=%s", w.Code, http.StatusUnsupportedMediaType, w.Body.String())
	}
}

func TestBindWorkflowJSONErrorReturnsErrorWithoutWriting(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":`))
	c.Request.Header.Set("Content-Type", "application/json")

	var req struct {
		Name string `json:"name"`
	}
	if err := BindWorkflowJSONError(c, &req); err == nil {
		t.Fatal("BindWorkflowJSONError() err = nil, want error")
	}
	if w.Code != http.StatusOK || w.Body.Len() != 0 {
		t.Fatalf("recorder changed: status=%d body=%q", w.Code, w.Body.String())
	}
}

func TestBindWorkflowRequestWritesInvalidRequestShape(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":123}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var req struct {
		Name string `json:"name"`
	}
	if BindWorkflowRequest(c, &req) {
		t.Fatal("BindWorkflowRequest() = true, want false")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
	var body InvalidRequestResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Error != "invalid_request" || body.Message == "" {
		t.Fatalf("body = %+v, want invalid_request with message", body)
	}
}

func TestWriteOAuthErrorResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)

	WriteOAuthErrorResponse(c, http.StatusUnauthorized, "invalid_client", "client authentication failed")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
	var body OAuthErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Error != "invalid_client" || body.ErrorDescription != "client authentication failed" {
		t.Fatalf("body = %+v", body)
	}
}

func TestBindWorkflowJSONWithOAuthError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":`))
	c.Request.Header.Set("Content-Type", "application/json")

	var req struct {
		Name string `json:"name"`
	}
	if BindWorkflowJSONWithOAuthError(c, &req) {
		t.Fatal("BindWorkflowJSONWithOAuthError() = true, want false")
	}
	var body OAuthErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Error != "invalid_request" || body.ErrorDescription == "" {
		t.Fatalf("body = %+v, want OAuth invalid_request", body)
	}
}

func TestBindOptionalWorkflowJSONWithInvalidRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":`))
	c.Request.Header.Set("Content-Type", "application/json")

	var req struct {
		Name string `json:"name"`
	}
	if BindOptionalWorkflowJSONWithInvalidRequest(c, &req) {
		t.Fatal("BindOptionalWorkflowJSONWithInvalidRequest() = true, want false")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
	var body InvalidRequestResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Error != "invalid_request" || body.Message == "" {
		t.Fatalf("body = %+v, want invalid_request with message", body)
	}
}

func TestBindOptionalWorkflowJSONIgnoringErrorsPreservesCompatibility(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"reason":`))
	c.Request.Header.Set("Content-Type", "application/json")

	var req struct {
		Reason string `json:"reason"`
	}
	BindOptionalWorkflowJSONIgnoringErrors(c, &req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want untouched recorder status %d", w.Code, http.StatusOK)
	}
	if req.Reason != "" {
		t.Fatalf("Reason = %q, want zero value", req.Reason)
	}
}

func TestBindWorkflowJSONWithErrorCodePreservesBindMessage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":`))
	c.Request.Header.Set("Content-Type", "application/json")

	var req struct {
		Name string `json:"name"`
	}
	if BindWorkflowJSONWithErrorCode(c, &req, baseerrors.CodeValidationFailed) {
		t.Fatal("BindWorkflowJSONWithErrorCode() = true, want false")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Code != baseerrors.CodeValidationFailed {
		t.Fatalf("code = %q, want %q", body.Code, baseerrors.CodeValidationFailed)
	}
	if body.Message == "" {
		t.Fatalf("message should come from bind error, got %q", body.Message)
	}
}

func TestBindWorkflowRawJSONReturnsBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"Ada"}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var req struct {
		Name string `json:"name"`
	}
	raw, ok := BindWorkflowRawJSON(c, &req)
	if !ok {
		t.Fatal("BindWorkflowRawJSON() ok = false, want true")
	}
	if string(raw) != `{"name":"Ada"}` {
		t.Fatalf("raw = %q", string(raw))
	}
	if req.Name != "Ada" {
		t.Fatalf("Name = %q, want Ada", req.Name)
	}
}

func TestBindOptionalWorkflowJSONAllowsEmptyBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)

	var req struct {
		Name string `json:"name"`
	}
	if !BindOptionalWorkflowJSON(c, &req) {
		t.Fatal("BindOptionalWorkflowJSON() = false, want true")
	}
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want untouched recorder status %d", w.Code, http.StatusOK)
	}
}

func TestBindOptionalWorkflowJSONBindsNonEmptyBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"Ada"}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var req struct {
		Name string `json:"name"`
	}
	if !BindOptionalWorkflowJSON(c, &req) {
		t.Fatal("BindOptionalWorkflowJSON() = false, want true")
	}
	if req.Name != "Ada" {
		t.Fatalf("Name = %q, want Ada", req.Name)
	}
}

func TestBindOptionalWorkflowJSONWithCodeWritesStableCode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":`))
	c.Request.Header.Set("Content-Type", "application/json")

	var req struct {
		Name string `json:"name"`
	}
	if BindOptionalWorkflowJSONWithCode(c, &req, "workflow.invalid_payload", "invalid workflow payload") {
		t.Fatal("BindOptionalWorkflowJSONWithCode() = true, want false")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
	if !strings.Contains(w.Body.String(), "workflow.invalid_payload") {
		t.Fatalf("response should include stable code, got %s", w.Body.String())
	}
}

func TestWriteWorkflowResultWritesErrorOrPayload(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)

	WriteWorkflowResult(c, http.StatusCreated, gin.H{"ok": true}, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("success status = %d, want %d", w.Code, http.StatusCreated)
	}

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	WriteWorkflowResult(c, http.StatusCreated, nil, baseerrors.New(baseerrors.KindValidation, "invalid request", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("error status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}
