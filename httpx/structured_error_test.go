package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestWriteStructuredErrorWritesRequestID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	c.Request = req.WithContext(WithRequestID(req.Context(), "req-123"))

	WriteStructuredError(c, http.StatusBadRequest, "domain.invalid", "invalid request", nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
	var body StructuredErrorEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Error.Code != "domain.invalid" || body.Error.RequestID != "req-123" {
		t.Fatalf("body = %+v", body)
	}
	if !c.IsAborted() {
		t.Fatal("context should be aborted")
	}
}
