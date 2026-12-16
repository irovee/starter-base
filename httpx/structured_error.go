package httpx

import (
	"github.com/gin-gonic/gin"
)

// StructuredErrorEnvelope is the nested error response shape used by modules
// that expose domain-specific error codes but still need base-owned transport
// writing.
type StructuredErrorEnvelope struct {
	Error StructuredErrorBody `json:"error"`
}

// StructuredErrorBody carries a stable domain error code plus request
// correlation metadata.
type StructuredErrorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Details   any    `json:"details"`
	RequestID string `json:"request_id"`
}

// WriteStructuredError writes a domain-specific nested error envelope and
// aborts the Gin context.
//
// Extension:
//   - Use this for exceptional module protocols that cannot use WriteError.
//   - Keep the status/code mapping in module domain logic when it is genuinely
//     product-specific.
func WriteStructuredError(c *gin.Context, status int, code string, message string, details any) {
	if details == nil {
		details = map[string]any{}
	}
	WriteJSON(c, status, StructuredErrorEnvelope{Error: StructuredErrorBody{
		Code:      code,
		Message:   message,
		Details:   details,
		RequestID: GetRequestID(c.Request.Context()),
	}})
	c.Abort()
}
