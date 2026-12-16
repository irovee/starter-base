package httpx

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

func bindWorkflowJSON(c *gin.Context, dst any) error {
	if err := requireWorkflowJSONContentType(c); err != nil {
		return err
	}
	return BindJSON(c, dst)
}

func bindWorkflowJSONBody(c *gin.Context, dst any) ([]byte, error) {
	if err := requireWorkflowJSONContentType(c); err != nil {
		return nil, err
	}
	return BindJSONBody(c, dst)
}

func requireWorkflowJSONContentType(c *gin.Context) error {
	if c == nil || c.Request == nil {
		return baseerrors.NewWithCode(baseerrors.KindUnsupportedMediaType, baseerrors.CodeUnsupportedMediaType, "content type must be application/json", nil)
	}
	mediaType := strings.TrimSpace(strings.SplitN(c.GetHeader("Content-Type"), ";", 2)[0])
	if !strings.EqualFold(mediaType, "application/json") {
		return baseerrors.NewWithCode(baseerrors.KindUnsupportedMediaType, baseerrors.CodeUnsupportedMediaType, "content type must be application/json", nil)
	}
	return nil
}

// RequireWorkflowJSONContentType enforces the Base-owned JSON media-type
// boundary before a workflow applies endpoint-specific binding options.
func RequireWorkflowJSONContentType(c *gin.Context) bool {
	if err := requireWorkflowJSONContentType(c); err != nil {
		WriteError(c, err, nil)
		return false
	}
	return true
}

func writeWorkflowBindError(c *gin.Context, err error, code string, message string) {
	var appErr *baseerrors.AppError
	if errors.As(err, &appErr) && appErr.Kind == baseerrors.KindUnsupportedMediaType {
		WriteError(c, appErr, nil)
		return
	}
	WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, code, message, err), nil)
}

// InvalidRequestResponse is the compact transport error shape used by
// protocol-style endpoints that cannot use the canonical base error envelope.
//
// Architecture role:
//   - Keeps exceptional protocol responses base-owned instead of hand-written
//     in module handlers.
//   - Preserves wire compatibility for OAuth/form endpoints that use
//     {"error","message"} rather than the base error envelope.
type InvalidRequestResponse struct {
	Error   string `json:"error"`
	Message string `json:"message,omitempty"`
}

// OAuthErrorResponse is the RFC-style OAuth error shape used by OAuth
// endpoints that cannot use the canonical base error envelope.
type OAuthErrorResponse struct {
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description,omitempty"`
}

// WriteInvalidRequest writes the shared {"error","message"} invalid request
// response for protocol-style endpoints.
func WriteInvalidRequest(c *gin.Context, err error) {
	message := ""
	if err != nil {
		message = err.Error()
	}
	WriteJSON(c, http.StatusBadRequest, InvalidRequestResponse{Error: "invalid_request", Message: message})
}

// WriteOAuthErrorResponse writes an OAuth-compatible error response.
func WriteOAuthErrorResponse(c *gin.Context, status int, code string, description string) {
	WriteJSON(c, status, OAuthErrorResponse{Error: code, ErrorDescription: description})
}

// BindWorkflowRequest binds form, query, or JSON payloads through Gin's
// negotiated binder and writes the shared invalid-request response on failure.
//
// Use this only for protocol endpoints, such as OAuth token flows, where the
// API contract intentionally accepts non-JSON request formats. JSON-only custom
// workflows should use BindWorkflowJSON.
func BindWorkflowRequest(c *gin.Context, dst any) bool {
	if err := c.ShouldBind(dst); err != nil {
		WriteInvalidRequest(c, err)
		return false
	}
	return true
}

// BindWorkflowJSON binds a custom workflow JSON request through the base
// strict JSON contract and writes the canonical error response on failure.
//
// Architecture role:
//   - Keeps custom endpoints on the same validation path as generated CRUD.
//   - Prevents modules from repeating local binding and error-envelope code.
//
// Extension:
//   - Use this helper for business workflows that still need authored handlers.
//   - Resource CRUD should continue to use generated handlers.
func BindWorkflowJSON(c *gin.Context, dst any) bool {
	if err := bindWorkflowJSON(c, dst); err != nil {
		WriteError(c, err, nil)
		return false
	}
	return true
}

// BindWorkflowJSONError binds a custom workflow JSON request and returns the
// transport validation error to the caller.
//
// Use this only when the workflow must translate bind failures into a
// domain-specific error envelope. Most handlers should use BindWorkflowJSON so
// base writes the canonical error response directly.
func BindWorkflowJSONError(c *gin.Context, dst any) error {
	return bindWorkflowJSON(c, dst)
}

// BindWorkflowJSONWithCode binds a required custom workflow JSON request and
// writes a module-specific validation code on transport binding failure.
func BindWorkflowJSONWithCode(c *gin.Context, dst any, code string, message string) bool {
	if err := bindWorkflowJSON(c, dst); err != nil {
		writeWorkflowBindError(c, err, code, message)
		return false
	}
	return true
}

