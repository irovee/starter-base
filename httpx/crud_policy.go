package httpx

import (
	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
)

// DisabledCRUDWrite returns a fixed conflict envelope for generated or
// framework-owned write paths that are intentionally blocked at runtime.
func DisabledCRUDWrite(code string, message string) gin.HandlerFunc {
	return func(c *gin.Context) {
		WriteError(c, baseerrors.NewWithCode(baseerrors.KindConflict, code, message, nil), nil)
	}
}

// RejectForbiddenPatchFields wraps a patch handler with standard JSON body
// inspection and rejects configured fields before the underlying patch logic
// runs.
func RejectForbiddenPatchFields(next gin.HandlerFunc, policy ForbiddenBodyFieldPolicy, fields ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !RejectForbiddenJSONFields(c, policy, fields...) {
			return
		}
		next(c)
	}
}
