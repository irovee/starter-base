package httpx

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// WriteJSON emits a successful JSON response through the base HTTP layer.
//
// Architecture role:
//   - Keeps success response writing centralized for resource handlers.
//   - Error responses should use WriteError so they preserve the canonical error
//     envelope.
func WriteJSON(c *gin.Context, statusCode int, body any) {
	// base:allow-direct-json-success
	c.JSON(statusCode, body)
}

// WriteOK emits a 200 JSON response.
func WriteOK(c *gin.Context, payload any) {
	WriteJSON(c, http.StatusOK, payload)
}

// WriteCreated emits a 201 JSON response.
func WriteCreated(c *gin.Context, payload any) {
	WriteJSON(c, http.StatusCreated, payload)
}

// WriteNoContent emits a 204 response.
func WriteNoContent(c *gin.Context) {
	c.Status(http.StatusNoContent)
}
