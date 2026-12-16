package httpx

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

func TestOAuthErrorStatusAndCodeUsesExplicitOAuthCode(t *testing.T) {
	status, code, description := OAuthErrorStatusAndCode(baseerrors.NewWithCode(baseerrors.KindUnauthorized, "oauth.invalid_client", "bad client", nil))
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", status, http.StatusUnauthorized)
	}
	if code != "invalid_client" {
		t.Fatalf("code = %q, want invalid_client", code)
	}
	if description != "bad client" {
		t.Fatalf("description = %q, want bad client", description)
	}
}

func TestWriteOAuthErrorLogsInternalCauseForServerError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodPost, "/oauth/token", nil)
	c.Request = req.WithContext(WithRequestID(req.Context(), "rid-oauth"))

	WriteOAuthError(c, baseerrors.NewWithCode(baseerrors.KindInternal, "jwt_key.active_key_required", "tenant RS256 signing requires an active jwt signing key", baseerrors.NewWithCode(baseerrors.KindInternal, "jwt_key.custody_failed", "decrypt signing key", nil)))

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
	var body OAuthErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Error != "server_error" || body.ErrorDescription != "server error" {
		t.Fatalf("body = %+v", body)
	}
	gotLog := logs.String()
	if !strings.Contains(gotLog, "http oauth error") || !strings.Contains(gotLog, "rid=rid-oauth") || !strings.Contains(gotLog, "decrypt signing key") {
		t.Fatalf("log did not include expected diagnostics: %s", gotLog)
	}
}

func TestWriteOAuthErrorWritesProtocolEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)

	WriteOAuthError(c, baseerrors.New(baseerrors.KindValidation, "missing grant_type", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
	var body OAuthErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Error != "invalid_request" || body.ErrorDescription != "missing grant_type" {
		t.Fatalf("body = %+v", body)
	}
}