// BindWorkflowJSONWithErrorCode binds a required custom workflow JSON request
// and writes the canonical validation envelope with a caller-provided stable
// error code.
//
// Use this when the endpoint must preserve the base binding error message while
// still returning a module-specific or shared validation code. Handlers should
// prefer this over local bind wrappers.
func BindWorkflowJSONWithErrorCode(c *gin.Context, dst any, code string) bool {
	if err := bindWorkflowJSON(c, dst); err != nil {
		writeWorkflowBindError(c, err, code, err.Error())
		return false
	}
	return true
}

// BindWorkflowJSONWithValidationError binds a required custom workflow JSON
// request and writes the standard validation.failed envelope on binding errors.
func BindWorkflowJSONWithValidationError(c *gin.Context, dst any) bool {
	return BindWorkflowJSONWithErrorCode(c, dst, baseerrors.CodeValidationFailed)
}

// BindWorkflowJSONWithInvalidRequest binds a required JSON workflow request and
// writes the compact invalid-request response on transport failure.
func BindWorkflowJSONWithInvalidRequest(c *gin.Context, dst any) bool {
	if err := bindWorkflowJSON(c, dst); err != nil {
		WriteInvalidRequest(c, err)
		return false
	}
	return true
}

// BindWorkflowJSONWithOAuthError binds a required JSON workflow request and
// writes an OAuth-compatible invalid_request response on transport failure.
func BindWorkflowJSONWithOAuthError(c *gin.Context, dst any) bool {
	if err := bindWorkflowJSON(c, dst); err != nil {
		var appErr *baseerrors.AppError
		if errors.As(err, &appErr) && appErr.Kind == baseerrors.KindUnsupportedMediaType {
			WriteError(c, appErr, nil)
		} else {
			WriteOAuthErrorResponse(c, http.StatusBadRequest, "invalid_request", err.Error())
		}
		return false
	}
	return true
}

// BindWorkflowRawJSON binds a required custom workflow JSON request and returns
// the raw body for idempotency hashing or audit records.
//
// Architecture role:
//   - Keeps raw-body workflows on the same strict JSON path as generated CRUD.
//   - Prevents modules from hand-rolling alternate decoders.
func BindWorkflowRawJSON(c *gin.Context, dst any) ([]byte, bool) {
	raw, err := bindWorkflowJSONBody(c, dst)
	if err != nil {
		WriteError(c, err, nil)
		return nil, false
	}
	return raw, true
}

// BindWorkflowRawJSONWithCode binds a required custom workflow JSON request,
// returns the raw body, and writes a module-specific validation code on binding
// failure.
func BindWorkflowRawJSONWithCode(c *gin.Context, dst any, code string, message string) ([]byte, bool) {
	raw, err := bindWorkflowJSONBody(c, dst)
	if err != nil {
		writeWorkflowBindError(c, err, code, message)
		return nil, false
	}
	return raw, true
}

// BindOptionalWorkflowJSON binds a custom workflow JSON request only when the
// request carries a body.
//
// Architecture role:
//   - Supports command endpoints where an empty body is part of the API
//     contract.
//   - Keeps non-empty bodies on the same strict JSON path as required workflow
//     requests.
func BindOptionalWorkflowJSON(c *gin.Context, dst any) bool {
	if c.Request == nil || c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	return BindWorkflowJSON(c, dst)
}

// BindOptionalWorkflowJSONWithCode binds a custom workflow JSON request only
// when the request carries a body and writes a module-specific validation code
// on binding failure.
func BindOptionalWorkflowJSONWithCode(c *gin.Context, dst any, code string, message string) bool {
	if c.Request == nil || c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	return BindWorkflowJSONWithCode(c, dst, code, message)
}

// BindOptionalWorkflowJSONWithInvalidRequest binds an optional JSON workflow
// body and writes the compact invalid-request response on transport failure.
func BindOptionalWorkflowJSONWithInvalidRequest(c *gin.Context, dst any) bool {
	if c.Request == nil || c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	return BindWorkflowJSONWithInvalidRequest(c, dst)
}

// BindOptionalWorkflowJSONIgnoringErrors preserves legacy optional-body
// endpoints that treated malformed bodies as omitted bodies.
//
// Compatibility:
//   - Use only while migrating older endpoints whose clients may send empty or
//     malformed optional JSON bodies.
//   - New endpoints should prefer BindOptionalWorkflowJSON so invalid JSON is
//     rejected before business logic runs.
func BindOptionalWorkflowJSONIgnoringErrors(c *gin.Context, dst any) {
	if c.Request == nil || c.Request.Body == nil || c.Request.ContentLength == 0 {
		return
	}
	_ = c.ShouldBindJSON(dst)
}

// WriteWorkflowResult writes either a workflow error envelope or a successful
// JSON payload using the base HTTP response contract.
//
// Architecture role:
//   - Centralizes custom workflow response handling outside business modules.
//   - Keeps handler code focused on request extraction and usecase delegation.
func WriteWorkflowResult(c *gin.Context, status int, payload any, err error) {
	if err != nil {
		WriteError(c, err, nil)
		return
	}
	WriteJSON(c, status, payload)
}
