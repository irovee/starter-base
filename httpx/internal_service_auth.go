package httpx

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const InternalServiceTokenHeader = "X-Internal-Service-Token"

// RequireInternalServiceToken authenticates trusted service-to-service routes.
// Tenant scope must still be established independently through the configured
// trusted tenant middleware.
func RequireInternalServiceToken(expected string) gin.HandlerFunc {
	expected = strings.TrimSpace(expected)
	return func(c *gin.Context) {
		provided := strings.TrimSpace(c.GetHeader(InternalServiceTokenHeader))
		if expected == "" || len(provided) != len(expected) || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": "auth.invalid_service_token", "message": "invalid internal service token"})
			return
		}
		c.Next()
	}
}
